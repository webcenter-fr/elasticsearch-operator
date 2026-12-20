# SSA Hot-Loop Prevention & Observability Plan v2 — elasticsearch-operator (library v3.0.10 edition)

**Goal:** adopt the optimizations shipped in `github.com/disaster37/operator-sdk-extra/v3 v3.0.10` instead of reimplementing them locally: generation-changed predicate with metrics, local drift pre-filter before SSA dry-run, status-write observability hooks, configurable rate limiter, and zero-default reconcile delays. Add Prometheus metrics + a PrometheusRule for hot-loop detection. SSA stays the apply mechanism; dry-run SSA stays the authoritative drift check (now skipped locally when nothing changed).

**Repo:** `/projects/elasticsearch-operator` (Go 1.27, controller-runtime v0.24.1, currently `operator-sdk-extra/v3 v3.0.9`).

**What changed vs the old plan** (`sssa-optimization-plan.md`) — these local workarounds are DELETED, replaced by library features:

| Old plan (local workaround) | v2 plan (library v3.0.10) |
|---|---|
| `internal/controller/common/predicate.go` custom `NewGenerationChangedPredicate` wrapper | `controller.NewGenerationChangedPredicate(controller.WithPredicateMetrics(...))` from `pkg/controller/predicate.go` |
| `common/drift.go` local `LocalDrift` + `DriftChecker` | `ssa.IsLocalDiff()` + `multiphase.CountingDriftChecker` + `multiphase.ClassifyObjectsWithOptions()` |
| `common/step_action.go` wrapper around `...WithDiff.Diff` | `multiphase.WithDriftChecker(...)` / `multiphase.WithDiffMetrics(...)` constructor options |
| `common/observer.go` hot-loop detector + per-controller `ObserveReconcile` defer | dropped; hot-loop detection via predicate/dry-run/status metrics + PrometheusRule alerts |
| `common/status.go` local `UpdateStatusIfChanged` | library `DeferStatusUpdate` already conditional; observability via `controller.WithStatusUpdateMetrics(...)` |
| hand-rolled rate limiter in `common/options.go` | `controller.NewControllerRateLimiter(base, max, qps, burst)` |
| custom `statefulsetDiff` dry-run-only classification | library `ssa.IsLocalDiff`/`ssa.DryRunApply`/`ssa.IsObjectDiff` + `multiphase.DriftChecker` |

---

## Library v3.0.10 API surface (verified against `/projects/operator-sdk-extra` @ fb092c4)

- `pkg/controller/predicate.go`:
  - `controller.NewGenerationChangedPredicate(opts ...PredicateOption) predicate.Predicate` — create/delete/generic always pass; update passes only when `metadata.generation` changed.
  - `controller.WithPredicateMetrics(m PredicateMetrics) PredicateOption`; `PredicateMetrics` interface = `EventFiltered(eventType string)`; const `PredicateEventUpdate = "update"`; `NopPredicateMetrics{}` provided.
- `pkg/controller/multiphase/multiphase_diff.go`:
  - `multiphase.DriftChecker` interface = `ForceDryRun(key ObjectKey) bool`; `ObjectKey{Namespace, Name string}`.
  - `multiphase.NewCountingDriftChecker(interval uint64) *CountingDriftChecker` — forces a real dry-run every interval-th call per key; interval < 1 clamps to 1 (= legacy always-dry-run).
  - `multiphase.DiffMetrics` interface = `DryRunSkipped(key ObjectKey)` / `DryRunPerformed(key ObjectKey)`; `NopDiffMetrics{}` provided.
  - `multiphase.ClassifyObjectsOptions{DriftChecker DriftChecker; Metrics DiffMetrics}`; `ClassifyObjectsWithOptions(ctx, c, expected, current, fieldManager, dryRun, opts)` — with `DriftChecker != nil && dryRun`, runs `ssa.IsLocalDiff(expected, current)` first and skips the dry-run PATCH when locally unchanged unless `ForceDryRun(key)`.
- `pkg/controller/multiphase/multiphasestep_action.go`:
  - `NewMultiPhaseStepReconcilerActionWithDiff[K, S](client, phaseName, conditionName, recorder, fieldManager, opts ...MultiPhaseStepReconcilerActionOption)` — variadic options.
  - `multiphase.WithDriftChecker(d DriftChecker)` and `multiphase.WithDiffMetrics(m DiffMetrics)` are `MultiPhaseStepReconcilerActionOption` (non-generic `func(*ClassifyObjectsOptions)`), used by `classifyDiff(..., dryRun=true)`.
  - Options are **inert on the simple variant** `NewMultiPhaseStepReconcilerAction` (always-apply, dryRun=false) — by design.
