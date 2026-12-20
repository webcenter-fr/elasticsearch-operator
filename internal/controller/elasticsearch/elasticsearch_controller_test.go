package elasticsearch

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/helper"
	"github.com/disaster37/operator-sdk-extra/v3/pkg/test"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	beatcrd "github.com/webcenter-fr/elasticsearch-operator/api/beat/v1"
	elasticsearchcrd "github.com/webcenter-fr/elasticsearch-operator/api/elasticsearch/v1"
	elasticsearchapicrd "github.com/webcenter-fr/elasticsearch-operator/api/elasticsearchapi/v1"
	"github.com/webcenter-fr/elasticsearch-operator/api/shared"
	appv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	crmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
)

func (t *ElasticsearchControllerTestSuite) TestElasticsearchController() {
	key := types.NamespacedName{
		Name:      "t-es-" + helper.RandomString(10),
		Namespace: "default",
	}
	data := map[string]any{}

	testCase := test.NewTestCase[*elasticsearchcrd.Elasticsearch](t.T(), t.k8sClient, key, 5*time.Second, data)
	testCase.Steps = []test.TestStep[*elasticsearchcrd.Elasticsearch]{
		doCreateElasticsearchStep(),
		doUpdateElasticsearchStep(),
		doUpdateElasticsearchIncreaseNodeGroupStep(),
		doUpdateElasticsearchDecreaseNodeGroupStep(),
		doUpdateElasticsearchAddLicenseStep(),
		doUpdateElasticsearchAddKeystoreStep(),
		doDeleteElasticsearchStep(),
	}

	testCase.Run()
}

func doCreateElasticsearchStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "create",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Add new Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			es := &elasticsearchcrd.Elasticsearch{
				ObjectMeta: metav1.ObjectMeta{
					Name:      key.Name,
					Namespace: key.Namespace,
				},
				Spec: elasticsearchcrd.ElasticsearchSpec{
					Endpoint: elasticsearchcrd.ElasticsearchEndpointSpec{
						Ingress: &elasticsearchcrd.ElasticsearchIngressSpec{
							EndpointIngressSpec: shared.EndpointIngressSpec{
								Enabled: true,
								Host:    "test.cluster.local",
								SecretRef: &corev1.LocalObjectReference{
									Name: "test-tls",
								},
							},
						},
						LoadBalancer: &elasticsearchcrd.ElasticsearchLoadBalancerSpec{
							EndpointLoadBalancerSpec: shared.EndpointLoadBalancerSpec{
								Enabled: true,
							},
						},
					},
					Monitoring: shared.MonitoringSpec{
						Prometheus: &shared.MonitoringPrometheusSpec{
							Enabled: ptr.To[bool](true),
						},
						Metricbeat: &shared.MonitoringMetricbeatSpec{
							Enabled: ptr.To(true),
							ElasticsearchRef: shared.ElasticsearchRef{
								ManagedElasticsearchRef: &shared.ElasticsearchManagedRef{
									Name:      "elastic",
									Namespace: "monitoring",
								},
							},
						},
					},
					NodeGroups: []elasticsearchcrd.ElasticsearchNodeGroupSpec{
						{
							Name: "test",
							Roles: []string{
								"master",
								"data",
								"ingest",
							},
							Deployment: shared.Deployment{
								Replicas: 2,
								Resources: &corev1.ResourceRequirements{
									Requests: corev1.ResourceList{
										corev1.ResourceCPU:    resource.MustParse("300m"),
										corev1.ResourceMemory: resource.MustParse("1Gi"),
									},
									Limits: corev1.ResourceList{
										corev1.ResourceCPU:    resource.MustParse("1000m"),
										corev1.ResourceMemory: resource.MustParse("1Gi"),
									},
								},
							},
						},
					},
				},
			}

			if err = c.Create(context.Background(), es); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}
			var (
				s          *corev1.Secret
				svc        *corev1.Service
				i          *networkingv1.Ingress
				np         *networkingv1.NetworkPolicy
				cm         *corev1.ConfigMap
				pdb        *policyv1.PodDisruptionBudget
				sts        *appv1.StatefulSet
				dpl        *appv1.Deployment
				user       *elasticsearchapicrd.User
				pm         *monitoringv1.PodMonitor
				metricbeat *beatcrd.Metricbeat
			)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if es.GetStatus().GetObservedGeneration() > 0 {
					return nil
				}

				return errors.New("Not yet created")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step provisionning not finished: %s", err.Error())
			}

			// Secrets for node PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for API PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for internal credentials must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForCredentials(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Services must exists
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetGlobalServiceName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			for _, nodeGroup := range es.Spec.NodeGroups {
				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, svc.OwnerReferences)

				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, svc.OwnerReferences)
			}

			// Load balancer must exist
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLoadBalancerName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			// Ingress must exist
			i = &networkingv1.Ingress{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetIngressName(es)}, i); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, i.OwnerReferences)

			// ConfigMaps must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				cm = &corev1.ConfigMap{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, cm.OwnerReferences)
			}

			// PDB must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				pdb = &policyv1.PodDisruptionBudget{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, pdb.OwnerReferences)
			}

			// Network policy must exist
			np = &networkingv1.NetworkPolicy{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNetworkPolicyName(es)}, np); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, np.OwnerReferences)

			// Statefulset musts exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				sts = &appv1.StatefulSet{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, sts.OwnerReferences)
			}

			// Users musts exist
			userList := []string{
				GetUserSystemName(es, "kibana_system"),
				GetUserSystemName(es, "logstash_system"),
				GetUserSystemName(es, "beats_system"),
				GetUserSystemName(es, "apm_system"),
				GetUserSystemName(es, "remote_monitoring_user"),
			}
			for _, name := range userList {
				user = &elasticsearchapicrd.User{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: name}, user); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, user.OwnerReferences)
			}

			// Exporter must exist
			dpl = &appv1.Deployment{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetExporterDeployementName(es)}, dpl); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, dpl.OwnerReferences)

			// Pod monitor must exist
			pm = &monitoringv1.PodMonitor{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetPodMonitorName(es)}, pm); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, pm.OwnerReferences)

			// Metricbeat must exist
			metricbeat = &beatcrd.Metricbeat{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetMetricbeatName(es)}, metricbeat); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, metricbeat.OwnerReferences)

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doUpdateElasticsearchStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "update",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Update Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			// Add labels must force to update all resources
			o.Labels = map[string]string{
				"test": "fu",
			}
			// Change spec to track generation
			o.Spec.GlobalNodeGroup.Labels = map[string]string{
				"test": "fu",
			}

			data["lastGeneration"] = o.GetStatus().GetObservedGeneration()

			if err = c.Update(context.Background(), o); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}

			var (
				s          *corev1.Secret
				svc        *corev1.Service
				i          *networkingv1.Ingress
				np         *networkingv1.NetworkPolicy
				cm         *corev1.ConfigMap
				pdb        *policyv1.PodDisruptionBudget
				sts        *appv1.StatefulSet
				dpl        *appv1.Deployment
				user       *elasticsearchapicrd.User
				pm         *monitoringv1.PodMonitor
				metricbeat *beatcrd.Metricbeat
			)

			lastGeneration := data["lastGeneration"].(int64)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if lastGeneration < es.GetStatus().GetObservedGeneration() {
					return nil
				}

				return errors.New("Not yet updated")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step upgrading not finished: %s", err.Error())
			}

			// Secrets for node PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", s.Labels["test"])
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", s.Labels["test"])
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for API PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", s.Labels["test"])
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", s.Labels["test"])
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for internal credentials must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForCredentials(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", s.Labels["test"])
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Services must exists
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetGlobalServiceName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", svc.Labels["test"])
			assert.NotEmpty(t, svc.OwnerReferences)

			for _, nodeGroup := range es.Spec.NodeGroups {
				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", svc.Labels["test"])
				assert.NotEmpty(t, svc.OwnerReferences)

				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", svc.Labels["test"])
				assert.NotEmpty(t, svc.OwnerReferences)
			}

			// Load balancer must exist
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLoadBalancerName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", svc.Labels["test"])
			assert.NotEmpty(t, svc.OwnerReferences)

			// Ingress must exist
			i = &networkingv1.Ingress{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetIngressName(es)}, i); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", i.Labels["test"])
			assert.NotEmpty(t, i.OwnerReferences)

			// ConfigMaps must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				cm = &corev1.ConfigMap{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", cm.Labels["test"])
				assert.NotEmpty(t, cm.OwnerReferences)
			}

			// PDB must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				pdb = &policyv1.PodDisruptionBudget{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", pdb.Labels["test"])
				assert.NotEmpty(t, pdb.OwnerReferences)
			}

			// Network policy must exist
			np = &networkingv1.NetworkPolicy{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNetworkPolicyName(es)}, np); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", np.Labels["test"])
			assert.NotEmpty(t, np.OwnerReferences)

			// Statefulset musts exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				sts = &appv1.StatefulSet{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", sts.Labels["test"])
				assert.NotEmpty(t, sts.OwnerReferences)
			}

			// Users musts exist
			userList := []string{
				GetUserSystemName(es, "kibana_system"),
				GetUserSystemName(es, "logstash_system"),
				GetUserSystemName(es, "beats_system"),
				GetUserSystemName(es, "apm_system"),
				GetUserSystemName(es, "remote_monitoring_user"),
			}
			for _, name := range userList {
				user = &elasticsearchapicrd.User{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: name}, user); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", user.Labels["test"])
				assert.NotEmpty(t, user.OwnerReferences)
			}

			// Exporter must exist
			dpl = &appv1.Deployment{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetExporterDeployementName(es)}, dpl); err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, "fu", dpl.Labels["test"])
			assert.NotEmpty(t, dpl.OwnerReferences)

			// Pod monitor must exist
			pm = &monitoringv1.PodMonitor{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetPodMonitorName(es)}, pm); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, pm.OwnerReferences)
			assert.Equal(t, "fu", pm.Labels["test"])

			// Metricbeat must exist
			metricbeat = &beatcrd.Metricbeat{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetMetricbeatName(es)}, metricbeat); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, metricbeat.OwnerReferences)
			assert.Equal(t, "fu", metricbeat.Labels["test"])

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doUpdateElasticsearchIncreaseNodeGroupStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "update",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Increase NodeGroup on Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			// Add labels must force to update all resources
			o.Spec.NodeGroups = append(o.Spec.NodeGroups, elasticsearchcrd.ElasticsearchNodeGroupSpec{
				Name: "data",
				Roles: []string{
					"data",
				},
				Deployment: shared.Deployment{
					Replicas: 2,
				},
			})

			data["lastGeneration"] = o.GetStatus().GetObservedGeneration()

			if err = c.Update(context.Background(), o); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}

			var (
				s          *corev1.Secret
				svc        *corev1.Service
				i          *networkingv1.Ingress
				np         *networkingv1.NetworkPolicy
				cm         *corev1.ConfigMap
				pdb        *policyv1.PodDisruptionBudget
				sts        *appv1.StatefulSet
				dpl        *appv1.Deployment
				user       *elasticsearchapicrd.User
				pm         *monitoringv1.PodMonitor
				metricbeat *beatcrd.Metricbeat
			)

			lastGeneration := data["lastGeneration"].(int64)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if lastGeneration < es.GetStatus().GetObservedGeneration() {
					return nil
				}

				return errors.New("Not yet updated")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step upgrading not finished: %s", err.Error())
			}

			// Secrets for node PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for API PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for internal credentials must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForCredentials(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Services must exists
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetGlobalServiceName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			for _, nodeGroup := range es.Spec.NodeGroups {
				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, svc.OwnerReferences)

				svc = &corev1.Service{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, svc.OwnerReferences)
			}

			// Load balancer must exist
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLoadBalancerName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			// Ingress must exist
			i = &networkingv1.Ingress{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetIngressName(es)}, i); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, i.OwnerReferences)

			// ConfigMaps must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				cm = &corev1.ConfigMap{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, cm.OwnerReferences)
			}

			// PDB must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				pdb = &policyv1.PodDisruptionBudget{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, pdb.OwnerReferences)
			}

			// Network policy must exist
			np = &networkingv1.NetworkPolicy{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNetworkPolicyName(es)}, np); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, np.OwnerReferences)

			// Statefulset musts exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				sts = &appv1.StatefulSet{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, sts.OwnerReferences)
			}

			// Users musts exist
			userList := []string{
				GetUserSystemName(es, "kibana_system"),
				GetUserSystemName(es, "logstash_system"),
				GetUserSystemName(es, "beats_system"),
				GetUserSystemName(es, "apm_system"),
				GetUserSystemName(es, "remote_monitoring_user"),
			}
			for _, name := range userList {
				user = &elasticsearchapicrd.User{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: name}, user); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, user.OwnerReferences)
			}

			// Exporter must exist
			dpl = &appv1.Deployment{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetExporterDeployementName(es)}, dpl); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, dpl.OwnerReferences)

			// Pod monitor must exist
			pm = &monitoringv1.PodMonitor{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetPodMonitorName(es)}, pm); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, pm.OwnerReferences)

			// Metricbeat must exist
			metricbeat = &beatcrd.Metricbeat{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetMetricbeatName(es)}, metricbeat); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, metricbeat.OwnerReferences)

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doUpdateElasticsearchDecreaseNodeGroupStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "update",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Decrease nodeGroup on Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			data["lastGeneration"] = o.GetStatus().GetObservedGeneration()
			data["oldES"] = o.DeepCopy()

			// Add labels must force to update all resources
			o.Spec.NodeGroups = []elasticsearchcrd.ElasticsearchNodeGroupSpec{
				o.Spec.NodeGroups[0],
			}

			if err = c.Update(context.Background(), o); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}

			var (
				s          *corev1.Secret
				svc        *corev1.Service
				i          *networkingv1.Ingress
				np         *networkingv1.NetworkPolicy
				cm         *corev1.ConfigMap
				pdb        *policyv1.PodDisruptionBudget
				sts        *appv1.StatefulSet
				dpl        *appv1.Deployment
				user       *elasticsearchapicrd.User
				pm         *monitoringv1.PodMonitor
				metricbeat *beatcrd.Metricbeat
			)

			lastGeneration := data["lastGeneration"].(int64)
			oldES := data["oldES"].(*elasticsearchcrd.Elasticsearch)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if lastGeneration < es.GetStatus().GetObservedGeneration() {
					return nil
				}

				return errors.New("Not yet updated")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step upgrading not finished: %s", err.Error())
			}

			// Secrets for node PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)
			for _, nodeGroup := range oldES.Spec.NodeGroups {
				for _, nodeName := range GetNodeGroupNodeNames(oldES, nodeGroup.Name) {
					if nodeGroup.Name == "data" {
						assert.Empty(t, s.Data[fmt.Sprintf("%s.crt", nodeName)])
						assert.Empty(t, s.Data[fmt.Sprintf("%s.key", nodeName)])
					} else {
						assert.NotEmpty(t, s.Data[fmt.Sprintf("%s.crt", nodeName)])
						assert.NotEmpty(t, s.Data[fmt.Sprintf("%s.key", nodeName)])
					}
				}
			}

			// Secrets for API PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for internal credentials must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForCredentials(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Services must exists
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetGlobalServiceName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			for _, nodeGroup := range oldES.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}

					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, svc.OwnerReferences)

					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, svc.OwnerReferences)
				}
			}

			// Load balancer must exist
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLoadBalancerName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			// Ingress must exist
			i = &networkingv1.Ingress{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetIngressName(es)}, i); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, i.OwnerReferences)

			// ConfigMaps must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					cm = &corev1.ConfigMap{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					cm = &corev1.ConfigMap{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, cm.OwnerReferences)
				}
			}

			// PDB must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					pdb = &policyv1.PodDisruptionBudget{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					pdb = &policyv1.PodDisruptionBudget{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, pdb.OwnerReferences)
				}
			}

			// Network policy must exist
			np = &networkingv1.NetworkPolicy{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNetworkPolicyName(es)}, np); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, np.OwnerReferences)

			// Statefulset musts exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					sts = &appv1.StatefulSet{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					sts = &appv1.StatefulSet{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, sts.OwnerReferences)
				}
			}

			// Users musts exist
			userList := []string{
				GetUserSystemName(es, "kibana_system"),
				GetUserSystemName(es, "logstash_system"),
				GetUserSystemName(es, "beats_system"),
				GetUserSystemName(es, "apm_system"),
				GetUserSystemName(es, "remote_monitoring_user"),
			}
			for _, name := range userList {
				user = &elasticsearchapicrd.User{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: name}, user); err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "fu", user.Labels["test"])
				assert.NotEmpty(t, user.OwnerReferences)
			}

			// Exporter must exist
			dpl = &appv1.Deployment{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetExporterDeployementName(es)}, dpl); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, dpl.OwnerReferences)

			// Pod monitor must exist
			pm = &monitoringv1.PodMonitor{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetPodMonitorName(es)}, pm); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, pm.OwnerReferences)

			// Metricbeat must exist
			metricbeat = &beatcrd.Metricbeat{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetMetricbeatName(es)}, metricbeat); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, metricbeat.OwnerReferences)

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doUpdateElasticsearchAddLicenseStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "update",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Add license on Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			data["lastGeneration"] = o.GetStatus().GetObservedGeneration()
			data["oldES"] = o.DeepCopy()

			// Add secret that contain license
			s := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "license",
					Namespace: o.Namespace,
				},
				Type: corev1.SecretTypeOpaque,
				Data: map[string][]byte{
					"license": []byte(`{"license": "fake"}`),
				},
			}
			if err = c.Create(context.Background(), s); err != nil {
				return err
			}

			o.Spec.LicenseSecretRef = &corev1.LocalObjectReference{
				Name: "license",
			}

			if err = c.Update(context.Background(), o); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}

			var (
				s          *corev1.Secret
				svc        *corev1.Service
				i          *networkingv1.Ingress
				np         *networkingv1.NetworkPolicy
				cm         *corev1.ConfigMap
				pdb        *policyv1.PodDisruptionBudget
				sts        *appv1.StatefulSet
				dpl        *appv1.Deployment
				user       *elasticsearchapicrd.User
				license    *elasticsearchapicrd.License
				pm         *monitoringv1.PodMonitor
				metricbeat *beatcrd.Metricbeat
			)

			lastGeneration := data["lastGeneration"].(int64)
			oldES := data["oldES"].(*elasticsearchcrd.Elasticsearch)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if lastGeneration < es.GetStatus().GetObservedGeneration() {
					return nil
				}

				return errors.New("Not yet updated")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step upgrading not finished: %s", err.Error())
			}

			// Secrets for node PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)
			for _, nodeGroup := range oldES.Spec.NodeGroups {
				for _, nodeName := range GetNodeGroupNodeNames(oldES, nodeGroup.Name) {
					if nodeGroup.Name == "data" {
						assert.Empty(t, s.Data[fmt.Sprintf("%s.crt", nodeName)])
						assert.Empty(t, s.Data[fmt.Sprintf("%s.key", nodeName)])
					} else {
						assert.NotEmpty(t, s.Data[fmt.Sprintf("%s.crt", nodeName)])
						assert.NotEmpty(t, s.Data[fmt.Sprintf("%s.key", nodeName)])
					}
				}
			}

			// Secrets for API PKI and certificates must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForPkiApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Secrets for internal credentials must exist
			s = &corev1.Secret{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForCredentials(es)}, s); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, s.Data)
			assert.NotEmpty(t, s.OwnerReferences)

			// Services must exists
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetGlobalServiceName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			for _, nodeGroup := range oldES.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}

					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceName(es, nodeGroup.Name)}, svc); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, svc.OwnerReferences)

					svc = &corev1.Service{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupServiceNameHeadless(es, nodeGroup.Name)}, svc); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, svc.OwnerReferences)
				}
			}

			// Load balancer must exist
			svc = &corev1.Service{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLoadBalancerName(es)}, svc); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, svc.OwnerReferences)

			// Ingress must exist
			i = &networkingv1.Ingress{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetIngressName(es)}, i); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, i.OwnerReferences)

			// ConfigMaps must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					cm = &corev1.ConfigMap{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					cm = &corev1.ConfigMap{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupConfigMapName(es, nodeGroup.Name)}, cm); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, cm.OwnerReferences)
				}
			}

			// PDB must exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					pdb = &policyv1.PodDisruptionBudget{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					pdb = &policyv1.PodDisruptionBudget{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupPDBName(es, nodeGroup.Name)}, pdb); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, pdb.OwnerReferences)
				}
			}

			// Network policy must exist
			np = &networkingv1.NetworkPolicy{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNetworkPolicyName(es)}, np); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, np.OwnerReferences)

			// Statefulset musts exist
			for _, nodeGroup := range es.Spec.NodeGroups {
				if nodeGroup.Name == "data" {
					sts = &appv1.StatefulSet{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
						if !k8serrors.IsNotFound(err) {
							t.Fatal(err)
						}
					}
				} else {
					sts = &appv1.StatefulSet{}
					if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetNodeGroupName(es, nodeGroup.Name)}, sts); err != nil {
						t.Fatal(err)
					}
					assert.NotEmpty(t, sts.OwnerReferences)
				}
			}

			// Users musts exist
			userList := []string{
				GetUserSystemName(es, "kibana_system"),
				GetUserSystemName(es, "logstash_system"),
				GetUserSystemName(es, "beats_system"),
				GetUserSystemName(es, "apm_system"),
				GetUserSystemName(es, "remote_monitoring_user"),
			}
			for _, name := range userList {
				user = &elasticsearchapicrd.User{}
				if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: name}, user); err != nil {
					t.Fatal(err)
				}
				assert.NotEmpty(t, user.OwnerReferences)
			}

			// License must exist
			license = &elasticsearchapicrd.License{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetLicenseName(es)}, license); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, license.OwnerReferences)

			// Exporter must exist
			dpl = &appv1.Deployment{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetExporterDeployementName(es)}, dpl); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, dpl.OwnerReferences)

			// Pod monitor must exist
			pm = &monitoringv1.PodMonitor{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetPodMonitorName(es)}, pm); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, pm.OwnerReferences)

			// Metricbeat must exist
			metricbeat = &beatcrd.Metricbeat{}
			if err = c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetMetricbeatName(es)}, metricbeat); err != nil {
				t.Fatal(err)
			}
			assert.NotEmpty(t, metricbeat.OwnerReferences)

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doUpdateElasticsearchAddKeystoreStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "update",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Add keystore and cacerts on Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			// Add secret that contain keysyore secret
			s := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "keystore",
					Namespace: o.Namespace,
				},
				Type: corev1.SecretTypeOpaque,
				Data: map[string][]byte{
					"s3.client.default.access_key": []byte(`access_key`),
					"s3.client.default.secret_key": []byte(`secret_key`),
				},
			}
			if err = c.Create(context.Background(), s); err != nil {
				return err
			}

			// Add secret that contain keysyore secret
			s = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "custom-ca",
					Namespace: o.Namespace,
				},
				Type: corev1.SecretTypeOpaque,
				Data: map[string][]byte{
					"custom-ca.crt": []byte(`my-cert`),
				},
			}
			if err = c.Create(context.Background(), s); err != nil {
				return err
			}

			o.Spec.GlobalNodeGroup.KeystoreSecretRef = &corev1.LocalObjectReference{
				Name: "keystore",
			}
			o.Spec.GlobalNodeGroup.CacertsSecretRef = &corev1.LocalObjectReference{
				Name: "custom-ca",
			}

			data["lastGeneration"] = o.GetStatus().GetObservedGeneration()

			if err = c.Update(context.Background(), o); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}

			lastGeneration := data["lastGeneration"].(int64)

			isTimeout, err := test.RunWithTimeout(func() error {
				if err := c.Get(context.Background(), key, es); err != nil {
					t.Fatal("Elasticsearch not found")
				}

				if lastGeneration < es.GetStatus().GetObservedGeneration() {
					return nil
				}

				return errors.New("Not yet updated")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("All Elasticsearch step upgrading not finished: %s", err.Error())
			}

			// Status must be update
			assert.NotEmpty(t, es.Status.Health)
			assert.NotEmpty(t, es.Status.PhaseName)
			assert.NotEmpty(t, es.Status.Url)
			assert.NotNil(t, es.Status.CredentialsRef)
			assert.False(t, *es.Status.IsOnError)

			return nil
		},
	}
}

