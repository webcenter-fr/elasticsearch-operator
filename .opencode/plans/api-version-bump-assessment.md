# CRD / API Version Bump Assessment & Verification Plan

- **Title:** CRD / API Version Bump Assessment Since Release `1.0.3`
- **Date:** 2026-11-05
- **Task Type:** `INVESTIGATION-NO-OP`
- **Repository:** `github.com/webcenter-fr/elasticsearch-operator` (`/projects/elasticsearch-operator`)
- **Branch Context:** `main` at `HEAD` (`0130dd45b7eb8c3c1b8e676076274eaea81a9da0`), compared against latest release tag `1.0.3` (`deb4a0a1e044951dd5767b46005ffeed7cc1c612`)

---

## 1. Executive Decision

**Decision: `NO BUMP REQUIRED`**

### Short Rationale
1. **Single-version `v1` architecture by design:** All 23 CustomResourceDefinitions across all 8 API groups in `PROJECT` and `api/*/v1` are served and stored exclusively at `v1` (`served: true`, `storage: true`, `//+kubebuilder:storageversion`). No conversion webhooks (`conversion.Hub` / `conversion.Convertible`) exist anywhere in the codebase.
2. **Additive / backward-compatible evolution across 7 of 8 API groups:** Changes to `elasticsearch`, `kibana`, `logstash`, `beat` (`Filebeat`, `Metricbeat`), `elasticsearchapi` (10 kinds), `kibanaapi` (3 kinds), and the newly introduced `discover` group (`Kafka`, `Logstash`, `Elasticsearch` at `v1`) are additive optional spec/status fields, required-to-optional relaxations (`MetricbeatSpec.ElasticsearchRef`), or Go pointer-type fixes (`UserSpec.Enabled` `bool` -> `*bool`) with zero wire/OpenAPI schema breakage.
3. **Explicit project policy on `Cerebro` (`cerebro.k8s.webcenter.fr/v1`) and validation hardening:** Although commit `bf4f5a0` (`Migrate to operator-sdk-extra v3 (#210)`) removed the obsolete `CerebroDeploymentSpec.Node` field (`.spec.deployment.node`), changed `CerebroSpec.Version` default from `latest` to `v0.1.0`, changed `CerebroSpec.Config` semantics from HOCON to YAML, and tightened `shared.TlsSelfSignedCertificateSpec` / `shared.ElasticsearchRef` validation, the project's authoritative design plan (`.opencode/plans/cerebro-migration.md` §1, lines 66–69) explicitly decided: **"No new CRD API version and no conversion webhook. Group/kind/version (`cerebro.k8s.webcenter.fr/v1`, kinds `Cerebro`, `Host`) are unchanged, therefore the `PROJECT` file is not modified."** Instead, breaking operator-level changes are communicated via the next operator SemVer release (`VERSION` / OLM bundle) rather than a CRD API version bump.

---

## 2. Evidence

### 2.1 Release Baseline & Commit Range
- **Remote repository:** `https://github.com/webcenter-fr/elasticsearch-operator.git` (`origin`)
- **Latest GitHub release & git tag:** `1.0.3`
  - **GitHub Release Title:** `Fix ci` (`Latest`)
  - **GitHub Release Published Date:** `2025-08-05T14:49:19Z` (verified via `gh release list`)
  - **Tagged Commit SHA:** `deb4a0a1e044951dd5767b46005ffeed7cc1c612` (`2025-08-05 14:48:25 +0000`, `fix: fix ci`)