- `pkg/helper/ssa/diff.go`: `ssa.IsLocalDiff(expected, current client.Object) (changed bool, human string, err error)` (local, no API call; also strips apiVersion/kind); `ssa.DryRunApply(ctx, c, obj, fieldManager)`; `ssa.IsObjectDiff(current, predicted)`; `ssa.Normalize(u)` strips `managedFields`, `resourceVersion`, `generation`, `creationTimestamp`, `uid`, `status`, last-applied annotation — **top-level metadata only**.
- `pkg/controller/helper.go`:
  - `controller.NewControllerRateLimiter[T comparable](baseDelay, maxDelay time.Duration, qps float64, burst int) workqueue.TypedRateLimiter[T]`; consts `DefaultRateLimiterBaseDelay=1s`, `DefaultRateLimiterMaxDelay=1000s`, `DefaultRateLimiterQPS=10`, `DefaultRateLimiterBurst=100`; `DefaultControllerRateLimiter[T]()` = `NewControllerRateLimiter` with those defaults.
  - `controller.StatusUpdateMetrics` interface = `StatusUpdateSkipped()` / `StatusUpdatePerformed()`; `controller.WithStatusUpdateMetrics(m) StatusUpdateOption`; `controller.DeferStatusUpdate(ctx, c, o, logger, opts ...StatusUpdateOption)`.
- `pkg/controller/multiphase/multiphase_reconciler.go`: `multiphase.WithReconcileDelay(d)` / `multiphase.WithStepDelay(d)` options on `NewMultiPhaseReconciler`; **defaults are now 0** (`DefaultReconcileDelay = 0`, `DefaultStepDelay = 0`) — the old hard-coded 1s/1ms sleeps are gone unless opted in.

**Known library limitation (drives item 4):** the library's internal `controller.DeferStatusUpdate(ctx, c, o, logger)` calls (`multiphase_reconciler.go:144`, `remote/remote_reconciler.go:87`, `sentinel/sentinel_reconciler.go:74`) pass **no options**, and `NewMultiPhaseReconciler`/`NewRemoteReconciler` expose no option pass-through for them in v3.0.10. The repo has zero direct `DeferStatusUpdate` call sites (grep-verified). So `WithStatusUpdateMetrics` can only be wired where the repo itself calls `DeferStatusUpdate` — today nowhere; the adapter is still implemented and unit-tested so the one-line wiring is ready, and library-side pass-through is tracked as a follow-up. Do NOT fork `DeferStatusUpdate` locally.

---

## 1. Bump the library to v3.0.10

- **File:** `go.mod` (+ `go.sum`).
- **Command:** `go get github.com/disaster37/operator-sdk-extra/v3@v3.0.10 && go mod tidy`
- Change: `github.com/disaster37/operator-sdk-extra/v3 v3.0.9` → `v3.0.10`. No `replace` directive exists; none needed.
- **Backward compatibility:** v3.0.10 is additive (new options default to legacy behavior), except one intentional behavior change: reconcile/step delays default to 0 (see item 7 note). Field manager, apply semantics (`client.Apply` + `ForceOwnership`), and `DeferStatusUpdate` conditional-write behavior are unchanged.
- **Validation:** `go build ./...`, `go vet ./...`.

## 2. `NewGenerationChangedPredicate()` on all 22 controllers' `For(...)` watches

- **Files:** the 22 `SetupWithManager` files (one per controller):
  - `internal/controller/cerebro/cerebro_controller.go`
  - `internal/controller/discover/elasticsearch/elasticsearch_controller.go`
  - `internal/controller/discover/kafka/kafka_controller.go`
  - `internal/controller/discover/logstash/logstash_controller.go`
  - `internal/controller/elasticsearch/elasticsearch_controller.go`
  - `internal/controller/elasticsearchapi/{componenttemplate,indexlifecyclepolicy,indextemplate,license,role,rolemapping,snapshotlifecyclepolicy,snapshotrepository,user,watch}_controller.go`
  - `internal/controller/filebeat/filebeat_controller.go`
  - `internal/controller/kibana/kibana_controller.go`
  - `internal/controller/kibanaapi/{logstashpipeline,role,userspace}_controller.go`
  - `internal/controller/logstash/logstash_controller.go`
  - `internal/controller/metricbeat/metricbeat_controller.go`
- **Change per file** — only the `For(...)` line, e.g. `elasticsearch_controller.go`:

  ```go
  import (
      "sigs.k8s.io/controller-runtime/pkg/builder"
      "github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
      "github.com/webcenter-fr/elasticsearch-operator/internal/controller/common"
  )

  ctrlBuilder := ctrl.NewControllerManagedBy(mgr).
      For(&elasticsearchcrd.Elasticsearch{},
          builder.WithPredicates(controller.NewGenerationChangedPredicate(
              controller.WithPredicateMetrics(common.NewMetricsAdapter(name)),
          ))).
      Owns(&corev1.ConfigMap{}). // unchanged — NO predicate on Owns/Watches
      ...
      WithOptions(common.ControllerOptions(name)) // item 7
  ```

  - Use each package's existing name const (`name`, `userName`, … — e.g. `name = "elasticsearch"` in `elasticsearch_controller.go:66`, `userName = "user"` in `elasticsearchapi/user_controller.go:37`) or the reconciler's `name` field; it becomes the `controller` metric label and matches controller-runtime's own `controller` label for `Named(...)` controllers.
  - `builder.WithPredicates(...)` is a `ForOption` (controller-runtime v0.24 `pkg/builder/options.go:48`) — applies to the primary CR watch only.
