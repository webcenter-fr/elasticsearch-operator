package cerebro

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thoas/go-funk"
	cerebrocrd "github.com/webcenter-fr/elasticsearch-operator/api/cerebro/v1"
)

const (
	defaultImage   = "ghcr.io/disaster37/cerebro"
	defaultVersion = "1.0.2"

	// legacyVersion is the value the old CRD defaulted `spec.version` to. Existing
	// Cerebro resources have it persisted, and no `latest` tag exists upstream, so it
	// must be remapped to avoid ImagePullBackOff on upgrade.
	legacyVersion = "latest"

	// restartRequiredAnnotationKey is the pod-template annotation carrying the
	// scoped SHA-256 over only the restart-required config fields (basePath,
	// data.path, auth.type). Under HotReload it replaces the full generated
	// ConfigMap checksum so the Deployment rolls exactly when one of these
	// fields changes, mirroring the cerebro Helm chart design.
	restartRequiredAnnotationKey = cerebrocrd.CerebroAnnotationKey + "/restart-required-sha256"

	// cerebroRestartOnConfigChangeEnv disables the in-process exit-75 self-restart
	// of Cerebro >= 1.0.2. The operator coordinates config restarts itself through
	// restartRequiredAnnotationKey; leaving the self-restart enabled would make
	// every replica exit at once on a restart-required change, outside any rollout
	// coordination.
	cerebroRestartOnConfigChangeEnv = "CEREBRO_RESTART_ON_CONFIG_CHANGE"
)

// GetConfigMapName permit to get the configMap name that store the config
func GetConfigMapName(cb *cerebrocrd.Cerebro) (configMapName string) {
	return fmt.Sprintf("%s-config-cb", cb.Name)
}

// GetSecretNameForApplication permit to get the secret name for application
func GetSecretNameForApplication(cb *cerebrocrd.Cerebro) (secretName string) {
	return fmt.Sprintf("%s-application-cb", cb.Name)
}

// GetServiceName permit to get the service name
func GetServiceName(cb *cerebrocrd.Cerebro) (serviceName string) {
	return fmt.Sprintf("%s-cb", cb.Name)
}

// GetLoadBalancerName permit to get the load balancer name
func GetLoadBalancerName(cb *cerebrocrd.Cerebro) (serviceName string) {
	return fmt.Sprintf("%s-lb-cb", cb.Name)
}

// GetIngressName permit to get the ingress name
func GetIngressName(cb *cerebrocrd.Cerebro) (ingressName string) {
	return fmt.Sprintf("%s-cb", cb.Name)
}

// GetDeploymentName permit to get the deployment name
func GetDeploymentName(cb *cerebrocrd.Cerebro) (name string) {
	return fmt.Sprintf("%s-cb", cb.Name)
}

// GetContainerImage permit to get the image name
func GetContainerImage(cb *cerebrocrd.Cerebro) string {
	image := defaultImage
	if cb.Spec.Image != "" {
		image = cb.Spec.Image
	}

	return fmt.Sprintf("%s:%s", image, effectiveVersion(cb))
}

// effectiveVersion returns the resolved image version tag used for the container
// (remapping empty or legacy "latest" to defaultVersion, matching GetContainerImage).
func effectiveVersion(cb *cerebrocrd.Cerebro) string {
	if cb == nil || cb.Spec.Version == "" || cb.Spec.Version == legacyVersion {
		return defaultVersion
	}
	return cb.Spec.Version
}

// configReloadCapability describes what a Cerebro image tag can hot-reload.
type configReloadCapability int

const (
	// capabilityNone: no config hot reload at all (tags prior to 1.0.0).
	capabilityNone configReloadCapability = iota
	// capabilityHostsOnly: only the hosts list is hot-reloaded (1.0.0, 1.0.1).
	// The scoped restart-required hash is NOT safe with these tags: changes to
	// other fields (including auth.settings) would neither roll the pod nor be
	// reloaded in-process.
	capabilityHostsOnly
	// capabilityFull: full config hot reload with restart-required field
	// detection (>= 1.0.2, dev).
	capabilityFull
)

// configReloadCapabilityFor returns the hot-reload capability of a Cerebro image
// tag. Unknown or unparseable tags are treated pessimistically as capabilityNone.
func configReloadCapabilityFor(version string) configReloadCapability {
	if version == "dev" {
		return capabilityFull
	}

	parts := strings.Split(strings.TrimPrefix(version, "v"), ".")
	if len(parts) != 3 {
		return capabilityNone
	}
	nums := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return capabilityNone
		}
		nums[i] = n
	}

	switch {
	case nums[0] > 1, nums[0] == 1 && nums[1] > 0, nums[0] == 1 && nums[1] == 0 && nums[2] >= 2:
		return capabilityFull
	case nums[0] == 1 && nums[1] == 0:
		return capabilityHostsOnly
	default:
		return capabilityNone
	}
}

// shouldRolloutOnGeneratedConfigChange reports whether generated ConfigMap
// changes should roll the Deployment. Only the explicit Restart strategy
// does so; the zero value behaves as the HotReload default.
func shouldRolloutOnGeneratedConfigChange(cb *cerebrocrd.Cerebro) bool {
	if cb == nil {
		return false
	}
	return cb.Spec.Deployment.ConfigUpdateStrategy == cerebrocrd.ConfigUpdateStrategyRestart
}

// IsLegacyVersion returns true when spec.version still carries the obsolete
// `latest` value inherited from the previous CRD default.
func IsLegacyVersion(cb *cerebrocrd.Cerebro) bool {
	return cb.Spec.Version == legacyVersion
}

// getLabels permit to return global label must be set on all resources
func getLabels(cb *cerebrocrd.Cerebro, customLabels ...map[string]string) (labels map[string]string) {
	labels = map[string]string{
		"cluster":                       cb.Name,
		cerebrocrd.CerebroAnnotationKey: "true",
	}
	for _, label := range customLabels {
		for key, val := range label {
			labels[key] = val
		}
	}

	labels = funk.UnionStringMap(labels, cb.Labels)

	return labels
}

// getAnnotations permit to return global annotations must be set on all resources
func getAnnotations(cb *cerebrocrd.Cerebro, customAnnotation ...map[string]string) (annotations map[string]string) {
	annotations = map[string]string{
		cerebrocrd.CerebroAnnotationKey: "true",
	}
	for _, annotation := range customAnnotation {
		for key, val := range annotation {
			annotations[key] = val
		}
	}

	return annotations
}