- **Current `HEAD` on `main`:** `0130dd45b7eb8c3c1b8e676076274eaea81a9da0` (`2026-11-04 14:11:47 +0000`, `Commit from CI [skip ci]`)
- **Commit range evaluated:** `1.0.3..HEAD` (`deb4a0a1e044951dd5767b46005ffeed7cc1c612..0130dd45b7eb8c3c1b8e676076274eaea81a9da0`, 16 commits):
  - `0130dd4` `Commit from CI [skip ci]`
  - `a17970f` `feat(discover): implement discover concept for kafka, logstash and elasticsearch (#215)`
  - `598aa1a` `feat: ECK-inspired rolling restart lifecycle management (#214)`
  - `9488d66` `Commit from CI [skip ci]`
  - `e525471` `refactor: replace local rate limiter with operator-sdk-extra DefaultControllerRateLimiter (#213)`
  - `8627a93` `Commit from CI [skip ci]`
  - `b08de73` `feat: add some plans`
  - `adc01b0` `feat: base ingress/route status URL scheme on tlsEnabled helpers (#212)`
  - `61f7402` `Commit from CI [skip ci]`
  - `ab2825c` `feat(openshift): add webhook NetworkPolicy bootstrap and POD_NAMESPACE helper (#211)`
  - `4e70fc4` `Commit from CI [skip ci]`
  - `bf4f5a0` `Migrate to operator-sdk-extra v3 (#210)`
  - `14da6c7` `Commit from CI [skip ci]`
  - `b48ee4f` `fix: Add docs`
  - `0fd67cf` `Commit from CI [skip ci]`
  - `42fa288` `fix: on User ressource, enabled field must be a pointer to handle default value on right way.`

### 2.2 Current API Groups, Versions, and Exact Paths
All API groups use domain `k8s.webcenter.fr` and version `v1` (`crdVersion: v1`, `served: true`, `storage: true`):

| API Group (`<group>.k8s.webcenter.fr`) | Version | Kinds | Go Package Path | CRD Manifest Paths (`config/crd/bases/`) |
|---|---|---|---|---|
| `elasticsearch.k8s.webcenter.fr` | `v1` | `Elasticsearch` | `api/elasticsearch/v1` | `config/crd/bases/elasticsearch.k8s.webcenter.fr_elasticsearches.yaml` |
| `kibana.k8s.webcenter.fr` | `v1` | `Kibana` | `api/kibana/v1` | `config/crd/bases/kibana.k8s.webcenter.fr_kibanas.yaml` |
| `logstash.k8s.webcenter.fr` | `v1` | `Logstash` | `api/logstash/v1` | `config/crd/bases/logstash.k8s.webcenter.fr_logstashes.yaml` |
| `beat.k8s.webcenter.fr` | `v1` | `Filebeat`, `Metricbeat` | `api/beat/v1` | `config/crd/bases/beat.k8s.webcenter.fr_filebeats.yaml`, `config/crd/bases/beat.k8s.webcenter.fr_metricbeats.yaml` |
| `cerebro.k8s.webcenter.fr` | `v1` | `Cerebro`, `Host` | `api/cerebro/v1` | `config/crd/bases/cerebro.k8s.webcenter.fr_cerebroes.yaml`, `config/crd/bases/cerebro.k8s.webcenter.fr_hosts.yaml` |
| `elasticsearchapi.k8s.webcenter.fr` | `v1` | `ComponentTemplate`, `IndexLifecyclePolicy`, `IndexTemplate`, `License`, `Role`, `RoleMapping`, `SnapshotLifecyclePolicy`, `SnapshotRepository`, `User`, `Watch` | `api/elasticsearchapi/v1` | `config/crd/bases/elasticsearchapi.k8s.webcenter.fr_{componenttemplates,indexlifecyclepolicies,indextemplates,licenses,roles,rolemappings,snapshotlifecyclepolicies,snapshotrepositories,users,watches}.yaml` |
| `kibanaapi.k8s.webcenter.fr` | `v1` | `LogstashPipeline`, `Role`, `UserSpace` | `api/kibanaapi/v1` | `config/crd/bases/kibanaapi.k8s.webcenter.fr_{logstashpipelines,roles,userspaces}.yaml` |
| `discover.k8s.webcenter.fr` *(new)* | `v1` | `Elasticsearch`, `Kafka`, `Logstash` | `api/discover/v1` | `config/crd/bases/discover.k8s.webcenter.fr_{elasticsearches,kafkas,logstashes}.yaml` |
| *(shared embedded structs)* | n/a | `Deployment`, `ElasticsearchRef`, `EndpointSpec`, `ImageSpec`, `KibanaRef`, `MonitoringSpec`, `TlsSpec`, etc. | `api/shared` | *(embedded into the CRDs above)* |