- **Explicitly NOT applied** to `Owns(...)` (child resources — the statefulset upgrade gating in `statefulset_reconciler.go` depends on child *status* watch events, which do not bump the child generation) and NOT to `Watches(...)` map-func watches (Secrets/ConfigMaps have no meaningful generation; cross-CR watches like `watchElasticsearchMonitoring` stay unfiltered).
- **Edge cases (verified):**
  - *Deletion/finalizer flow is safe*: CRs don't support graceful deletion, so the apiserver's `markAsDeleting` (`k8s.io/apiserver/pkg/registry/generic/registry/store.go:1019-1029`) **bumps `metadata.generation` when `deletionTimestamp` is set** on an object with pending finalizers → the update event passes the predicate → `Delete()` runs → finalizer removed. Verified against apiserver v0.36.4 source.
  - *Operator's own finalizer add/remove* (`Update` on the CR) is metadata-only → no generation bump → event filtered; safe because the library explicitly returns `RequeueAfter: time.Millisecond` after finalizer writes (`multiphase_reconciler.go:75-77`, `remote_reconciler.go` likewise).
  - *Status-only updates* (all CRDs have the `status` subresource, so status writes never bump generation) are filtered — this is exactly the hot loop being killed.
  - *`IsReconcileIgnored` annotation toggling* is metadata-only → filtered; acceptable (the annotation exists to pause reconciles anyway).
  - controller-runtime's own caveat applies: for non-CR types generation can bump on metadata.annotations writes — irrelevant here since the predicate is only on CR `For` watches.
- **Test strategy:**
  - Unit: `internal/controller/common/metrics_adapter_test.go` — feed the adapter a filtered event, assert `testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test", controller.PredicateEventUpdate))` increments. Also directly unit-test `controller.NewGenerationChangedPredicate` behavior via fake objects (generation 1→2 passes, 1→1 filtered) — cheap, no envtest needed.
  - Envtest (`internal/controller/elasticsearch/elasticsearch_controller_test.go`): after the CR is Ready, do a `Status().Update` on the CR → assert no new `controller_runtime_reconcile_total{controller="elasticsearch"}` increments within a few seconds; then patch a spec field (generation bump) → assert a reconcile happens. Then `kubectl delete` the CR → assert finalizer removal completes (deletion works despite the predicate).
- **Backward compatibility:** spec changes, creates, deletes still enqueue exactly as before; only status/metadata-only update events of the primary CR are dropped.

## 3. Wire `WithDriftChecker(NewCountingDriftChecker(10))` + `WithDiffMetrics(...)` into `NewMultiPhaseStepReconcilerActionWithDiff` call sites

- **Call-site inventory (grep-verified):** exactly ONE repo file constructs `NewMultiPhaseStepReconcilerActionWithDiff`: `internal/controller/elasticsearch/statefulset_reconciler.go` (`newStatefulsetReconciler`, ~line 56). All other ~60 step reconcilers use the simple `NewMultiPhaseStepReconcilerAction` (always-apply classification, options inert by design), and the TLS saga steps (`rotation.NewTLSStep` / `workflow.NewWorkflowStepReconcilerActionWithDiff`) are library-internal constructors with no option pass-through in v3.0.10 — out of scope.
- **Change in `newStatefulsetReconciler`:**

  ```go
  multiphase.NewMultiPhaseStepReconcilerActionWithDiff[*elasticsearchcrd.Elasticsearch, *appv1.StatefulSet](
      client,
      StatefulsetPhase,
      StatefulsetCondition,
      recorder,
      common.FieldManager,
      multiphase.WithDriftChecker(common.SharedDriftChecker),   // = multiphase.NewCountingDriftChecker(10)
      multiphase.WithDiffMetrics(common.NewMetricsAdapter(name)), // name = "elasticsearch"
  )
  ```

  `MultiPhaseStepReconcilerActionOption` is non-generic (`func(*ClassifyObjectsOptions)`), so no type parameters are needed at the call site. These options take effect through the embedded action's `Diff` — see item 8 for how the override delegates to it.
- **Shared checker:** one package-level `var SharedDriftChecker = multiphase.NewCountingDriftChecker(10)` in `internal/controller/common/metrics_adapter.go` (interval 10: every 10th check per object key still does a real dry-run to catch server-side defaulting/mutating-webhook drift that `IsLocalDiff` cannot see). `CountingDriftChecker` is mutex-protected (safe for concurrent reconciles). Interval is tunable later via env without touching call sites.
- **Edge cases:**
  - First reconcile after upgrade: counter starts at 0 → `0 % 10 == 0`... note `ForceDryRun` increments first (`counts[key]++` then `% interval`), so the FIRST call per key returns `1 % 10 != 0` = false → local pre-filter active immediately; the first forced dry-run happens on the 10th call. Unchanged objects skip the API call from the very first reconcile. (If you want the first call to force a dry-run, construct with interval 1 = legacy behavior; not recommended.)
  - Dry-run errors still abort classification and requeue with backoff (library all-or-nothing semantics in `ClassifyObjectsWithOptions`) — unchanged.
  - SSA conflicts unchanged: real apply still uses `client.ForceOwnership`.
  - Map growth in `CountingDriftChecker`: keys are `ns/name` of child objects; bounded by the number of managed child resources (small per operator); acceptable, no eviction needed.