func doDeleteElasticsearchStep() test.TestStep[*elasticsearchcrd.Elasticsearch] {
	return test.TestStep[*elasticsearchcrd.Elasticsearch]{
		Name: "delete",
		Do: func(c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			logrus.Infof("=== Delete Elasticsearch cluster %s/%s ===\n\n", key.Namespace, key.Name)

			if o == nil {
				return errors.New("Elasticsearch is null")
			}

			wait := int64(0)
			if err = c.Delete(context.Background(), o, &client.DeleteOptions{GracePeriodSeconds: &wait}); err != nil {
				return err
			}

			return nil
		},
		Check: func(t *testing.T, c client.Client, key types.NamespacedName, o *elasticsearchcrd.Elasticsearch, data map[string]any) (err error) {
			es := &elasticsearchcrd.Elasticsearch{}
			isDeleted := false

			// In envtest, no kubelet
			// So the cascading children delation not works
			isTimeout, err := test.RunWithTimeout(func() error {
				if err = c.Get(context.Background(), key, es); err != nil {
					if k8serrors.IsNotFound(err) {
						isDeleted = true
						return nil
					}
					t.Fatal(err)
				}

				return errors.New("Not yet deleted")
			}, time.Second*30, time.Second*1)
			if err != nil || isTimeout {
				t.Fatalf("Elasticsearch stil exist: %s", err.Error())
			}

			assert.True(t, isDeleted)

			return nil
		},
	}
}