### 2.3 Conversion & Webhook Infrastructure Inspection
- **Storage & served versions:** Every root type carries `//+kubebuilder:storageversion`. Every CRD under `config/crd/bases/*.yaml` defines a single entry in `spec.versions` (`name: v1`, `served: true`, `storage: true`).
- **Conversion webhooks:** None exist. A repository-wide search for `Hub()`, `ConvertTo`, `ConvertFrom`, `conversion.Hub`, and `conversion.Convertible` returns zero matches. In `config/crd/kustomization.yaml` (lines 30–110), all `patches/webhook_in_*.yaml` and `patches/cainjection_in_*.yaml` entries are commented out.
- **Admission webhooks:** 21 validating webhooks (`admission.Validator[*T]`) are registered in `cmd/main.go` (lines 266–290) and generated into `config/webhook/manifests.yaml` (`ValidatingWebhookConfiguration`). No mutating or conversion webhooks are registered.

### 2.4 Complete API Surface Diff Classification (`1.0.3..HEAD`)

#### A. Backward-Compatible Additive Changes
1. **New `discover.k8s.webcenter.fr/v1` API group and 3 new CRDs (`a17970f`):**
   - Files added: `api/discover/v1/{discover_type,discover_func,elasticsearch_types,elasticsearch_func,elasticsearch_indexer,elasticsearch_webhook,kafka_types,kafka_func,kafka_indexer,kafka_webhook,logstash_types,logstash_func,logstash_indexer,logstash_webhook,groupversion_info,zz_generated.deepcopy}.go`, `pkg/object/discover.go`, and `config/crd/bases/discover.k8s.webcenter.fr_{elasticsearches,kafkas,logstashes}.yaml`.
   - Classification: **Additive (new API group/kinds at `v1`)**.
2. **Workload `DiscoverRef` & `DiscoverOutputName` fields (`a17970f`):**
   - `api/beat/v1/filebeat_types.go` (`FilebeatSpec`): added optional `DiscoverRef []*discovercrd.DiscoverRef` (`json:"discoverRef,omitempty"`) and `DiscoverOutputName *string` (`json:"discoverOutputName,omitempty"`). Marked `ElasticsearchRef` and `LogstashRef` as `// Deprecated: use DiscoverRef and DiscoverOutputName instead` while keeping them supported.
   - `api/beat/v1/metricbeat_types.go` (`MetricbeatSpec`): added optional `DiscoverRef []*discovercrd.DiscoverRef` (`json:"discoverRef,omitempty"`), `DiscoverOutputName *string` (`json:"discoverOutputName,omitempty"`), and marked `ElasticsearchRef` `// +optional` (removing `elasticsearchRef` from `required` in `config/crd/bases/beat.k8s.webcenter.fr_metricbeats.yaml`; webhook enforces that either `elasticsearchRef` or `discoverRef` is set).
   - `api/logstash/v1/logstash_types.go` (`LogstashSpec`): added optional `DiscoverRef []*discovercrd.DiscoverRef` (`json:"discoverRef,omitempty"`). Marked `ElasticsearchRef` as `// Deprecated: use DiscoverRef instead`.
   - Classification: **Additive & constraint-relaxing (backward-compatible)**. Existing CRs using `elasticsearchRef` or `logstashRef` continue to validate and reconcile identically.
3. **Rolling restart policy on `Elasticsearch` (`598aa1a`):**
   - `api/elasticsearch/v1/elasticsearch_types.go`: added `RollingRestartPolicy` enum (`graceful`, `fast`), `ElasticsearchUpdateStrategySpec` struct, and optional `UpdateStrategy ElasticsearchUpdateStrategySpec` (`json:"updateStrategy,omitempty"`, default `rollingRestartPolicy: graceful`) on `ElasticsearchSpec`. Added annotation constants `ElasticsearchSuspendAnnotation` (`elasticsearch.k8s.webcenter.fr/suspend`) and `ElasticsearchDisableUpgradePredicatesAnnotation` (`elasticsearch.k8s.webcenter.fr/disable-upgrade-predicates`).
   - Classification: **Additive optional field with behavior-preserving default (`graceful`)**.