- **Test strategy:** unit-test in `common` that `SharedDriftChecker.ForceDryRun(key)` returns false 9 times then true on the 10th, per key. Envtest: reconcile an unchanged ES cluster repeatedly and assert `elasticsearch_operator_ssa_dryrun_total{result="skipped"}` increases while `{result="performed"}` stays low (≈ 1/10 of checks) and no StatefulSet is ever re-applied (`controller_runtime_reconcile_total` for child-driven events stable).
- **Backward compatibility:** with `interval=1` the checker reproduces legacy always-dry-run; with 10, dry-run PATCHes drop by ~90% in steady state; classification results are identical because a skipped dry-run is only skipped when the normalized local diff is empty (the same normalization the dry-run comparison uses, plus apiVersion/kind stripping).

## 4. Prometheus metrics adapter bridging the library callback interfaces

- **New file:** `internal/controller/common/metrics_adapter.go`

  ```go
  package common

  import (
      "github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
      "github.com/disaster37/operator-sdk-extra/v3/pkg/controller/multiphase"
  )

  // SharedDriftChecker forces a real SSA dry-run every 10th classification per
  // object key, so server-side defaulting drift is still caught periodically
  // while steady-state reconciles skip the dry-run API call.
  var SharedDriftChecker = multiphase.NewCountingDriftChecker(10)

  // MetricsAdapter bridges the operator-sdk-extra v3.0.10 callback interfaces
  // (controller.PredicateMetrics, multiphase.DiffMetrics, controller.StatusUpdateMetrics)
  // to the Prometheus counters declared in metric.go. One instance per controller,
  // carrying the controller name used as the `controller` label.
  type MetricsAdapter struct {
      controllerName string
  }

  func NewMetricsAdapter(controllerName string) *MetricsAdapter {
      return &MetricsAdapter{controllerName: controllerName}
  }

  var (
      _ controller.PredicateMetrics       = (*MetricsAdapter)(nil)
      _ multiphase.DiffMetrics             = (*MetricsAdapter)(nil)
      _ controller.StatusUpdateMetrics     = (*MetricsAdapter)(nil)
  )

  // EventFiltered implements controller.PredicateMetrics.
  func (a *MetricsAdapter) EventFiltered(eventType string) {
      PredicateFilteredEvents.WithLabelValues(a.controllerName, eventType).Inc()
  }

  // DryRunSkipped implements multiphase.DiffMetrics — local pre-filter found no
  // drift, the dry-run PATCH was not sent.
  func (a *MetricsAdapter) DryRunSkipped(key multiphase.ObjectKey) {
      SSADryRunTotal.WithLabelValues(a.controllerName, key.Namespace, key.Name, "skipped").Inc()
  }

  // DryRunPerformed implements multiphase.DiffMetrics — a real dry-run PATCH ran.
  func (a *MetricsAdapter) DryRunPerformed(key multiphase.ObjectKey) {
      SSADryRunTotal.WithLabelValues(a.controllerName, key.Namespace, key.Name, "performed").Inc()
  }

  // StatusUpdateSkipped implements controller.StatusUpdateMetrics.
  func (a *MetricsAdapter) StatusUpdateSkipped() {
      StatusUpdatesTotal.WithLabelValues(a.controllerName, "skipped").Inc()
  }

  // StatusUpdatePerformed implements controller.StatusUpdateMetrics.
  func (a *MetricsAdapter) StatusUpdatePerformed() {
      StatusUpdatesTotal.WithLabelValues(a.controllerName, "performed").Inc()
  }
  ```

  - No import cycle: `internal/controller/common` already sits below the library; the library never imports the operator.
  - **Wiring:** `EventFiltered` ← item 2 (`controller.WithPredicateMetrics`); `DryRunSkipped/Performed` ← item 3 (`multiphase.WithDiffMetrics`). `StatusUpdateSkipped/Performed` ← wire as `controller.DeferStatusUpdate(ctx, c, o, logger, controller.WithStatusUpdateMetrics(adapter))` at any repo call site that invokes `DeferStatusUpdate` directly — there are none today (grep-verified), so this half is adapter-ready + unit-tested only; library-internal status writes in the multiphase/remote/sentinel reconcilers can't receive options in v3.0.10 (see limitation note above). Tracked as follow-up; do not reimplement the defer locally.
- **Test strategy:** `internal/controller/common/metrics_adapter_test.go` with `github.com/prometheus/client_golang/prometheus/testutil`: call each method, assert the corresponding counter via `testutil.ToFloat64(...)`; assert the three interface satisfactions compile (the `var _` lines). Use unique controller names per test to avoid cross-test counter pollution.
- **Backward compatibility:** purely additive metrics.

## 5. New Prometheus metrics in `internal/controller/common/metric.go`

- **File:** `internal/controller/common/metric.go` — extend the existing `var` block and `init()`; keep `TotalErrors`, `ControllerErrors`, `ControllerInstances` untouched.

  ```go
  PredicateFilteredEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
      Name: "elasticsearch_operator_predicate_filtered_events_total",
      Help: "Watch events dropped by the generation-changed predicate (status/metadata-only updates of the primary CR — the self-triggered reconcile signal)",
  }, []string{"controller", "event_type"})

  SSADryRunTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
      Name: "elasticsearch_operator_ssa_dryrun_total",
      Help: "SSA dry-run classification outcomes per child object: result=skipped (local pre-filter avoided the dry-run PATCH) or performed (real dry-run PATCH ran)",
  }, []string{"controller", "namespace", "name", "result"})

  StatusUpdatesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
      Name: "elasticsearch_operator_status_updates_total",
      Help: "Deferred status subresource writes per controller: result=skipped (status unchanged, no API write) or performed (status written)",
  }, []string{"controller", "result"})
  ```

  and add all three to `metrics.Registry.MustRegister(...)` in `init()`.