func newMinimalElasticsearch(name, namespace string, nodeGroups []elasticsearchcrd.ElasticsearchNodeGroupSpec) *elasticsearchcrd.Elasticsearch {
	return &elasticsearchcrd.Elasticsearch{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: elasticsearchcrd.ElasticsearchSpec{
			NodeGroups: nodeGroups,
		},
	}
}

func testNodeGroup(name string, replicas int32) elasticsearchcrd.ElasticsearchNodeGroupSpec {
	return elasticsearchcrd.ElasticsearchNodeGroupSpec{
		Name:  name,
		Roles: []string{"master", "data", "ingest"},
		Deployment: shared.Deployment{
			Replicas: replicas,
		},
	}
}

// transportMarker returns the rollout-marker annotation value stored on the
// StatefulSet pod template for the transport Secret.
func transportMarker(sts *appv1.StatefulSet, es *elasticsearchcrd.Elasticsearch) string {
	key := fmt.Sprintf("%s/secret-%s", elasticsearchcrd.ElasticsearchAnnotationKey, GetSecretNameForTlsTransport(es))
	return sts.Spec.Template.Annotations[key]
}

// readTransportMarker reads the live transport rollout marker for a given
// StatefulSet (returns "" when the STS does not exist yet).
func readTransportMarker(c client.Client, key types.NamespacedName, stsName string) string {
	sts := &appv1.StatefulSet{}
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: stsName}, sts); err != nil {
		return ""
	}
	es := &elasticsearchcrd.Elasticsearch{}
	if err := c.Get(context.Background(), key, es); err != nil {
		return ""
	}
	return transportMarker(sts, es)
}