4. **TLS rotation saga spec & status additions (`bf4f5a0`, `adc01b0`):**
   - `api/shared/tls.go` (`TlsSpec`): added optional `CaRenewalDays *int` (`json:"caRenewalDays,omitempty"`, `+kubebuilder:default=30`) and optional `KeyComplexity string` (`json:"keyComplexity,omitempty"`, `+kubebuilder:validation:Enum=rsa-2048;rsa-4096;ecdsa-p256;ecdsa-p384;ecdsa-p521`). Updated doc comment on `TlsSpec.Enabled` from `Default to false` to `Default to true` to match the existing `+kubebuilder:default=true` marker and `IsTlsEnabled()` helper.
   - `api/shared/endpoint.go` (`EndpointRouteSpec`): added `+kubebuilder:default=true` on `TlsEnabled *bool` to match the existing runtime `IsTlsEnabled()` default (`true`).
   - `api/elasticsearch/v1/elasticsearch_types.go`, `api/kibana/v1/kibana_types.go`, `api/logstash/v1/logstash_types.go`, `api/beat/v1/filebeat_types.go`: added optional `TlsWorkflowStatus workflow.WorkflowStatus` (`json:"tlsWorkflowStatus,omitempty"`) to each `Status` struct.
   - Classification: **Additive optional spec/status fields and schema-marker alignment with existing runtime defaults**.
5. **`UserSpec.Enabled` pointer fix (`42fa288`):**
   - `api/elasticsearchapi/v1/user_types.go`: changed `Enabled bool` to `Enabled *bool` (`json:"enabled,omitempty"`).
   - Classification: **Backward-compatible bug fix**. The OpenAPI schema in `config/crd/bases/elasticsearchapi.k8s.webcenter.fr_users.yaml` (`enabled: type: boolean`) is completely unchanged, and omitted `spec.enabled` now properly defaults to `true` as documented instead of Go's zero value `false`.
6. **Controller-runtime / `operator-sdk-extra/v3` scheme & webhook refactoring (`bf4f5a0`):**
   - Replaced deprecated `sigs.k8s.io/controller-runtime/pkg/scheme.Builder` with `runtime.NewSchemeBuilder(addKnownTypes)` across all `api/*/v1/groupversion_info.go` files and migrated validators from `webhook.CustomValidator` (`runtime.Object`) to typed `admission.Validator[*T]`.
   - Upgraded `k8s.io/api` to `v0.36.4`, adding upstream Kubernetes fields (`podCertificate` projected volume, `fileKeyRef` env var source) to embedded `PodTemplateSpec` schemas.
   - Classification: **Internal Go API refactoring & upstream K8s additive schema expansion**.

#### B. Breaking / Restrictive Changes in `1.0.3..HEAD` (Intentionally Kept in `v1` per Project Policy)
1. **`Cerebro` CRD (`api/cerebro/v1/cerebro_types.go`, commit `bf4f5a0`):**
   ```diff
    type CerebroSpec struct {
   -	// Default is use the latest
   +	// It correspond to the image tag of ghcr.io/disaster37/cerebro
    	// +operator-sdk:csv:customresourcedefinitions:type=spec
    	// +optional
   -	// +kubebuilder:default=latest
   +	// +kubebuilder:default=v0.1.0
    	Version string `json:"version,omitempty"`
   ...
    type CerebroDeploymentSpec struct {
    	shared.Deployment `json:",inline"`
   -
   -	// Node permit to set extra option on Node process
   -	// +operator-sdk:csv:customresourcedefinitions:type=spec
   -	// +optional
   -	// +kubebuilder:default=latest
   -	Node string `json:"node,omitempty"`
    }
   ```
   - **What changed:** Removed `.spec.deployment.node`, changed `.spec.version` default from `latest` to `v0.1.0`, and changed `.spec.config` / `.spec.extraConfigs` semantics from HOCON (`application.conf` for Scala/Play `lmenezes/cerebro`) to YAML (`application.yaml` for Go/Hertz `ghcr.io/disaster37/cerebro`).
   - **Why no API version bump is performed:** Per `.opencode/plans/cerebro-migration.md` (§1, lines 66–69), the project explicitly scoped this migration as an in-place `v1` update without a new CRD version or conversion webhook because the underlying `lmenezes/cerebro` application was replaced wholesale by `ghcr.io/disaster37/cerebro` (where `.spec.deployment.node` has no meaning and cannot be converted).