- **Cardinality:** `namespace`/`name` on `SSADryRunTotal` follow the existing `ControllerErrors`/`ControllerInstances` pattern (already per-resource); `result`/`event_type` are bounded enums. No new high-cardinality labels.
- **Hot-loop detection semantics:** `predicate_filtered_events_total` rising = the operator's own (or others') non-generation writes are arriving and being filtered; `ssa_dryrun_total{result="performed"}` much higher than `skipped` = the pre-filter isn't skipping (real churn or a normalization gap); `status_updates_total{result="performed"}` rising per reconcile = status writes happening every loop. Combined with controller-runtime built-ins (`controller_runtime_reconcile_total`, `..._reconcile_errors_total`, `workqueue_depth`), these are the alertable signals (item 6).
- **Test strategy:** unit test in `metrics_adapter_test.go` (above) plus a registration test: `testutil.CollectAndCount` on `metrics.Registry`… simplest: assert `testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(...))` works after `init()` (panics on duplicate registration would fail any test in the package).
- **Backward compatibility:** additive only; existing `elasticsearch_operator_errors_*` series and dashboards unaffected. Metrics endpoint setup (`--metrics-bind-address`, ServiceMonitor `config/prometheus/monitor.yaml`) unchanged.

## 6. PrometheusRule with hot-loop alerting rules

- **New file:** `config/prometheus/prometheusrule.yaml` (the repo already depends on `github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring v0.93.1`, and `config/default` already ships `../prometheus` with the ServiceMonitor, so monitoring CRDs are already assumed by the default install):

  ```yaml
  apiVersion: monitoring.coreos.com/v1
  kind: PrometheusRule
  metadata:
    name: elasticsearch-operator
    namespace: system
    labels:
      prometheus: kube-prometheus
      role: alert-rules
  spec:
    groups:
    - name: elasticsearch-operator.hotloop
      rules:
      - alert: ElasticsearchOperatorReconcileHotLoop
        expr: sum by (controller, name) (rate(controller_runtime_reconcile_total[5m])) > 2
        for: 10m
        labels: {severity: warning}
        annotations:
          summary: "High reconcile rate on {{ $labels.controller }}/{{ $labels.name }}"
          description: "More than 2 reconciles/s sustained for one resource. Correlate with elasticsearch_operator_predicate_filtered_events_total and elasticsearch_operator_ssa_dryrun_total."
      - alert: ElasticsearchOperatorFilteredEventStorm
        expr: sum by (controller) (rate(elasticsearch_operator_predicate_filtered_events_total[5m])) > 5
        for: 10m
        labels: {severity: warning}
        annotations:
          summary: "Many non-generation watch events on {{ $labels.controller }} (filtered by the predicate)"
          description: "Status/metadata-only writes are generating watch events faster than 5/s. These are being filtered, but they indicate self-triggered writes; check elasticsearch_operator_status_updates_total{result=\"performed\"}."
      - alert: ElasticsearchOperatorStatusWriteLoop
        expr: sum by (controller) (rate(elasticsearch_operator_status_updates_total{result="performed"}[5m])) > 0.2
        for: 10m
        labels: {severity: warning}
        annotations:
          summary: "{{ $labels.controller }} writes status on most reconciles"
          description: "Status subresource is being written more than once per 5s per controller — a status field is dirtied every loop. Check OnSuccess/Configure status mutations."
      - alert: ElasticsearchOperatorDryRunPreFilterIneffective
        expr: |
          sum by (controller) (rate(elasticsearch_operator_ssa_dryrun_total{result="performed"}[15m]))
            > 0.9 * sum by (controller) (rate(elasticsearch_operator_ssa_dryrun_total[15m]))
        for: 15m
        labels: {severity: warning}
        annotations:
          summary: "SSA dry-run pre-filter rarely skips on {{ $labels.controller }}"
          description: "Over 90% of classifications run a real dry-run PATCH. Either the objects genuinely churn, or the local pre-filter sees a diff the dry-run does not (normalization gap, e.g. server-injected fields like pod-template creationTimestamp)."
    - name: elasticsearch-operator.health
      rules:
      - alert: ElasticsearchOperatorReconcileErrors
        expr: sum by (controller) (rate(controller_runtime_reconcile_errors_total[5m])) > 0
        for: 5m
        labels: {severity: critical}
      - alert: ElasticsearchOperatorWorkqueueBacklog
        expr: sum by (name) (workqueue_depth) > 100
        for: 15m
        labels: {severity: warning}
        annotations:
          description: "Workqueue depth above 100 — reconciles are backing up (hot loop or slow reconciles)."
  ```