// waitObservedGeneration waits until the Elasticsearch observed generation is
// strictly greater than min, returning the new value.
func waitObservedGeneration(t *testing.T, c client.Client, key types.NamespacedName, min int64) int64 {
	es := &elasticsearchcrd.Elasticsearch{}
	var last int64
	isTimeout, err := test.RunWithTimeout(func() error {
		if err := c.Get(context.Background(), key, es); err != nil {
			t.Fatal(err)
		}
		last = es.GetStatus().GetObservedGeneration()
		if last > min {
			return nil
		}
		return errors.New("not yet updated")
	}, 30*time.Second, 1*time.Second)
	if err != nil || isTimeout {
		t.Fatalf("Elasticsearch not converged: %s", err.Error())
	}
	return last
}

// waitTransportMarkerChanged waits until the transport rollout marker differs
// from before (a rotation/rollout has happened).
func waitTransportMarkerChanged(t *testing.T, c client.Client, key types.NamespacedName, stsName, before string) {
	isTimeout, err := test.RunWithTimeout(func() error {
		current := readTransportMarker(c, key, stsName)
		if current != "" && current != before {
			return nil
		}
		return errors.New("marker not yet changed")
	}, 90*time.Second, 2*time.Second)
	if err != nil || isTimeout {
		t.Fatalf("transport rollout marker did not change: %s", err.Error())
	}
}