2. **Validation Hardening on `shared.TlsSelfSignedCertificateSpec` & `shared.ElasticsearchRef` (`bf4f5a0`):**
   - `api/shared/tls.go`: added `+kubebuilder:validation:MaxItems=32` on `AltIps` and `AltNames`, and DNS regex `+kubebuilder:validation:items:Pattern=^(\*\.)?([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])(\.([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9]))*$` on `AltNames`.
   - `api/shared/elasticsearch_ref.go`: `ValidateField()` now validates `spec.elasticsearchRef.external.addresses[*]` via `validateExternalElasticsearchAddress()` (must be `http://` or `https://` URL with non-empty host and must not target cloud metadata IP `169.254.169.254`).
   - **Why no API version bump is performed:** Security/SSRF hardening intentionally rejects malformed or dangerous inputs on existing `v1` resources.

### 2.5 Project Versioning Policy Citations
- **`.opencode/plans/cerebro-migration.md` (§1, lines 66–69):**
  > "- **No new CRD API version** and **no conversion webhook**. Group/kind/version (`cerebro.k8s.webcenter.fr/v1`, kinds `Cerebro`, `Host`) are unchanged, therefore the `PROJECT` file is **not** modified."
- **`.opencode/plans/operator-sdk-extra-v3-migration.md` (§0, line 10):**
  > "The CRD **spec API stays unchanged** except for two additive optional fields `caRenewalDays` and `KeyComplexity` (RSA→ECDSA opt-in)..."
- **`.opencode/plans/implement-discover-concept.md` (§Key Design Decisions, lines 22, 89–92):**
  > "- **Backward compatible**: Existing `elasticsearchRef`/`logstashRef` continue to work (deprecated)"
  > "- **Group**: `discover.k8s.webcenter.fr` (following elasticsearch-operator naming convention)"
  > "- **Version**: `v1` (first version for elasticsearch-operator)"
- **Historical Repository Policy (`a4b426c`, `db2cd6c`, `scripts/clean-crd.go`):**
  - The repository retired `v1alpha1` in commit `a4b426c` (`2023-11-07`) and standardized all CRDs on `v1` without conversion webhooks. Even when introducing major CRD schema changes prior to `1.0.0` (e.g., `db2cd6c` changing config fields from YAML string to `map[string]any`), the project kept `v1` and bumped the operator release version (`VERSION` file / GitHub release tag).

---

## 3. Explicit No-Op Implementation Plan

### 3.1 What Must NOT Change
1. **Do NOT create any `v1beta1`, `v1alpha2`, or `v2` packages** under `api/{beat,cerebro,discover,elasticsearch,elasticsearchapi,kibana,kibanaapi,logstash}/`.
2. **Do NOT modify `GroupVersion`** in any `api/*/v1/groupversion_info.go` file (all 8 groups must remain `Version: "v1"`).
3. **Do NOT add `conversion.Hub` or `conversion.Convertible` methods** (`Hub()`, `ConvertTo()`, `ConvertFrom()`) or uncomment the conversion webhook patches in `config/crd/kustomization.yaml`.
4. **Do NOT change resource `version: v1` entries in `PROJECT`**.
5. **Do NOT change `served: true` / `storage: true` on `v1`** in `config/crd/bases/*.yaml`.