- **Edits:**
  - `config/prometheus/kustomization.yaml`: add `- prometheusrule.yaml` to `resources:`.
  - `config/crd/externals/monitoring.coreos.com_prometheusrules.yaml` (NEW): vendor the PrometheusRule CRD so envtest suites (which load `config/crd/externals` wholesale — see `suite_test.go` `CRDDirectoryPaths`) and CRD-lint tooling accept the kind. Generate from the already-vendored module, e.g. `controller-gen crd paths=github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1 output:crd:dir=config/crd/externals` and keep only the `prometheusrules` file (do not overwrite the existing `monitoring.coreos.com_podmonitors.yaml`); alternatively copy from `github.com/prometheus-operator/prometheus-operator` release manifests. Do NOT add `externals/` to `config/crd/kustomization.yaml` — externals are test-only today (route/podmonitors CRDs must stay optional on install); `config/default` already requires monitoring CRDs via the ServiceMonitor.
  - Bundle: add `bundle/manifests/elasticsearch-operator-elasticsearch-operator-alert-rules_monitoring.coreos.com_v1_prometheusrule.yaml` (same content, bundle naming prefix) and add `prometheusrules.monitoring.coreos.com` to the CSV `customresourcedefinitions.owned` list in `bundle/manifests/*.clusterserviceversion.yaml` (podmonitors is already listed there, ~line 4042).
- **RBAC:** none — the operator only ships the manifest; reading PrometheusRules is the cluster Prometheus's concern.
- **Test strategy:** `kustomize build config/default | grep -A3 PrometheusRule`; validate the rules YAML parses (`yamllint` or `kubectl apply --dry-run=client` against envtest now that the CRD is in `config/crd/externals`); optionally `promtool check rules` in CI if available. Unit-level: none needed.
- **Backward compatibility:** additive; clusters without prometheus-operator already fail on the ServiceMonitor today, so no new install constraint is introduced.

## 7. `MaxConcurrentReconciles` + rate limiter via `NewControllerRateLimiter()`