// waitTransportNodeCerts waits until the given node certs are present in (or
// removed from) the shared transport Secret.
func waitTransportNodeCerts(t *testing.T, c client.Client, key types.NamespacedName, nodes []string, present bool) {
	isTimeout, err := test.RunWithTimeout(func() error {
		es := &elasticsearchcrd.Elasticsearch{}
		if err := c.Get(context.Background(), key, es); err != nil {
			t.Fatal(err)
		}
		transport := &corev1.Secret{}
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsTransport(es)}, transport); err != nil {
			return err
		}
		for _, node := range nodes {
			_, ok := transport.Data[fmt.Sprintf("%s.crt", node)]
			if present && !ok {
				return fmt.Errorf("cert for node %s not yet present", node)
			}
			if !present && ok {
				return fmt.Errorf("cert for node %s not yet removed", node)
			}
		}
		return nil
	}, 90*time.Second, 2*time.Second)
	if err != nil || isTimeout {
		t.Fatalf("transport node certs not converged: %s", err.Error())
	}
}

// TestElasticsearchControllerScaleUp asserts that adding a node-group does NOT
// roll existing StatefulSets: the new node certs appear in the shared transport
// Secret while the existing pod-template rollout marker stays unchanged.
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerScaleUp() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-su-" + helper.RandomString(8), Namespace: "default"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{testNodeGroup("test", 2)})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	markerBefore := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.NotEmpty(t.T(), markerBefore)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	lastGen := es.GetStatus().GetObservedGeneration()
	es.Spec.NodeGroups = append(es.Spec.NodeGroups, testNodeGroup("data", 2))
	assert.NoError(t.T(), c.Update(ctx, es))
	waitObservedGeneration(t.T(), c, key, lastGen)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	waitTransportNodeCerts(t.T(), c, key, GetNodeGroupNodeNames(es, "data"), true)

	markerAfter := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.Equal(t.T(), markerBefore, markerAfter, "scale-up must not change the transport rollout marker")
}

// TestElasticsearchControllerScaleDown asserts that removing a node-group does
// NOT roll existing StatefulSets: the removed node certs disappear while the
// existing pod-template rollout marker stays unchanged.
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerScaleDown() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-sd-" + helper.RandomString(8), Namespace: "default"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{
		testNodeGroup("test", 1),
		testNodeGroup("data", 1),
	})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	markerBefore := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.NotEmpty(t.T(), markerBefore)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	lastGen := es.GetStatus().GetObservedGeneration()
	es.Spec.NodeGroups = es.Spec.NodeGroups[:1]
	assert.NoError(t.T(), c.Update(ctx, es))
	waitObservedGeneration(t.T(), c, key, lastGen)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	waitTransportNodeCerts(t.T(), c, key, []string{GetNodeGroupName(es, "data") + "-0"}, false)

	markerAfter := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.Equal(t.T(), markerBefore, markerAfter, "scale-down must not change the transport rollout marker")
}

// TestElasticsearchControllerCARotation asserts that a forced CA rotation bumps
// the transport rollout marker (full staged rollout).
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerCARotation() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-ca-" + helper.RandomString(8), Namespace: "default"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{testNodeGroup("test", 1)})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	markerBefore := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.NotEmpty(t.T(), markerBefore)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	if es.Annotations == nil {
		es.Annotations = map[string]string{}
	}
	es.Annotations["operator-sdk-extra.webcenter.fr/force-regenerate-tls"] = "true"
	assert.NoError(t.T(), c.Update(ctx, es))

	waitTransportMarkerChanged(t.T(), c, key, GetNodeGroupName(es, "test"), markerBefore)
}

