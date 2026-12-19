# Deployment settings for Cerebro


You can use the following setting to drive how to deploy Cerebro:
- **replicas** (number / required): The number of instances
- **resources** (object): The default resources for Cerebro pods. Default is empty. Read the [official doc to know the properties](https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/)
- **podTemplate** (object): The pod template to merge with the Cerebro pod template. Default is empty. Read the [official doc to know the properties](https://kubernetes.io/docs/concepts/workloads/pods/)
- **labels** (map of string): The labels to merge on pod. Default to `empty`.
- **annotations** (map of string): The annotations to merge on pod. Default to `empty`.
- **env** (slice of object): The environment variable to inject on Elasticsearch pod. Default to `empty`. Read the [official doc to know the properties](https://kubernetes.io/docs/tasks/inject-data-application/define-environment-variable-container/)
- **envFrom** (slice of object): The secret or configMap to inject as environement variable on Elasticsearch pod. Default to `empty`. Read the [official doc to know the properties](https://kubernetes.io/docs/tasks/inject-data-application/define-environment-variable-container/)
- **nodeSelector** (map of string): The node slector constraint. Default to `empty`. Read the [official doc to know the properties](https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/)
- **tolerations** (slice of object): The toleration to schedule pod on nodes. Default to `empty`. Read the [official doc to know the properties](https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/)
- **node** (string): It permit to set extra option on node process. Default to `empty`
- **configUpdateStrategy** (string): How changes to the generated configuration ConfigMap (`<name>-config-cb`) are applied to running pods. Default to `HotReload`. See the section below.

## Config update strategy

The operator generates the Cerebro configuration (`application.yaml`) in the ConfigMap `<name>-config-cb`, mounted in the pod via a projected volume on `/opt/cerebro/conf`. The `configUpdateStrategy` setting controls what happens when this configuration changes:

- **HotReload** (default): the pod is **not** restarted for hot-reloadable settings. Cerebro (image `ghcr.io/disaster37/cerebro` **>= 1.0.2**) watches the configuration file and applies reloadable settings in-process (`hosts`, `secret`, `es.gzip`, `rest.history.size`, `auth.settings`). Only changes to the **restart-required** fields roll the pod:
  - `basePath`
  - `data.path`
  - `auth.type`

  The operator tracks these fields with a scoped SHA-256 annotation on the pod template (`cerebro.k8s.webcenter.fr/restart-required-sha256`, computed over only these three values), so the Deployment rolls exactly when one of them changes, and never on hot-reloadable edits. This mirrors the `cerebro.io/restart-required-sha256` annotation of the [cerebro Helm chart](https://github.com/disaster37/cerebro).

- **Restart**: the full content of the generated ConfigMap is checksummed on the pod template, so **any** configuration change rolls the pod. Use this strategy when pinning a Cerebro image older than 1.0.2.

Notes:

- **Image version matters.** `HotReload` requires a Cerebro image with full config hot-reload (>= 1.0.2). Images `1.0.0`/`1.0.1` only hot-reload the `hosts` list, and older images do not hot-reload at all: the operator emits a warning event on the Cerebro resource in these cases. Unknown image tags are treated pessimistically (as not capable).
- **The in-process self-restart is disabled by the operator.** Cerebro >= 1.0.2 can exit with code 75 on restart-required changes so its supervisor restarts it (`CEREBRO_RESTART_ON_CONFIG_CHANGE`, default `true`). The operator sets this variable to `false` on the container (and owns it: a user-provided value is overridden), because the operator coordinates restarts itself through the pod-template annotation. Leaving it enabled would make every replica exit at once on a restart-required change, outside any rollout coordination.
- **Propagation is not instant.** When the ConfigMap changes, the kubelet updates the projected volume (typically 10-90s) and Cerebro polls/watches the file (default interval 30s). Hot-reloadable changes are therefore applied within a couple of minutes, without any pod restart.
- **Multiple replicas are supported.** Each pod keeps its own history database (embedded SQLite on the `emptyDir` `/data` volume), so the request history is per-pod and not shared between replicas. The session key is shared through the operator-generated Secret, so authentication remains coherent across replicas.
- You can override restart-required fields through `spec.config` or `spec.extraConfigs["application.yaml"]` (deep-merged over the generated config); changing them rolls the pod even under `HotReload`.

**cerebro.yaml**:
```yaml
apiVersion: cerebro.k8s.webcenter.fr/v1
kind: Cerebro
metadata:
  name: cerebro
  namespace: cluster-dev
spec:
  deployment:
    annotations:
      annotation1: my annotation
    labels:
      label1: my label
    env:
      - name: HTTP_PROXY
        value: 'http://squid.squid.svc:8080'
      - name: HTTPS_PROXY
        value: 'http://squid.squid.svc:8080'
      - name: NO_PROXY
        value: '.svc,localhost,127.0.0.1'
    envFrom:
      - secretRef:
          name: cerebro-env
    node: '--max-old-space-size=2048'
    replicas: 1
    resources:
      limits:
        cpu: '1'
        memory: 1Gi
      requests:
        cpu: 250m
        memory: 512Mi
    nodeSelector:
      project: cluster-dev
    tolerations:
    - effect: NoSchedule
      key: project
      operator: Equal
      value: cluster-dev
    podTemplate:
      spec:
        containers:
          - name: cerebro
            command:
              - custom command
```

**cerebro-env-secret.yaml**:
```yaml
apiVersion: v1
kind: Secret
metadata:
  name: cerebro-env
  namespace: cluster-dev
type: Opaque
data:
  ENV1: ++++++++
```