### 3.2 Verification Checklist Proving No API Version Bump Is Needed
- [ ] Confirm all 23 resources in `PROJECT` declare `version: v1` and `crdVersion: v1`.
- [ ] Confirm all 8 `api/*/v1/groupversion_info.go` files register `Version: "v1"`.
- [ ] Confirm all 23 CRD files under `config/crd/bases/*.yaml` contain a single version `name: v1` with `served: true` and `storage: true`.
- [ ] Confirm `make generate` produces zero diff on `api/**/zz_generated.deepcopy.go`.
- [ ] Confirm `make manifests` (which runs `controller-gen` + `go run ./hack/strip-crd-cel-validations`) succeeds and strips any OpenShift `Route` CEL validations that would otherwise exceed the Kubernetes CEL cost budget in `envtest`.
- [ ] Confirm all unit, webhook, indexer, and controller tests pass (`go test ./api/... ./pkg/... ./internal/controller/...`).

### 3.3 Exact Commands to Re-Verify Locally

```bash
# 1. Verify baseline release tag and commit range
git show -s --format="%H %ci %s" 1.0.3
git log --oneline 1.0.3..HEAD

# 2. Inspect API and CRD diff since release 1.0.3
git diff 1.0.3..HEAD -- api/ PROJECT config/crd/bases/ config/webhook/manifests.yaml

# 3. Verify DeepCopy code generation is up-to-date
make generate
git diff --exit-code -- api/

# 4. Verify CRD and webhook manifest generation + Route CEL stripping
make manifests
go run ./hack/strip-crd-cel-validations

# 5. Run go vet and unit tests (fast verification without envtest)
go vet ./...
go test ./api/shared/... ./api/discover/... ./pkg/...

# 6. Run full test suite including envtest (API webhooks/indexers + controllers)
make test
```

---

## 4. Follow-Up Recommendations (Non-API-Version Hygiene)

While **no CRD API version bump** is required, repository inspection revealed three concrete hygiene items on `main` (`0130dd4`) that should be addressed before cutting the next GitHub release:

1. **Fix CI vs. `Makefile` CRD generation drift (`hack/strip-crd-cel-validations` & `controller-gen` version):**
   - **Finding:** `Makefile` uses `CONTROLLER_TOOLS_VERSION ?= v0.21.0` and runs `@go run ./hack/strip-crd-cel-validations` in `make manifests` (lines 100–101) to strip OpenShift `Route` `x-kubernetes-validations` CEL rules from `config/crd/bases/*.yaml`. However, `ci/dagger/main.go` (line 31) uses `controllerGenVersion = "v0.18.0"` inside the Dagger `OperatorSDK` module without running `./hack/strip-crd-cel-validations`. As a result, `0130dd4` (`Commit from CI [skip ci]`) re-injected `x-kubernetes-validations` into `config/crd/bases/{cerebro.k8s.webcenter.fr_cerebroes,elasticsearch.k8s.webcenter.fr_elasticsearches,kibana.k8s.webcenter.fr_kibanas}.yaml`.
   - **Recommendation:** Align `controllerGenVersion` in `ci/dagger/main.go` with `Makefile` (`v0.21.0`) and ensure `./hack/strip-crd-cel-validations` runs during CI manifest generation so `Commit from CI` does not re-introduce OpenShift Route CEL blocks that break vanilla Kubernetes / `envtest` CRD installation.
2. **Update stale Cerebro documentation for the `bf4f5a0` migration:**
   - **Finding:** `documentations/cerebro/deployment-settings.md` (lines 14, 39) still documents the removed `node` field (`node: '--max-old-space-size=2048'`), and `documentations/cerebro/main-settings.md` (lines 4, 7, 19–25) still references `lmenezes/cerebro`, default `latest`, and HOCON `rest.history.size = 100`.
   - **Recommendation:** Update both documentation files to reflect `ghcr.io/disaster37/cerebro`, default version `v0.1.0`, YAML `config`, and the removal of `spec.deployment.node`.