// TestElasticsearchControllerLeafRenew asserts that a forced leaf regeneration
// bumps the transport rollout marker.
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerLeafRenew() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-lr-" + helper.RandomString(8), Namespace: "default"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{testNodeGroup("test", 1)})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	markerBefore := readTransportMarker(c, key, GetNodeGroupName(es, "test"))
	assert.NotEmpty(t.T(), markerBefore)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	if es.Annotations == nil {
		es.Annotations = map[string]string{}
	}
	es.Annotations["operator-sdk-extra.webcenter.fr/force-regenerate-certificates"] = "true"
	assert.NoError(t.T(), c.Update(ctx, es))

	waitTransportMarkerChanged(t.T(), c, key, GetNodeGroupName(es, "test"), markerBefore)
}

// TestElasticsearchControllerSANDrift asserts that changing the API certificate
// SANs re-issues the API leaf certificate (SAN set changes).
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerSANDrift() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-sd-" + helper.RandomString(8), Namespace: "default"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{testNodeGroup("test", 1)})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	api := &corev1.Secret{}
	assert.NoError(t.T(), c.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, api))
	before, err := certParse(api.Data["tls.crt"])
	assert.NoError(t.T(), err)

	es.Spec.Tls.SelfSignedCertificate = &shared.TlsSelfSignedCertificateSpec{
		AltNames: []string{"new.example.com"},
	}
	lastGen := es.GetStatus().GetObservedGeneration()
	assert.NoError(t.T(), c.Update(ctx, es))
	waitObservedGeneration(t.T(), c, key, lastGen)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	api = &corev1.Secret{}
	assert.NoError(t.T(), c.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: GetSecretNameForTlsApi(es)}, api))
	after, err := certParse(api.Data["tls.crt"])
	assert.NoError(t.T(), err)
	assert.Contains(t.T(), after.DNSNames, "new.example.com", "API cert must be re-issued with the new SAN")
	assert.NotEqual(t.T(), before.DNSNames, after.DNSNames)
}

func TestGetElasticsearchAddresses(t *testing.T) {
	newES := func(tlsEnabled bool) *elasticsearchcrd.Elasticsearch {
		return &elasticsearchcrd.Elasticsearch{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "default",
				Name:      "test",
			},
			Spec: elasticsearchcrd.ElasticsearchSpec{
				Tls: shared.TlsSpec{
					Enabled: ptr.To(tlsEnabled),
				},
				NodeGroups: []elasticsearchcrd.ElasticsearchNodeGroupSpec{
					{
						Name: "master",
						Deployment: shared.Deployment{
							Replicas: 2,
						},
					},
					{
						Name: "data",
						Deployment: shared.Deployment{
							Replicas: 1,
						},
					},
				},
			},
		}
	}

	t.Run("global service first then one pod DNS address per pod", func(t *testing.T) {
		addresses := GetElasticsearchAddresses(newES(false))
		assert.Equal(t, []string{
			"http://test-es.default.svc:9200",
			"http://test-master-es-0.test-master-headless-es.default.svc:9200",
			"http://test-master-es-1.test-master-headless-es.default.svc:9200",
			"http://test-data-es-0.test-data-headless-es.default.svc:9200",
		}, addresses)
	})

	t.Run("https scheme when TLS is enabled", func(t *testing.T) {
		addresses := GetElasticsearchAddresses(newES(true))
		assert.Equal(t, []string{
			"https://test-es.default.svc:9200",
			"https://test-master-es-0.test-master-headless-es.default.svc:9200",
			"https://test-master-es-1.test-master-headless-es.default.svc:9200",
			"https://test-data-es-0.test-data-headless-es.default.svc:9200",
		}, addresses)
	})

	t.Run("no node group only returns the global service", func(t *testing.T) {
		es := newES(false)
		es.Spec.NodeGroups = nil
		addresses := GetElasticsearchAddresses(es)
		assert.Equal(t, []string{"http://test-es.default.svc:9200"}, addresses)
	})

	t.Run("node group service first then its pod DNS addresses", func(t *testing.T) {
		addresses := GetNodeGroupElasticsearchAddresses(newES(false), "master")
		assert.Equal(t, []string{
			"http://test-master-es.default.svc:9200",
			"http://test-master-es-0.test-master-headless-es.default.svc:9200",
			"http://test-master-es-1.test-master-headless-es.default.svc:9200",
		}, addresses)
	})
}

// sumMetricSeries sums every series of the named Prometheus metric whose labels
// match the given ones. It reads the controller-runtime metrics registry, which
// also holds the elasticsearch_operator_* metrics and the controller-runtime
// built-ins.
func sumMetricSeries(t *testing.T, name string, match map[string]string) float64 {
	families, err := crmetrics.Registry.Gather()
	assert.NoError(t, err)

	total := 0.0
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, m := range family.GetMetric() {
			labels := make(map[string]string, len(m.GetLabel()))
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}

			matches := true
			for k, v := range match {
				if labels[k] != v {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}

			if m.GetCounter() != nil {
				total += m.GetCounter().GetValue()
			} else if m.GetGauge() != nil {
				total += m.GetGauge().GetValue()
			}
		}
	}

	return total
}

