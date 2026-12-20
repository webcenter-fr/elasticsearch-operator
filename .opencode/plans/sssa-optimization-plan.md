# SSA Hot-Loop Prevention & Observability Plan — elasticsearch-operator

**Goal:** prevent SSA-induced reconciliation hot loops (the operator's own writes triggering watch events that trigger more reconciles), keep Server-Side Apply (SSA) as the apply mechanism, add Prometheus metrics + alerting out of the box, and make status writes conditional. Dry-run SSA on *every* reconcile is kept as the correctness backstop but is no longer paid on every object of every reconcile.

**Repo:** `/projects/elasticsearch-operator` (Go 1.27, controller-runtime v0.24.1, `github.com/disaster37/operator-sdk-extra/v3 v3.0.9`).

---

## 0. Findings from the codebase audit (read this first — it drives every decision)

### 0.1 Controllers and setup (22 controllers, all identical pattern)
Every controller's `SetupWithManager` looks like this (example: `internal/controller/elasticsearch/elasticsearch_controller.go:172-208`):

```go
ctrlBuilder := ctrl.NewControllerManagedBy(mgr).
    For(&somecrd.SomeCR{}).
    Owns(&corev1.ConfigMap{}). ... /* many Owns(...) */ .
    Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(watchSecret(...))).
    WithOptions(k8scontroller.Options{
        RateLimiter: controller.DefaultControllerRateLimiter[reconcile.Request](),
    })
```

Files to touch (one `*_controller.go` each):
- `internal/controller/cerebro/cerebro_controller.go`
- `internal/controller/discover/elasticsearch/elasticsearch_controller.go`
- `internal/controller/discover/kafka/kafka_controller.go`
- `internal/controller/discover/logstash/logstash_controller.go`
- `internal/controller/elasticsearch/elasticsearch_controller.go`
- `internal/controller/elasticsearchapi/{componenttemplate,indexlifecyclepolicy,indextemplate,license,role,rolemapping,snapshotlifecyclepolicy,snapshotrepository,user,watch}_controller.go` (10 files)
- `internal/controller/filebeat/filebeat_controller.go`
- `internal/controller/kibana/kibana_controller.go`
- `internal/controller/kibanaapi/{logstashpipeline,role,userspace}_controller.go` (3 files)
- `internal/controller/logstash/logstash_controller.go`
- `internal/controller/metricbeat/metricbeat_controller.go`

Facts established by audit:
- **No predicates anywhere** (`grep predicate.` → only unrelated `upgrade_predicates.go` domain logic). Every watch event (including status-only updates of the watched CR) enqueues a reconcile.
- **No per-controller `MaxConcurrentReconciles`**; global default in `cmd/main.go:190-193` is `Controller: config.Controller{MaxConcurrentReconciles: 1, RecoverPanic: ptr.To(true)}`.
- Rate limiter everywhere is `controller.DefaultControllerRateLimiter` (library `pkg/controller/helper.go:115`): `MaxOf(exponential 1s→1000s, bucket 10 qps / burst 100)`.
- `Named(...)` is used only by `discoverElasticsearch`, `discoverLogstash`, `discoverKafka`, `elasticsearch-role`, `kibana-role`; other controllers get controller-runtime's default name (lowercased kind). This name is the `controller` label in controller-runtime metrics.

### 0.2 SSA usage
- `FieldManager = "elasticsearch-operator"` in `internal/controller/common/controller.go:17`.
- Library step reconcilers (`multiphase.DefaultMultiPhaseStepReconcilerActionWithDiff`, `multiphasestep_action.go:239-241`) **always** classify with SSA dry-run: `classifyDiff(..., dryRun=true)` → `ClassifyObjects` (`multiphase_diff.go:215`) → `ssa.DryRunApply(ctx, c, expected, fieldManager)` **once per expected object per reconcile** (a dry-run `PATCH` API call each). Apply itself is `c.Patch(ctx, obj, client.Apply, client.FieldOwner(fm), client.ForceOwnership)`.
- `internal/controller/elasticsearch/statefulset_reconciler.go:686-737` has a custom `classifyStatefulsets`/`statefulsetDiff` that also calls `ssa.DryRunApply` per StatefulSet and additionally strips `spec.template.metadata.creationTimestamp` (which the API server injects into dry-run responses) from both sides before `reflect.DeepEqual`.
- `ssa.Normalize` (`pkg/helper/ssa/diff.go:63`) strips `managedFields`, `resourceVersion`, `generation`, `creationTimestamp`, `uid`, `status`, and the `kubectl.kubernetes.io/last-applied-configuration` annotation — reusable for a local (API-call-free) drift check.
- The simple (non-diff) step variant classifies with `dryRun=false` = always-apply.

### 0.3 Status writes (audit result)
- The repo itself contains **zero direct `Status().Update/Patch` calls** (only `scripts/clean-crd.go`, unrelated). All status persistence flows through the library's `controller.DeferStatusUpdate` (`pkg/controller/helper.go:225-252`), used by both the multiphase reconciler (`multiphase_reconciler.go:92`) and the remote reconciler (`remote/remote_reconciler.go:87`). It deep-copies the status at reconcile start and only calls `c.Status().Update(ctx, o)` when `!reflect.DeepEqual(snapshot, currentStatus)` — i.e. **status writes are already conditional**, but invisible (no metric, no log at Info level) and untested.
- In-repo status *mutations* happen every reconcile (harmless only because of the conditional write): e.g. `elasticsearch_controller.go` `Configure` sets `o.Status.Health` / `o.Status.IsBootstrapping` (~line 223-250); `OnSuccess` (~line 281-294) deliberately does `SetConditions(nil)` → library OnSuccess → `SetConditions(conditions)` "to avoid to update status each time"; step reconcilers set conditions via `condition.SetStatusCondition` (only bumps `LastTransitionTime` when the condition *status* changes — safe).
- **Unconditional non-status writes that generate watch events:** finalizer add/remove via `h.Client().Update(ctx, o)` (library `multiphase_reconciler.go:75,126` and `remote_reconciler.go:75,116`; plus repo sites `elasticsearch_controller.go:265`, `networkpolicy_reconciler.go:132,139`, `cerebro/configmap_reconciler.go:74,85,97`, `cerebro_controller.go:211`) — these are metadata-only updates on CRs, so they do **not** bump `generation`; a `GenerationChangedPredicate` on the primary CR filters the resulting update events (the code already requeues explicitly after finalizer changes, so nothing is lost). `elasticsearchapi/user_reconciler.go:127` updates a child Secret (fine).
- All CRDs have the `status` subresource enabled (verified in `config/crd/bases/*.yaml`, e.g. `elasticsearches.yaml:6652`), so main-resource `Update()` never touches status.
- Hot-loop amplifier in the library: `multiphase_reconciler.go:57` sleeps **1s at the start of every reconcile** and 1ms between steps; combined with `RequeueAfter` loops in `statefulset_reconciler.go` (17 occurrences), any self-triggered event is expensive.

### 0.4 Metrics & deployment
- Existing custom metrics in `internal/controller/common/metric.go` (registered on `sigs.k8s.io/controller-runtime/pkg/metrics.Registry` in `init()`): `elasticsearch_operator_errors_total` (counter), `elasticsearch_operator_errors_controller` (gauge vec `controller,namespace,name`), `elasticsearch_operator_instances_controller` (gauge vec). Used in each controller's `Configure`/`Delete`/`OnError`/`OnSuccess`.
- controller-runtime built-ins already exported on the same registry: `controller_runtime_reconcile_total{controller,name}`, `..._reconcile_errors_total`, `..._reconcile_time_seconds` (histogram), `..._worker_count`, `..._active_workers`, `..._reconcile_timeouts_total`, and `workqueue_*` (`workqueue_depth{name}`, `workqueue_adds_total`, `workqueue_queue_duration_seconds`, `workqueue_work_duration_seconds`, `workqueue_retries_total`, ...).
- Metrics endpoint: `cmd/main.go` flags `--metrics-bind-address` (default `"0"` = disabled in code, patched to `:8443` by `config/default/manager_metrics_patch.yaml`), `--metrics-secure` (default true, authn/authz via `filters.WithAuthenticationAndAuthorization`, RBAC in `config/rbac/metrics_reader_role.yaml`). Service `config/default/metrics_service.yaml` (port 8443), ServiceMonitor `config/prometheus/monitor.yaml` (included from `config/default/kustomization.yaml` via `../prometheus`).
- **No PrometheusRule / alert rules exist anywhere** (`config/`, `bundle/`). `config/crd/externals/` contains only `crd-route.yaml` and `monitoring.coreos.com_podmonitors.yaml` — the `prometheusrules` CRD is **not** vendored yet. OLM bundle at `bundle/manifests/` has the ServiceMonitor but no rules.
- Env-based config pattern exists: `helper.GetWatchNamespaceFromEnv()`, `helper.GetKubeClientTimeoutFromEnv()`, `helper.GetLogrusLogLevelFromEnv()` in `cmd/main.go` — follow the same pattern for new knobs.

### 0.5 Tests
- `make test` = `KUBEBUILDER_ASSETS="$(shell setup-envtest use 1.36.0 -p path)" ES_OPERATOR_ENVTEST=true go test -p 1 -v -coverprofile cover.out.tmp -timeout 1200s -count 1 ./api/... ./internal/controller/... ./pkg/...` (Makefile:115-117). `make vet` = `go vet ./...`; `make build` = generate+fmt+vet+`go build`.
- Each controller package has an envtest `suite_test.go` (e.g. `internal/controller/elasticsearch/suite_test.go`: envtest with CRDs from `config/crd/bases` + `config/crd/externals`, webhook from `config/webhook`, manager with metrics server, then `NewXReconciler(...).SetupWithManager(mgr)`). `internal/controller/common/` uses plain unit tests (`controller_test.go` with `testify`).

---

## 1. Predicates: `GenerationChangedPredicate` on the primary CR watch

**What:** add a wrapper predicate in the `common` package that behaves exactly like `predicate.GenerationChangedPredicate` (create/delete/generic pass; update passes only when `metadata.generation` changed) **plus** counts filtered-out update events in a metric (the key hot-loop signal).

**New file:** `internal/controller/common/predicate.go`

```go
package common

import (
    "sigs.k8s.io/controller-runtime/pkg/client"
    "sigs.k8s.io/controller-runtime/pkg/event"
    "sigs.k8s.io/controller-runtime/pkg/predicate"
)

// NewGenerationChangedPredicate returns a predicate that drops update events
// whose metadata.generation did not change (i.e. status-only or metadata-only
// writes — including the operator's own SSA status writes). Create, Delete and
// Generic events always pass. Filtered update events are counted in
// PredicateFilteredEvents.
func NewGenerationChangedPredicate(controllerName string) predicate.Predicate {
    p := predicate.GenerationChangedPredicate{}
    return predicate.Funcs{
        CreateFunc:  func(e event.CreateEvent) bool { return true },
        DeleteFunc:  func(e event.DeleteEvent) bool { return true },
        GenericFunc: func(e event.GenericEvent) bool { return true },
        UpdateFunc: func(e event.UpdateEvent) bool {
            if e.ObjectOld == nil || e.ObjectNew == nil {
                PredicateFilteredEvents.WithLabelValues(controllerName, "unknown", "update").Inc()
                return false
            }
            if e.ObjectNew.GetGeneration() != e.ObjectOld.GetGeneration() {
                return true
            }
            PredicateFilteredEvents.WithLabelValues(controllerName, e.ObjectNew.GetObjectKind().GroupVersionKind().Kind, "update").Inc()
            return false
        },
    }
}

var _ = p // keep predicate.GenerationChangedPredicate semantics documented; Funcs above mirrors it
```

(Implementation note: `predicate.GenerationChangedPredicate` in controller-runtime v0.24 is `TypedGenerationChangedPredicate[client.Object]` with exactly the Create/Delete/Generic=true + generation-changed Update semantics shown; the explicit `Funcs` form is used so the filtered-event counter can be attached. `builder.WithPredicates(...)` accepts it per-watch.)

**Where to apply:** in each of the 22 `SetupWithManager` files, change the `For(...)` line only:

```go
ctrlBuilder := ctrl.NewControllerManagedBy(mgr).
    For(&elasticsearchcrd.Elasticsearch{}, builder.WithPredicates(common.NewGenerationChangedPredicate(name))).
    Owns(...). /* unchanged */
```

- `builder` = `sigs.k8s.io/controller-runtime/pkg/builder`; `name` is the existing package const (e.g. `name = "elasticsearch"` in `elasticsearch_controller.go:66`).
- **Do NOT add the predicate to `Owns(&appv1.StatefulSet{})` / `Owns(&appv1.Deployment{})`** in the elasticsearch/filebeat/logstash/metricbeat/kibana controllers: those controllers' upgrade gating (`statefulset_reconciler.go` Diff, `localhelper.IsOnStatefulSetUpgradeState`) depends on child *status* watch events, which do not bump the child generation.
- **Do NOT add it to `Watches(&corev1.Secret{}, ...)` / `Watches(&corev1.ConfigMap{}, ...)`** map-func watches: Secrets/ConfigMaps have no meaningful generation, so their data-change updates would be dropped. Leave all `Watches(...)` unfiltered.
- Optionally also filter the cross-CR watch `Watches(&elasticsearchcrd.Elasticsearch{}, handler.EnqueueRequestsFromMapFunc(watchElasticsearchMonitoring(...)))` in `elasticsearch_controller.go:188` with the same predicate (monitoring-ref changes are spec changes → generation bump; status-only updates of other clusters get filtered).
- Edge cases: (a) finalizer add/remove by the operator is a metadata-only `Update` → no generation bump → event filtered; safe because the library explicitly returns `RequeueAfter: 1ms` after finalizer writes; (b) all CRDs have the status subresource, so status writes never bump generation — this is exactly the loop we kill; (c) `IsReconcileIgnored` annotation toggling is metadata-only and would be filtered — acceptable (annotation is meant to pause reconciles anyway); (d) envtest: webhook defaulting mutations happen server-side before generation assignment, so they still trigger reconciles.

**Tests:** `internal/controller/common/predicate_test.go` — unit-test the `Funcs` with fake objects (generation 1→2 passes; 1→1 filtered and counter incremented; create/delete/generic pass; nil objects filtered). Envtest test in `internal/controller/elasticsearch/elasticsearch_controller_test.go`: after the CR is Ready, do a `Status().Update` (e.g. set an annotation on status/health) → assert `elasticsearch_operator_reconcile_total` for that key does not increase within a few seconds; then change a spec field (bumps generation) → assert a reconcile happens. Use `testutil.ToFloat64(common.ReconcileTotal...)` from `github.com/prometheus/client_golang/prometheus/testutil`.

---

## 2. Conditional status writes — audit + guardrails

**Audit conclusion (section 0.3):** the only status write path is the library's `DeferStatusUpdate`, already conditional via `reflect.DeepEqual`. The work here is to (a) lock the behavior in with tests, (b) make writes observable, (c) provide a repo-owned conditional helper for any direct status write and for observing status changes, and (d) fix status *mutations* that are needlessly dirty.

**New file:** `internal/controller/common/status.go`

```go
package common

// UpdateStatusIfChanged writes obj's status subresource only when it differs
// from the status snapshot taken before mutate ran. Returns written=true when
// an API write happened. Use for any direct status write in this repo.
func UpdateStatusIfChanged(ctx context.Context, c client.Client, obj client.Object, log *logrus.Entry) (written bool, err error)
// implemented with controller.GetObjectStatus + copystructure-style deep copy
// (mirror the library's DeferStatusUpdate), then c.Status().Update(ctx, obj),
// incrementing StatusWrites.WithLabelValues(controller, ns, name, "true/false").

// StatusFingerprint(obj client.Object) string  // sha256 of JSON of GetObjectStatus; used by the observer.
```

**Changes:**
1. `internal/controller/common/metric.go` — add `StatusWrites` counter vec `elasticsearch_operator_status_writes_total{controller,namespace,name,written}` (extend the existing var block + `init()` registration; keep `TotalErrors`, `ControllerErrors`, `ControllerInstances` untouched).
2. New observer (section 4) records status writes per key by fingerprinting `o.Status` before/after each reconcile — this makes the library's conditional write visible without modifying the library.
3. `internal/controller/elasticsearch/elasticsearch_controller.go` `Configure` (~line 223-250): only assign `o.Status.Health` when different (`if o.Status.Health != health { o.Status.Health = health }`) — cosmetic but makes the DeepEqual cheap and the diff logs meaningful. Same for `IsBootstrapping`. Do the same in the other controllers' `Configure` (`discover/*/[a-z]*_controller.go`, `filebeat`, `kibana`, `logstash`, `metricbeat`, `cerebro`) where they set status fields unconditionally.
4. Grep-verified: no `LastTransitionTime: metav1.Now()` unconditional sets exist in the repo; conditions go through `condition.SetStatusCondition` which preserves `LastTransitionTime` on no-op. Keep it that way — add a lint-style unit test asserting that two consecutive `OnSuccess`-equivalent condition sets produce identical status (lock in `elasticsearch_controller.go:287-293` behavior).

**Test:** envtest in `elasticsearch_controller_test.go`: create ES CR → wait Ready → record `es.ResourceVersion` and `status` fingerprint → wait 15s (several would-be reconciles) → re-Get → assert `ResourceVersion` unchanged (no self-triggered status write) and `testutil.ToFloat64(common.StatusWrites...)` unchanged; then patch spec → assert reconcile happens and eventually `StatusWrites{written="true"}` incremented at most once per actual change.

---

## 3. Dry-run SSA: keep, but stop paying for it on every object of every reconcile

**Decision: KEEP `ssa.DryRunApply` as the authoritative drift check; SUPPLEMENT it with a local (API-call-free) normalized pre-filter; do NOT replace it with pure local diff and do NOT drop the diff (always-apply).**

Rationale:
- The dry-run diff is what currently prevents perpetual applies (unchanged objects are skipped → no write → no watch event → no loop). Removing it (always-apply variant, `dryRun=false`) means one real SSA `PATCH` per object per reconcile; although a no-change apply does not bump resourceVersion, it still costs an API call per object and any flapping field becomes a write loop.
- Pure local diff has false negatives (server-side defaulting/normalization, e.g. the pod-template `creationTimestamp` issue already discovered in `statefulset_reconciler.go:81`) → missed drift until something else triggers a reconcile.
- The cost being optimized is the **dry-run API call per object per reconcile**, not the apply. In steady state a local normalized comparison should say "no drift" and skip the API call entirely.

**New file:** `internal/controller/common/drift.go`

```go
package common

// LocalDrift compares expected vs current without any API call, after
// normalizing both sides with ssa.Normalize plus stripping server-injected
// fields (pod-template creationTimestamp for workload objects).
// Returns true when a server-side dry-run could change the classification.
func LocalDrift(expected, current client.Object) (bool, error)

// DriftChecker throttles forced full dry-runs: every Nth check per object key
// runs the authoritative SSA dry-run even when the local comparison says "no
// drift", to catch server-side defaulting drift.
type DriftChecker struct { mu sync.Mutex; n int; counts map[string]int }
func NewDriftChecker(period int) *DriftChecker          // period = e.g. 10
func (d *DriftChecker) ShouldDryRun(key string) bool      // true every `period`-th call for key
```

Implementation of `LocalDrift`: convert both to `unstructured` via `runtime.DefaultUnstructuredConverter`, apply `ssa.Normalize` to both, additionally `unstructured.RemoveNestedField(u, "spec","template","metadata","creationTimestamp")` when present, then `reflect.DeepEqual` (same normalization as `statefulsetDiff` in `statefulset_reconciler.go:719-737`).

**Apply at the two dry-run call sites:**
1. `internal/controller/elasticsearch/statefulset_reconciler.go` — rewrite `statefulsetDiff` (~line 713-737):
   ```go
   func statefulsetDiff(ctx, c, expected, current, fieldManager, checker *common.DriftChecker) (bool, error) {
       key := current.GetNamespace() + "/" + current.GetName()
       local, err := common.LocalDrift(expected, current)
       if err != nil { return false, err }
       if !local && !checker.ShouldDryRun(key) {
           SSADryRun.WithLabelValues(name, "StatefulSet", "skipped_local").Inc()
           return false, nil
       }
       predicted, err := ssa.DryRunApply(ctx, c, expected, fieldManager)
       ... // existing normalize + DeepEqual, but now also:
       SSADryRun.WithLabelValues(name, "StatefulSet", result).Inc() // "changed"|"unchanged"|"error"
       return changed, nil
   }
   ```
   `classifyStatefulsets` (~line 686) passes the checker through; the checker is a package-level singleton `var stsDriftChecker = common.NewDriftChecker(10)`.
2. The generic library path (`multiphase.DefaultMultiPhaseStepReconcilerActionWithDiff.Diff` → `ClassifyObjects(dryRun=true)`) cannot be edited (module cache), so wrap it: **new file** `internal/controller/common/step_action.go` with
   ```go
   type LocalFirstDiffStepAction[K multiphase.MultiPhaseObject-ish, S client.Object] struct {
       multiphase.MultiPhaseStepReconcilerActionWithDiff[K, S] // embedded
   }
   func WrapWithLocalFirstDiff[K, S](in multiphase.MultiPhaseStepReconcilerActionWithDiff[K, S], checker *DriftChecker, controllerName string) multiphase.MultiPhaseStepReconcilerAction[K, S]
   ```
   overriding `Diff(ctx, o, read, data, logger)`: run `common.LocalDrift` per expected/current pair; build the create/delete lists locally (create = expected with no current; delete = orphan current); for pairs, skip when `!local && !checker.ShouldDryRun(key)`; for the rest call `multiphase.ClassifyObjects(ctx, client, changedPairsExpected, changedPairsCurrent, common.FieldManager, true)` (exported by the library) to get the authoritative dry-run classification; merge results into a `multiphase.NewMultiPhaseDiff[S]()` via `multiphase.PopulateDiff`. Return the diff.
   Then in each step-reconciler constructor across the repo (files matching `internal/controller/**/​*_reconciler.go` that call `multiphase.NewMultiPhaseStepReconcilerActionWithDiff[...]`), wrap the result: `common.WrapWithLocalFirstDiff(multiphase.NewMultiPhaseStepReconcilerActionWithDiff[...](...), common.SharedDriftChecker(), <controllerName>)`. A shared package-level `var SharedDriftChecker = NewDriftChecker(10)` lives in `drift.go`.
   - Because `Diff` is only on the `WithDiff` variant and the step reconciler type-asserts to `MultiPhaseStepReconcilerActionWithDiff` for `OnDiff` (`multiphasestep_reconciler.go:105-113`), the wrapper must also implement `OnDiff` (delegate to inner if it implements it, else no-op) and the repo's statefulset reconciler keeps its own `Diff` override (it embeds the WithDiff action and overrides `Diff` already — leave its classification logic, just add the local pre-filter per item 1).

**Metrics for this item** (added in `metric.go`): `elasticsearch_operator_ssa_dryrun_total{controller,kind,result}` with result ∈ `changed|unchanged|skipped_local|error`. Alert on `result="error"` and on high `changed` rate (perpetual diff = bug).

**Edge cases:**
- First reconcile after operator upgrade: local map empty → all keys get dry-run via `ShouldDryRun` (count starts at 0 → 0 % period == 0 → true). Good.
- Checker map growth: keys are `ns/name` of child resources; cap with simple eviction when `len(counts) > 10000` (reset map) — document in code.
- Dry-run errors (e.g. API server hiccup): return error → reconcile requeues with backoff (existing behavior); counted as `result="error"`.
- SSA conflicts: unchanged behavior — `client.ForceOwnership` on real apply; dry-run uses ForceOwnership too (library behavior, keep).
- envtest: dry-run PATCH is supported by envtest API server; existing tests already exercise it.

**Validation:** unit-test `LocalDrift` (identical objects → false; changed label → true; creationTimestamp-only diff on pod template → false); unit-test `DriftChecker` periodicity; envtest — reconcile an ES cluster twice with no spec change and assert `ssa_dryrun_total{result="skipped_local"}` increases while `changed` stays 0 (use `testutil.CollectAndCount` / `testutil.ToFloat64`).

---

## 4. Prometheus metrics for hot-loop detection

**File:** extend `internal/controller/common/metric.go` (keep existing three vars; add new ones in the same file and register them all in the existing `init()`).

New metrics:

```go
ReconcileTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "elasticsearch_operator_reconcile_total",
    Help: "Total reconcile loops per controller and resource, labelled by trigger classification",
}, []string{"controller", "namespace", "name", "trigger"}) // trigger: generation | other | requeue | unknown

ReconcileDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
    Name: "elasticsearch_operator_reconcile_duration_seconds",
    Help: "Reconcile loop duration per controller",
    Buckets: prometheus.ExponentialBuckets(0.1, 2, 12), // 0.1s .. ~200s (library sleeps 1s per reconcile)
}, []string{"controller"})

ReconcileRequeues = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "elasticsearch_operator_reconcile_requeues_total",
    Help: "Reconciles that returned Requeue or RequeueAfter (self-perpetuation signal)",
}, []string{"controller", "namespace", "name", "requeue_type"}) // requeue_type: requeue | requeue_after

StatusWrites = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "elasticsearch_operator_status_writes_total",
    Help: "Status subresource writes per resource; written=false means the reconcile was status-clean",
}, []string{"controller", "namespace", "name", "written"})

PredicateFilteredEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "elasticsearch_operator_predicate_filtered_events_total",
    Help: "Watch events dropped by the generation-changed predicate (status-only updates)",
}, []string{"controller", "kind", "event_type"})

SSADryRun = prometheus.NewCounterVec(prometheus.CounterOpts{
    Name: "elasticsearch_operator_ssa_dryrun_total",
    Help: "SSA dry-run classification outcomes per controller and child kind",
}, []string{"controller", "kind", "result"}) // changed | unchanged | skipped_local | error

HotLoopSuspects = prometheus.NewGauge(prometheus.GaugeOpts{
    Name: "elasticsearch_operator_hotloop_suspects",
    Help: "Number of resources currently suspected of a self-triggered reconcile loop",
})
```

**New file:** `internal/controller/common/observer.go` — the hot-loop detector + logging, called by every controller:

```go
package common

// ObserveReconcile wraps a reconcile loop: call at the START of each controller's
// Reconcile via defer so it also runs on panic/error paths.
//
//   func (r *ElasticsearchReconciler) Reconcile(ctx, req) (res, err) {
//       defer common.ObserveReconcile(ctx, r.Client(), name, req, &res, &err, log)()
//       ...
//   }
//
// It: (1) increments ReconcileTotal with a trigger classification
//     (generation bump since last seen = "generation", else "other";
//      if the previous reconcile of this key ended in a requeue, "requeue"),
//     (2) increments ReconcileRequeues when res.Requeue/RequeueAfter is set,
//     (3) fingerprints the CR status before/after (sha256 of JSON) to count real
//     status writes in StatusWrites{written=...} and to detect loops,
//     (4) keeps a bounded in-memory tracker map[reconcile.Request]*keyState and,
//     when a key is reconciled >= hotLoopThreshold (10) times within
//     hotLoopWindow (5m) without a generation change, logs a WARN
//     "suspected self-triggered reconcile loop" with fields
//     {controller,namespace,name,generation,resourceVersion,count,window} and
//     bumps HotLoopSuspects,
//     (5) logs the reconcile at Info with structured fields
//     (controller,namespace,name,generation,resourceVersion,trigger,duration,
//      requeue,requeueAfter) — the "detect self-triggered reconciles in logs" feature.
type keyState struct {
    lastGeneration int64
    lastStatusHash string
    lastRV         string
    windowStart    time.Time
    count          int
    lastWasRequeue bool
    suspect        bool
}

func ObserveReconcile(ctx context.Context, c client.Client, controllerName string, req reconcile.Request, res *reconcile.Result, err *error, log *logrus.Entry) func()
```

- The observer does one **cache** `Get` of the CR (informers are already running; no API-server write, cheap) — but it must tolerate NotFound (deletion) and non-CR keys. To avoid a second Get, controllers may instead pass the already-fetched object; provide both forms: `ObserveReconcile(ctx, c, name, req, &res, &err, log)` (fetches) — simpler, use the fetching form everywhere.
- Bounded memory: tracker map capped at 10000 keys with random/simple eviction; document.
- Trigger classification uses the tracker: if `obj.Generation > state.lastGeneration` → "generation"; else if previous reconcile ended with requeue → "requeue"; else "other" (status/metadata-only watch event that slipped through, e.g. from an unfiltered Owns/Watches — exactly the hot-loop signature). `ReconcileTotal{trigger="other"}` rate is the alertable hot-loop metric.

**Wire into all 22 controllers:** in each `Reconcile` method, add as first line:

```go
func (r *ElasticsearchReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
    var res reconcile.Result
    var err error
    defer common.ObserveReconcile(ctx, r.Client(), name, req, &res, &err, logrus standard entry)()
    ...
    res, err = r.MultiPhaseReconciler.Reconcile(...)
    return res, err
}
```
(Each controller package already has a `name` const and access to a `*logrus.Entry`; where the logger isn't a field, use `logrus.WithFields(...)` standard logger — check the constructor; `NewElasticsearchReconciler` receives `logger *logrus.Entry`, store it or reuse `h.MultiPhaseReconciler.Logger()`.)

Note the library already logs "Starting reconcile loop"/"Finish reconcile loop" at Info with name/namespace — the observer adds generation/RV/trigger/duration, which those lines lack.

**Tests:** `internal/controller/common/observer_test.go` — fake client (`sigs.k8s.io/controller-runtime/pkg/client/fake`) with a CR; simulate 12 reconciles within 5m with same generation → assert WARN logged (capture via logrus test hook `test.NewLocal(logger)`) and `HotLoopSuspects == 1`; generation bump resets suspicion; `testutil.ToFloat64(ReconcileTotal.WithLabelValues(...))` counts; status fingerprint change increments `StatusWrites{written="true"}`. Envtest: covered by the predicate + status-write tests in sections 1-2.

---

## 5. Prometheus alerting rules shipped with the operator

**Decision:** ship a `monitoring.coreos.com/v1` `PrometheusRule` (the project already depends on prometheus-operator: ServiceMonitor in `config/prometheus/monitor.yaml`, PodMonitor CRD vendored, `HasPrometheus` capability flag). Also vendor the `prometheusrules` CRD so the rule installs on clusters without the CRD and so envtest/scorecard don't break.

**New files / edits:**
1. `config/crd/externals/monitoring.coreos.com_prometheusrules.yaml` — NEW: the PrometheusRule CRD (generate with `make manifests` after adding the monitoring v1 types, or copy from `github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1` + controller-gen; the repo already vendors `monitoring.coreos.com_podmonitors.yaml` the same way — mirror that process; add to `config/crd/kustomization.yaml` if it lists externals explicitly — check).
2. `config/prometheus/prometheusrule.yaml` — NEW:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: elasticsearch-operator-alert-rules
  namespace: system
  labels:
    control-plane: elasticsearch-operator
    prometheus: kube-prometheus   # conventional selector label; harmless if unused
spec:
  groups:
  - name: elasticsearch-operator.hotloop
    rules:
    - alert: ElasticsearchOperatorReconcileHotLoop
      expr: |
        sum by (controller, namespace, name) (increase(elasticsearch_operator_reconcile_total[5m])) > 50
      for: 10m
      labels: { severity: warning }
      annotations:
        summary: "Reconcile hot loop on {{ $labels.controller }} {{ $labels.namespace }}/{{ $labels.name }}"
        description: "More than 50 reconciles in 5m for a single resource ({{ $value | humanize }} per 5m). Check for self-triggered SSA/status writes."
    - alert: ElasticsearchOperatorSelfTriggeredReconciles
      expr: |
        sum by (controller, namespace, name) (increase(elasticsearch_operator_reconcile_total{trigger!="generation"}[5m])) > 20
      for: 10m
      labels: { severity: warning }
      annotations:
        summary: "Resource reconciled without spec change (possible self-triggered loop)"
        description: "ReconcileTotal with trigger!=generation — the operator's own writes are re-triggering reconciles. Correlate with elasticsearch_operator_status_writes_total and elasticsearch_operator_predicate_filtered_events_total."
    - alert: ElasticsearchOperatorRequeueStorm
      expr: |
        sum by (controller) (increase(elasticsearch_operator_reconcile_requeues_total[10m]))
          > 0.9 * sum by (controller) (increase(elasticsearch_operator_reconcile_total[10m]))
      for: 15m
      labels: { severity: warning }
    - alert: ElasticsearchOperatorWorkqueueBacklog
      expr: sum by (name) (workqueue_depth) > 100
      for: 15m
      labels: { severity: warning }
      annotations:
        description: "Workqueue depth high — reconciles are backing up (hot loop or slow reconciles; library sleeps 1s per loop)."
    - alert: ElasticsearchOperatorSSADryRunErrors
      expr: increase(elasticsearch_operator_ssa_dryrun_total{result="error"}[5m]) > 0
      for: 5m
      labels: { severity: warning }
    - alert: ElasticsearchOperatorPerpetualSSADiff
      expr: |
        sum by (controller, kind) (increase(elasticsearch_operator_ssa_dryrun_total{result="changed"}[5m])) > 20
      for: 10m
      labels: { severity: warning }
      annotations:
        description: "Dry-run says 'changed' on every reconcile — a field flaps (often pod-template creationTimestamp or a defaulted field). Fix the expected object or extend normalization."
  - name: elasticsearch-operator.health
    rules:
    - alert: ElasticsearchOperatorReconcileErrors
      expr: sum by (controller) (increase(controller_runtime_reconcile_errors_total[5m])) > 5
      for: 5m
      labels: { severity: critical }
    - alert: ElasticsearchOperatorReconcileLatencyHigh
      expr: |
        histogram_quantile(0.99, sum by (le, controller) (rate(controller_runtime_reconcile_time_seconds_bucket[5m]))) > 30
      for: 10m
      labels: { severity: warning }
    - alert: ElasticsearchOperatorNoActiveWorkers
      expr: sum by (controller) (controller_runtime_active_workers) == 0
      for: 10m
      labels: { severity: critical }
```
3. `config/prometheus/kustomization.yaml` — add `- prometheusrule.yaml` to `resources:`.
4. `bundle/manifests/elasticsearch-operator-elasticsearch-operator-alert-rules_monitoring.coreos.com_v1_prometheusrule.yaml` — NEW: the same PrometheusRule with the bundle name prefix, so OLM installs it; add to `bundle/manifests/kustomization.yaml` if present (check `bundle/manifests` listing; the bundle CSV may need `owned CRDs` entry for prometheusrules — add `monitoring.coreos.com/prometheusrules` to CSV `customresourcedefinitions.owned` in `bundle/manifests/*.clusterserviceversion.yaml` if the CSV lists podmonitors there).
5. RBAC: the operator itself does not need RBAC for PrometheusRule (it only ships the manifest; Prometheus needs to read PrometheusRule — that's the cluster's prometheus-operator concern). No change to `config/rbac` needed. If the deployment must *create* the PrometheusRule at runtime instead, that would need `monitoring.coreos.com/prometheusrules` create/update RBAC — NOT recommended; kustomize/bundle shipping is the chosen path.

**Validation:** `kustomize build config/default` (or `make manifests`) must succeed and include the PrometheusRule; `promtool check rules` on the extracted rules if promtool is available in CI (optional; at minimum validate YAML with `yamllint`/`kubectl apply --dry-run=client` against envtest with the vendored CRD — add the CRD path to one suite_test.go `CRDDirectoryPaths` already includes `config/crd/externals`, so envtest will install it).

---

## 6. Rate limiting and MaxConcurrentReconciles tuning

**New file:** `internal/controller/common/options.go`

```go
package common

// ControllerOptions returns the controller-runtime options shared by every
// controller of this operator. Knobs are env-tunable (pattern of
// helper.GetWatchNamespaceFromEnv in cmd/main.go):
//   MAX_CONCURRENT_RECONCILES (default 4; was hard-coded global 1 in cmd/main.go)
//   RATE_LIMITER_BASE_DELAY   (default 1s)   — exponential backoff base
//   RATE_LIMITER_MAX_DELAY    (default 1000s)— exponential backoff cap
//   RATE_LIMITER_QPS           (default 10)   — bucket refill rate
//   RATE_LIMITER_BURST         (default 100)  — bucket burst
func ControllerOptions(controllerName string) k8scontroller.Options {
    return k8scontroller.Options{
        MaxConcurrentReconciles: getEnvInt("MAX_CONCURRENT_RECONCILES", 4),
        RateLimiter: workqueue.NewTypedMaxOfRateLimiter[reconcile.Request](
            workqueue.NewTypedItemExponentialFailureRateLimiter[reconcile.Request](
                getEnvDuration("RATE_LIMITER_BASE_DELAY", time.Second),
                getEnvDuration("RATE_LIMITER_MAX_DELAY", 1000*time.Second)),
            &workqueue.TypedBucketRateLimiter[reconcile.Request]{
                Limiter: rate.NewLimiter(rate.Limit(getEnvInt("RATE_LIMITER_QPS", 10)), getEnvInt("RATE_LIMITER_BURST", 100)),
            },
        ),
    }
}
```
(`getEnvInt`/`getEnvDuration` are small unexported helpers using `os.Getenv`+`strconv` with fallback to the default; the library's `DefaultControllerRateLimiter` defaults are preserved exactly.)

**Why MaxConcurrentReconciles 4 is safe:** controller-runtime workqueues serialize per key, so the same CR is never reconciled concurrently; different CRs are independent (all state is in the CR + `data` map). The rolling-upgrade gating in `statefulset_reconciler.go` is per-CR and uses conditions + RequeueAfter, so cross-CR concurrency does not break it. Keep the global `Controller.MaxConcurrentReconciles` in `cmd/main.go` as a fallback default but set it from the same env var (default 4) so per-controller `WithOptions` and the global stay consistent.

**Edits:**
- All 22 `*_controller.go`: replace
  ```go
  WithOptions(k8scontroller.Options{
      RateLimiter: controller.DefaultControllerRateLimiter[reconcile.Request](),
  })
  ```
  with
  ```go
  WithOptions(common.ControllerOptions(name))
  ```
  (each package already imports `common` and `controller`; drop the now-unused `controller` import only if it becomes unused — check per file; `disaster37/.../controller` is still used for `controller.Controller` interface embedding, so it stays).
- `cmd/main.go`: add flags `--max-concurrent-reconciles` (default from env `MAX_CONCURRENT_RECONCILES` else 4) and wire into `ctrl.Options.Controller.MaxConcurrentReconciles`; document the rate-limiter env vars in the flag help/PrintVersion output.
- `config/manager/manager.yaml`: add env vars with defaults (MAX_CONCURRENT_RECONCILES: "4") so deployments can tune without rebuilding; optional patch in `config/default/`.

**Validation:** unit-test `ControllerOptions` with `t.Setenv` (defaults match the old `DefaultControllerRateLimiter` behavior: base 1s, max 1000s, qps 10, burst 100; per-controller MaxConcurrentReconciles = env value). Envtest suites already start managers — they exercise the default path.

---

## 7. Logging improvements for detecting self-triggered reconciles

Covered by the observer (section 4): every reconcile logs at Info with `controller, namespace, name, generation, resourceVersion, trigger, durationSeconds, requeue, requeueAfter`; the detector logs WARN `suspected self-triggered reconcile loop` (with `count`/`window` fields) and the dry-run classification logs at Debug the diff strings already produced by `ClassifyObjects` (`logger.Debugf("Found diff: %s", diff.Diff())` in the library). Additional explicit logging:
- In `statefulsetDiff` / the wrapped `Diff`: `logger.Debugf("SSA dry-run %s: %s (local drift=%v)", key, result, local)` and at Info when dry-run says `changed` twice in a row for the same key (perpetual diff warning) — implement via the same tracker (`perpetualDiff[key]` counter).
- In the predicate: nothing logged per-event (would spam); the counter metric is the signal, and the observer WARN correlates.
- Keep logrus (the whole library logs via logrus entries); the observer takes `*logrus.Entry`.

**Tests:** logrus `test.NewLocal` hook in `observer_test.go` asserting the WARN line and fields; envtest suite asserts Info lines contain `trigger=` (capture hook around the reconciler's logger in `suite_test.go` if needed).

---

## 8. Rollout / migration notes

- All changes are backward compatible: field manager unchanged (`elasticsearch-operator`), apply semantics unchanged (still `client.Apply` + `ForceOwnership`), status subresource usage unchanged.
- Predicate change means status-only updates of watched CRs no longer enqueue reconciles — intended. Any flow that relied on status-only events re-triggering the primary CR must use explicit `RequeueAfter` (the library already does where needed, e.g. after finalizer writes, and the statefulset upgrade loop uses RequeueAfter polling).
- MaxConcurrentReconciles 1 → 4: safe per section 6; if an incident occurs, set env `MAX_CONCURRENT_RECONCILES=1` to roll back without rebuild.
- Metrics are additive; existing dashboards on `elasticsearch_operator_errors_*` keep working. Per-resource label cardinality (`namespace,name`) follows the existing `ControllerErrors`/`ControllerInstances` pattern — if a cluster has thousands of CRs, that cardinality already exists; do not add new high-cardinality labels beyond `trigger`/`result`/`requeue_type` (bounded enums).
- Bundle/OLM: PrometheusRule only installs where the prometheusrules CRD exists (prometheus-operator); on plain kustomize installs without the CRD, kustomize will fail on unknown kind — mitigate by keeping the rule in `config/prometheus` (which is only included in `config/default`) and vendoring the CRD in `config/crd/externals` so `config/default` always carries it.

## 9. Task checklist (execution order)

1. `internal/controller/common/metric.go` — add the 7 new metric vars + register in `init()`.
2. `internal/controller/common/predicate.go` + `predicate_test.go`.
3. `internal/controller/common/status.go` (+ fingerprint helper).
4. `internal/controller/common/observer.go` + `observer_test.go`.
5. `internal/controller/common/drift.go` + `drift_test.go` (LocalDrift, DriftChecker).
6. `internal/controller/common/options.go` + `options_test.go` (ControllerOptions, env parsing).
7. `internal/controller/common/step_action.go` (+ test) — LocalFirstDiff wrapper around `MultiPhaseStepReconcilerActionWithDiff.Diff`.
8. Wire sections 1, 4, 6 into all 22 `*_controller.go` files (For-predicate, ObserveReconcile defer, `common.ControllerOptions(name)`); update `cmd/main.go` flags + `Controller.MaxConcurrentReconciles`.
9. `elasticsearch_controller.go` Configure status-mutation guards; same pattern in the other controllers' Configure where they set status fields.
10. `statefulset_reconciler.go` — local-first `statefulsetDiff` with `SSADryRun` metrics; wrap remaining `NewMultiPhaseStepReconcilerActionWithDiff` constructors repo-wide with `WrapWithLocalFirstDiff`.
11. `config/crd/externals/monitoring.coreos.com_prometheusrules.yaml`, `config/prometheus/prometheusrule.yaml`, `config/prometheus/kustomization.yaml`, bundle manifests + CSV owned-CRD entry.
12. `config/manager/manager.yaml` env defaults.
13. Tests: unit tests for 2,3,4,5,6,7; envtest additions in `elasticsearch_controller_test.go` (predicate filtering, no self-triggered status write / stable resourceVersion, dry-run skip metrics).
14. Validate: `make build` (generate+fmt+vet+build), `make test` (full envtest suite with `ES_OPERATOR_ENVTEST=true`), `kustomize build config/default | grep -A5 PrometheusRule`, `go vet ./...`, `gofmt -l`.

## 10. Definition of done

- Two consecutive envtest reconciles of an unchanged ES CR produce zero status writes (resourceVersion stable) and `ssa_dryrun_total{result="skipped_local"}` increments while `{result="changed"}` does not.
- A status-only update of the watched CR does not increase `elasticsearch_operator_reconcile_total` (predicate test green in envtest).
- `/metrics` exposes all new `elasticsearch_operator_*` series plus built-in `controller_runtime_*` and `workqueue_*`; ServiceMonitor unchanged and scraping.
- `kustomize build config/default` emits the PrometheusRule; bundle contains it too.
- Hot-loop simulation (observer unit test): 10+ same-generation reconciles in 5m → WARN log + `elasticsearch_operator_hotloop_suspects == 1` + alert expression `ElasticsearchOperatorSelfTriggeredReconciles` would fire on the emitted metrics.