3. **Release Versioning & Release Notes (`VERSION` Bump):**
   - **Finding:** `VERSION` currently contains `1.0.3` (matching the last release tag). Because `1.0.3..HEAD` introduces new features (`discover.k8s.webcenter.fr/v1` CRDs, ECK-inspired rolling restart lifecycle & `spec.updateStrategy.rollingRestartPolicy`, `operator-sdk-extra/v3` SSA + TLS rotation saga with `caRenewalDays` and `keyComplexity`) as well as the intentional in-place `Cerebro` workload migration (`ghcr.io/disaster37/cerebro:v0.1.0`), the next release should be tagged at least as a minor (or major) operator SemVer bump (e.g., `1.1.0` or `2.0.0`) with explicit release notes calling out:
     - Migration of `Cerebro` from `lmenezes/cerebro` (HOCON) to `ghcr.io/disaster37/cerebro` (YAML) and removal of `.spec.deployment.node`.
     - SSRF validation on `.spec.elasticsearchRef.external.addresses[*]` (must be `http(s)://` URLs) and SAN item/pattern limits on `.spec.tls.selfSignedCertificate.{altIPs,altNames}`.
     - Deprecation (still supported) of workload `elasticsearchRef`/`logstashRef` on `Filebeat`, `Metricbeat`, and `Logstash` in favor of `discoverRef`.

---

## 5. Risks, Open Questions, and Assumptions

- **Risk — Existing `Cerebro` CRs on cluster upgrade:** Users upgrading from `1.0.3` who have `Cerebro` CRs specifying `spec.deployment.node` or HOCON in `spec.config` will have `spec.deployment.node` pruned by Kubernetes structural schema unknown-field pruning and must convert `spec.config` to YAML for `ghcr.io/disaster37/cerebro`. This was an accepted trade-off in `.opencode/plans/cerebro-migration.md`.
- **Risk — Existing CRs with scheme-less external Elasticsearch addresses:** Users with `spec.elasticsearchRef.external.addresses` lacking an `http://` or `https://` scheme will fail admission webhook validation on `UPDATE` until the scheme is added. Note that `documentations/elasticsearchapi/user.md` and samples already use `https://...`.
- **Risk — Unstripped Route CEL validations in `0130dd4`:** Until `make manifests` (or `go run ./hack/strip-crd-cel-validations`) is re-run, installing `config/crd/bases/{cerebro,elasticsearch,kibana}*.yaml` on vanilla Kubernetes / `envtest` without OpenShift's custom CEL budget may fail CRD validation on `RouteSpec` CEL rules.
- **Assumptions:** None. Both local git metadata and GitHub release metadata (`gh release list`) were directly accessible and verified in this workspace.

---

## 6. Definition of Done Checklist

- [x] Repository remote (`https://github.com/webcenter-fr/elasticsearch-operator.git`) and latest GitHub release (`1.0.3`, `2025-08-05T14:49:19Z`, commit `deb4a0a1e044951dd5767b46005ffeed7cc1c612`) identified and recorded.
- [x] Full commit range `1.0.3..HEAD` (`deb4a0a..0130dd4`, 16 commits) inspected.
- [x] All 8 API groups and 23 CRDs under `api/` and `config/crd/bases/` inventoried with exact paths and versions (`v1`).
- [x] All API/CRD/webhook changes in `1.0.3..HEAD` diffed and classified (additive vs. breaking/restrictive).
- [x] Conversion webhook and storage version architecture verified (single `v1` storage version, no conversion webhooks).
- [x] Project versioning policy and architectural decisions verified against `.opencode/plans/cerebro-migration.md`, `.opencode/plans/operator-sdk-extra-v3-migration.md`, `.opencode/plans/implement-discover-concept.md`, and git history.
- [x] Clear executive decision (`NO BUMP REQUIRED`) documented with exact verification commands and follow-up hygiene recommendations in `.opencode/plans/api-version-bump-assessment.md`.
- [x] Zero source code or repository files modified outside `.opencode/plans/api-version-bump-assessment.md`.