// waitMetricAbove waits until the sum of the matching metric series is strictly
// above the given value, and returns the last observed value.
func waitMetricAbove(t *testing.T, name string, match map[string]string, above float64, timeout time.Duration) float64 {
	var last float64
	isTimeout, err := test.RunWithTimeout(func() error {
		last = sumMetricSeries(t, name, match)
		if last > above {
			return nil
		}
		return fmt.Errorf("%s not yet above %v (current: %v)", name, above, last)
	}, timeout, time.Second)
	if err != nil || isTimeout {
		t.Fatalf("metric %s did not increase: %s", name, err)
	}

	return last
}

// TestElasticsearchControllerHotLoopPrevention asserts the SSA hot-loop
// prevention wiring end-to-end:
//   - a status-only update of the primary CR is dropped by the generation-changed
//     predicate (and counted as a filtered event),
//   - the StatefulSet classification is instrumented through the diff metrics,
//   - an unchanged cluster does not re-apply its StatefulSets,
//   - a spec change still triggers a reconcile,
//   - deletion still completes through the finalizer.
//
// Note: the SSA dry-run pre-filter reports a local diff for StatefulSets even in
// steady state, because the live object carries API-server defaults (revision
// history limit, pod management policy, container defaults, ...) that the expected
// object does not declare, while the SSA dry-run response does. The pre-filter
// therefore mostly reports result="performed" here, so this test does not assert
// on the skipped/performed split: it asserts the outcome that matters, that no
// StatefulSet is re-applied.
func (t *ElasticsearchControllerTestSuite) TestElasticsearchControllerHotLoopPrevention() {
	ctx := context.Background()
	c := t.k8sClient
	key := types.NamespacedName{Name: "t-es-hotloop-" + helper.RandomString(8), Namespace: "default"}
	controllerLabels := map[string]string{"controller": "elasticsearch"}

	es := newMinimalElasticsearch(key.Name, key.Namespace, []elasticsearchcrd.ElasticsearchNodeGroupSpec{testNodeGroup("test", 1)})
	assert.NoError(t.T(), c.Create(ctx, es))
	waitObservedGeneration(t.T(), c, key, 0)

	stsName := GetNodeGroupName(es, "test")
	sts := &appv1.StatefulSet{}
	assert.NoError(t.T(), c.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: stsName}, sts))
	resourceVersionBefore := sts.ResourceVersion

	// A status-only update does not bump metadata.generation, so the predicate
	// must drop the event and count it as filtered.
	filteredLabels := map[string]string{"controller": "elasticsearch", "event_type": "update"}
	filteredBefore := sumMetricSeries(t.T(), "elasticsearch_operator_predicate_filtered_events_total", filteredLabels)

	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	es.Status.Health = "green"
	assert.NoError(t.T(), c.Status().Update(ctx, es))

	waitMetricAbove(t.T(), "elasticsearch_operator_predicate_filtered_events_total", filteredLabels, filteredBefore, 30*time.Second)

	// Trigger a reconcile without changing the Elasticsearch spec: label a child
	// object the controller owns. The StatefulSet is then classified while
	// unchanged, which is the steady-state case the drift pre-filter targets.
	sa := &corev1.ServiceAccount{}
	assert.NoError(t.T(), c.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: GetServiceAccountName(es)}, sa))
	if sa.Labels == nil {
		sa.Labels = map[string]string{}
	}
	sa.Labels["hotloop-test"] = "true"
	assert.NoError(t.T(), c.Update(ctx, sa))

	// The StatefulSet classification is instrumented: the metrics adapter reports
	// either a skipped or a performed SSA dry-run for it.
	classificationsBefore := sumMetricSeries(t.T(), "elasticsearch_operator_ssa_dryrun_total", controllerLabels)
	waitMetricAbove(t.T(), "elasticsearch_operator_ssa_dryrun_total", controllerLabels, classificationsBefore, 60*time.Second)

	// Steady state: the unchanged StatefulSet must not be applied again.
	assert.NoError(t.T(), c.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: stsName}, sts))
	assert.Equal(t.T(), resourceVersionBefore, sts.ResourceVersion, "an unchanged cluster must not re-apply its StatefulSet")

	// Spec change: metadata.generation changes, so the reconcile must run.
	es = &elasticsearchcrd.Elasticsearch{}
	assert.NoError(t.T(), c.Get(ctx, key, es))
	lastObservedGeneration := es.GetStatus().GetObservedGeneration()
	es.Spec.NodeGroups[0].Deployment.Replicas = 2
	assert.NoError(t.T(), c.Update(ctx, es))
	waitObservedGeneration(t.T(), c, key, lastObservedGeneration)

	// Deletion must still complete: the apiserver bumps metadata.generation when
	// the deletion timestamp is set on an object with pending finalizers, so the
	// predicate lets the event through.
	gracePeriod := int64(0)
	assert.NoError(t.T(), c.Delete(ctx, es, &client.DeleteOptions{GracePeriodSeconds: &gracePeriod}))
	isTimeout, err := test.RunWithTimeout(func() error {
		if err := c.Get(ctx, key, &elasticsearchcrd.Elasticsearch{}); err != nil {
			if k8serrors.IsNotFound(err) {
				return nil
			}

			return err
		}

		return errors.New("not yet deleted")
	}, 60*time.Second, time.Second)
	assert.False(t.T(), isTimeout, "Elasticsearch must be deleted, finalizer removed")
	assert.NoError(t.T(), err)
}
