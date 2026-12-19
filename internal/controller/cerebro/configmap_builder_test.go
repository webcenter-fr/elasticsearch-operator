package cerebro

import (
	"strings"
	"testing"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/test"
	"github.com/stretchr/testify/assert"
	cerebrocrd "github.com/webcenter-fr/elasticsearch-operator/api/cerebro/v1"
	elasticsearchcrd "github.com/webcenter-fr/elasticsearch-operator/api/elasticsearch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
)

func TestBuildConfigMap(t *testing.T) {
	var (
		o          *cerebrocrd.Cerebro
		esList     []elasticsearchcrd.Elasticsearch
		err        error
		configMaps []*corev1.ConfigMap
	)

	// When no target elasticsearch
	o = &cerebrocrd.Cerebro{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
			Name:      "test",
			Labels: map[string]string{
				"label1": "value1",
			},
			Annotations: map[string]string{
				"anno1": "value1",
			},
		},
		Spec: cerebrocrd.CerebroSpec{
			Config: ptr.To("basePath: /cerebro\n"),
			ExtraConfigs: map[string]string{
				"application.yaml": "rest:\n  history:\n    size: 100\n",
				"log4j.yml":        "log.test: test\n",
			},
		},
	}

	configMaps, err = buildConfigMaps(o, nil, nil)
	assert.NoError(t, err)
	test.EqualFromYamlFile[*corev1.ConfigMap](t, "testdata/configmap_default.yml", configMaps[0], scheme.Scheme)

	// When some elasticsearch targets
	o = &cerebrocrd.Cerebro{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
			Name:      "test",
		},
		Spec: cerebrocrd.CerebroSpec{},
	}

	esList = []elasticsearchcrd.Elasticsearch{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "es1",
				Namespace: "default",
			},
			Spec: elasticsearchcrd.ElasticsearchSpec{},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "es2",
				Namespace: "default",
			},
			Spec: elasticsearchcrd.ElasticsearchSpec{
				ClusterName: "test2",
			},
		},
	}

	configMaps, err = buildConfigMaps(o, esList, nil)

	assert.NoError(t, err)
	test.EqualFromYamlFile[*corev1.ConfigMap](t, "testdata/configmap_elasticsearch_targets.yml", configMaps[0], scheme.Scheme)

	// When some external
	o = &cerebrocrd.Cerebro{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
			Name:      "test",
		},
		Spec: cerebrocrd.CerebroSpec{},
	}

	esExternal := []cerebrocrd.ElasticsearchExternalRef{
		{
			Name:    "test1",
			Address: "https://test1.domain.local",
		},
		{
			Name:    "test2",
			Address: "https://test2.domain.local",
		},
	}

	configMaps, err = buildConfigMaps(o, nil, esExternal)

	assert.NoError(t, err)
	test.EqualFromYamlFile[*corev1.ConfigMap](t, "testdata/configmap_elasticsearch_external_targets.yml", configMaps[0], scheme.Scheme)
}

func TestBuildConfigMapWithInvalidConfig(t *testing.T) {
	o := &cerebrocrd.Cerebro{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
			Name:      "test",
		},
		Spec: cerebrocrd.CerebroSpec{},
	}
	o.Spec.Config = ptr.To("this: [is: not valid yaml")

	_, err := buildConfigMaps(o, nil, nil)
	assert.Error(t, err)
}

func TestRestartRequiredChecksum(t *testing.T) {
	base := `
secret: ""
basePath: /
data:
  path: /data/cerebro.db
auth:
  type: ""
  settings:
    username: admin
hosts:
  - name: es1
    host: https://es1:9200
`

	sum1, err := restartRequiredChecksum(base)
	assert.NoError(t, err)
	assert.NotEmpty(t, sum1)

	// Deterministic: same input gives the same hash.
	sum2, err := restartRequiredChecksum(base)
	assert.NoError(t, err)
	assert.Equal(t, sum1, sum2)

	// Hot-reloadable edits do not change the hash.
	for name, edited := range map[string]string{
		"hosts":          strings.Replace(base, "https://es1:9200", "https://es2:9200", 1),
		"auth.settings":  strings.Replace(base, "username: admin", "username: root", 1),
		"rest.history":   base + "rest:\n  history:\n    size: 100\n",
		"comment":        base + "# a comment\n",
		"unknown fields": base + "foo: bar\n",
	} {
		sum, err := restartRequiredChecksum(edited)
		assert.NoError(t, err, name)
		assert.Equal(t, sum1, sum, "hot-reloadable edit %q must not change the hash", name)
	}

	// Restart-required edits change the hash.
	for name, edited := range map[string]string{
		"basePath":  strings.Replace(base, "basePath: /", "basePath: /cerebro", 1),
		"data.path": strings.Replace(base, "path: /data/cerebro.db", "path: /other/cerebro.db", 1),
		"auth.type": strings.Replace(base, "type: \"\"", "type: basic", 1),
	} {
		sum, err := restartRequiredChecksum(edited)
		assert.NoError(t, err, name)
		assert.NotEqual(t, sum1, sum, "restart-required edit %q must change the hash", name)
	}

	// Missing restart-required keys parse as zero values without error.
	sum, err := restartRequiredChecksum("hosts: []\n")
	assert.NoError(t, err)
	assert.NotEmpty(t, sum)

	// Invalid YAML is an error.
	_, err = restartRequiredChecksum("this: [is: not valid yaml")
	assert.Error(t, err)
}