- **New file:** `internal/controller/common/options.go`

  ```go
  package common

  import (
      "os"
      "strconv"
      "time"

      "github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
      "sigs.k8s.io/controller-runtime/pkg/controller"
      k8scontroller "sigs.k8s.io/controller-runtime/pkg/controller"
      "sigs.k8s.io/controller-runtime/pkg/reconcile"
  )

  // ControllerOptions returns the controller-runtime options shared by every
  // controller of this operator. All knobs are env-tunable; defaults reproduce
  // the previous behavior exactly:
  //   MAX_CONCURRENT_RECONCILES (default 1 — the old hard-coded global default)
  //   RATE_LIMITER_BASE_DELAY   (default controller.DefaultRateLimiterBaseDelay = 1s)
  //   RATE_LIMITER_MAX_DELAY    (default controller.DefaultRateLimiterMaxDelay = 1000s)
  //   RATE_LIMITER_QPS          (default controller.DefaultRateLimiterQPS = 10)
  //   RATE_LIMITER_BURST        (default controller.DefaultRateLimiterBurst = 100)
  func ControllerOptions(controllerName string) k8scontroller.Options {
      return k8scontroller.Options{
          MaxConcurrentReconciles: GetEnvInt("MAX_CONCURRENT_RECONCILES", 1),
          RateLimiter: controller.NewControllerRateLimiter[reconcile.Request](
              GetEnvDuration("RATE_LIMITER_BASE_DELAY", controller.DefaultRateLimiterBaseDelay),
              GetEnvDuration("RATE_LIMITER_MAX_DELAY", controller.DefaultRateLimiterMaxDelay),
              GetEnvFloat("RATE_LIMITER_QPS", controller.DefaultRateLimiterQPS),
              GetEnvInt("RATE_LIMITER_BURST", controller.DefaultRateLimiterBurst),
          ),
      }
  }

  func GetEnvInt(key string, def int) int             { if v, err := strconv.Atoi(os.Getenv(key)); err == nil { return v }; return def }
  func GetEnvFloat(key string, def float64) float64   { if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil { return v }; return def }
  func GetEnvDuration(key string, def time.Duration) time.Duration {
      if v, err := time.ParseDuration(os.Getenv(key)); err == nil { return v }
      return def
  }
  ```

  (The `controllerName` param is accepted for future per-controller metrics/logging and to keep call sites uniform; the rate limiter itself is per-controller already because it's set via `WithOptions`.)
- **Edits:** in all 22 `*_controller.go` files from item 2, replace

  ```go
  WithOptions(k8scontroller.Options{
      RateLimiter: controller.DefaultControllerRateLimiter[reconcile.Request](),
  })
  ```

  with

  ```go
  WithOptions(common.ControllerOptions(name))
  ```

  (drop the `controller.DefaultControllerRateLimiter` usage; keep the `controller` import if still used for `controller.Controller` embedding, else remove — check per file.)
- **`cmd/main.go`** (~line 188): keep the global fallback consistent with the same env var:

  ```go
  Controller: config.Controller{
      MaxConcurrentReconciles: common.GetEnvInt("MAX_CONCURRENT_RECONCILES", 1),
      RecoverPanic:            ptr.To(true),
  },
  ```

  (`cmd/main.go` already imports `internal/controller/common` for `common.KubernetesCapability`.)
- **`config/manager/manager.yaml`**: optionally add env defaults (`MAX_CONCURRENT_RECONCILES: "1"`, `RATE_LIMITER_BASE_DELAY: "1s"`, …) to the manager container so deployments can tune without rebuild — follow the existing env style in that file.
- **Reconcile/step delays:** v3.0.10 defaults them to 0 (`multiphase.WithReconcileDelay`/`WithStepDelay` opt-in). This is the intended hot-loop cost reduction — do NOT opt back in by default. The 9 multiphase-based controllers call `multiphase.NewMultiPhaseReconciler[K](c, name, finalizer, logger, recorder)` in their `NewXReconciler`; if envtest shows flakiness from the removed 1s status-propagation delay, pass `multiphase.WithReconcileDelay(1*time.Second)` there. `remote.NewRemoteReconciler` has no delay options (never had a sleep configurable).
- **Edge cases:** per-key serialization in controller-runtime workqueues is unchanged, so raising `MAX_CONCURRENT_RECONCILES` never reconciles the same CR concurrently; set it back to `1` via env to roll back without rebuild. Rate-limiter defaults are byte-identical to the old `DefaultControllerRateLimiter` (same composition: `MaxOf(exponential base→max, bucket qps/burst)`).
- **Test strategy:** `internal/controller/common/options_test.go` — with `t.Setenv`, assert defaults match the library constants (base 1s, max 1000s, qps 10, burst 100, MCR 1) and that env overrides are honored; assert the returned limiter is non-nil and `MaxConcurrentReconciles` matches. Envtest suites exercise the default path unchanged.
- **Backward compatibility:** with no env vars set, behavior is identical to v3.0.9 except the removed 1s/1ms sleeps (pure latency win, no semantic change — the sleeps were status-propagation workarounds; the library now documents opting back in).

## 8. `statefulset_reconciler.go`: library `IsLocalDiff`/`DriftChecker` instead of custom dry-run-only classification

- **File:** `internal/controller/elasticsearch/statefulset_reconciler.go`.
- **Current state:** `statefulsetReconciler` embeds `multiphase.MultiPhaseStepReconcilerActionWithDiff[*elasticsearchcrd.Elasticsearch, *appv1.StatefulSet]` and overrides `Diff` (~line 322), calling custom `classifyStatefulsets` (~line 682) → `statefulsetDiff` (~line 713) which does `ssa.DryRunApply` + hand-rolled `ssa.Normalize` + `reflect.DeepEqual` with a special strip of `spec.template.metadata.creationTimestamp` (absent from the library's `ssa.Normalize`, which only handles top-level `metadata.creationTimestamp`). `Read` already strips `Spec.Template.CreationTimestamp` on **current** StatefulSets (~line 100).
- **Change (Plan A — delegate to the library action wired in item 3):**
  1. In `Read`, also strip the pod-template creationTimestamp on **expected** StatefulSets, right before `read.SetExpectedObjects(expectedSts)` (~line 315):

     ```go
     for _, sts := range expectedSts {
         sts.Spec.Template.CreationTimestamp = metav1.Time{}
     }
     read.SetExpectedObjects(expectedSts)
     ```

     (without this, `ssa.IsLocalDiff` sees a diff on every reconcile and the pre-filter never skips).
  2. In the `Diff` override, replace the `classifyStatefulsets(...)` call with a delegation to the embedded action so the constructor options from item 3 take effect:

     ```go
     diff, res, err = r.MultiPhaseStepReconcilerActionWithDiff.Diff(ctx, o, read, data, logger)
     if err != nil {
         return diff, res, err
     }
     // ... existing upgrade-gating logic on diff.GetObjectsToUpdate() unchanged ...
     ```

     and delete `classifyStatefulsets` + `statefulsetDiff` entirely (the library's `ClassifyObjectsWithOptions` now does create/update/delete classification + diff strings).
- **Plan B (fallback, only if envtest shows phantom updates):** if the apiserver injects a non-null `spec.template.metadata.creationTimestamp` into dry-run responses, the every-10th forced dry-run would classify a phantom "update" (dangerous: the upgrade gating treats `NeedUpdate()` as a pending rollout). Then keep an explicit loop built from library primitives:

  ```go
  func classifyStatefulsets(ctx context.Context, c client.Client, expected, current []*appv1.StatefulSet, fieldManager string, checker multiphase.DriftChecker, metrics multiphase.DiffMetrics) (creates, updates, deletes []*appv1.StatefulSet, diffStrs []string, err error) {
      // ... same create/orphan bookkeeping as multiphase.ClassifyObjectsWithOptions ...
      for _, e := range expected {
          cur, ok := currentByName[e.GetName()]
          if !ok { creates = append(creates, e); continue }
          key := multiphase.ObjectKey{Namespace: e.GetNamespace(), Name: e.GetName()}
          if !checker.ForceDryRun(key) {
              changed, _, lErr := ssa.IsLocalDiff(e, cur)
              if lErr != nil { return nil, nil, nil, nil, lErr }
              if !changed {
                  if metrics != nil { metrics.DryRunSkipped(key) }
                  continue
              }
          }
          predicted, dErr := ssa.DryRunApply(ctx, c, e, fieldManager)
          if dErr != nil { return nil, nil, nil, nil, dErr }
          if metrics != nil { metrics.DryRunPerformed(key) }
          unstructured.RemoveNestedField(predicted.Object, "spec", "template", "metadata", "creationTimestamp") // apiserver-injected in dry-run responses
          changed, human, dErr := ssa.IsObjectDiff(cur, predicted)
          if dErr != nil { return nil, nil, nil, nil, dErr }
          if changed {
              updates = append(updates, e)
              diffStrs = append(diffStrs, fmt.Sprintf("Update object '%s':\n%s", e.GetName(), human))
          }
      }
      // ... orphans ...
  }
  ```

  Plan B still uses the library's `ssa.IsLocalDiff` / `DriftChecker` / `ssa.DryRunApply` / `ssa.IsObjectDiff` — only the StatefulSet-specific creationTimestamp strip stays local, because the library deliberately normalizes top-level metadata only.
- **Edge cases:**
  - Upgrade gating (`OnDiff`/Diff logic after classification: TLS blackout, `StatefulsetConditionUpgrade`, one-sts-at-a-time) operates on the returned diff lists — unchanged in both plans; verify the diff type returned by the embedded `Diff` is `multiphase.MultiPhaseDiff[*appv1.StatefulSet]` as the override signature requires.
  - `multiphase.AsWithDiff[...](newStatefulsetReconciler(...))` in `elasticsearch_controller.go:103` — the `AsWithDiff` wrapper delegates `Diff`/`OnDiff` to the inner action, so the override still runs; no change needed there.
  - envtest fast-path (`common.IsEnvtest()`) in the gating is untouched.
- **Test strategy:** envtest in `internal/controller/elasticsearch/` — create an ES cluster, wait Ready, record StatefulSet resourceVersions; reconcile again with no spec change → assert **zero** StatefulSet updates (`ssa_dryrun_total{result="skipped"}` increases, no `result="performed"` except the every-10th forced one, and no apply events); then change a spec field (e.g. nodeGroup replicas or image) → assert the right StatefulSets land in the update list and roll. Unit: none needed beyond item 3/4 tests (the classification is library code).
- **Backward compatibility:** classification results identical to the old custom code in steady state (the old code's normalize+strip is a subset of what Plan A/B preserve); apply path untouched (`client.Apply` + `ForceOwnership` + `common.FieldManager`).

---

## 9. Task checklist (execution order)

1. `go.mod`/`go.sum`: `go get github.com/disaster37/operator-sdk-extra/v3@v3.0.10 && go mod tidy`; `go build ./...`.
2. `internal/controller/common/metric.go`: add `PredicateFilteredEvents`, `SSADryRunTotal`, `StatusUpdatesTotal` + register in `init()`.
3. `internal/controller/common/metrics_adapter.go` (NEW): `MetricsAdapter` + `SharedDriftChecker = multiphase.NewCountingDriftChecker(10)` + interface assertions. Test: `metrics_adapter_test.go`.
4. `internal/controller/common/options.go` (NEW): `ControllerOptions(name)` via `controller.NewControllerRateLimiter` + env helpers. Test: `options_test.go`.
5. All 22 `*_controller.go`: `For(..., builder.WithPredicates(controller.NewGenerationChangedPredicate(controller.WithPredicateMetrics(common.NewMetricsAdapter(name)))))` + `WithOptions(common.ControllerOptions(name))`.
6. `cmd/main.go`: global `Controller.MaxConcurrentReconciles` from `common.GetEnvInt("MAX_CONCURRENT_RECONCILES", 1)`; optional env defaults in `config/manager/manager.yaml`.
7. `internal/controller/elasticsearch/statefulset_reconciler.go`: item 3 constructor opts + item 8 (Read-side expected strip, Diff delegation, delete `classifyStatefulsets`/`statefulsetDiff`; Plan B fallback documented).
8. `config/prometheus/prometheusrule.yaml` (NEW) + `config/prometheus/kustomization.yaml`; `config/crd/externals/monitoring.coreos.com_prometheusrules.yaml` (NEW); bundle manifest + CSV `owned` entry.
9. Tests: unit (items 3, 4, 5) + envtest additions in `internal/controller/elasticsearch/elasticsearch_controller_test.go` (predicate filtering, spec-change still reconciles, deletion/finalizer works, dry-run skip metrics, no StatefulSet re-apply when unchanged).
10. Validate: `make build` (generate+fmt+vet+build), `make test` (`ES_OPERATOR_ENVTEST=true`, full envtest suite), `kustomize build config/default | grep -A3 PrometheusRule`, `gofmt -l`, `go vet ./...`.

## 10. Definition of done

- `go.mod` uses operator-sdk-extra v3.0.10; `go build ./...` and `go vet ./...` clean.
- A status-only update of a watched CR produces zero new `controller_runtime_reconcile_total` for that controller (envtest green) while a spec change still reconciles, and CR deletion still completes (finalizer flow unaffected — generation bumps on `deletionTimestamp`).
- Two consecutive reconciles of an unchanged ES cluster: `elasticsearch_operator_ssa_dryrun_total{result="skipped"}` increases, no StatefulSet is re-applied, `elasticsearch_operator_predicate_filtered_events_total` counts the filtered self-events.
- `/metrics` exposes the three new `elasticsearch_operator_*` series plus existing series; ServiceMonitor unchanged.
- `kustomize build config/default` emits the PrometheusRule; bundle contains it and lists `prometheusrules.monitoring.coreos.com` as owned.
- Default configuration (no env vars) behaves like v3.0.9 minus the 1s/1ms sleeps and minus per-object dry-run PATCHes in steady state; `MAX_CONCURRENT_RECONCILES=1` + rate-limiter env vars allow tuning/rollback without rebuild.
