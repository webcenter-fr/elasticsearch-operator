package common

import (
	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller/multiphase"
)

// DriftCheckInterval is the number of classifications after which the
// SharedDriftChecker forces a real SSA dry-run for an object key. It lets the
// operator catch server-side defaulting / mutating-webhook drift that a local
// comparison cannot see, while skipping the dry-run API call on the 9 other
// classifications.
const DriftCheckInterval uint64 = 10

// SharedDriftChecker forces a real SSA dry-run every DriftCheckInterval-th
// classification per object key, so server-side defaulting drift is still caught
// periodically while steady-state reconciles skip the dry-run API call.
// CountingDriftChecker is mutex-protected, so it is safe for concurrent
// reconciles.
var SharedDriftChecker = multiphase.NewCountingDriftChecker(DriftCheckInterval)

// MetricsAdapter bridges the operator-sdk-extra v3.0.10 callback interfaces
// (controller.PredicateMetrics, multiphase.DiffMetrics and
// controller.StatusUpdateMetrics) to the Prometheus counters declared in
// metric.go. One instance per controller, carrying the controller name used as
// the `controller` label.
type MetricsAdapter struct {
	controllerName string
}

// NewMetricsAdapter returns a MetricsAdapter labeling every metric with the given
// controller name.
func NewMetricsAdapter(controllerName string) *MetricsAdapter {
	return &MetricsAdapter{controllerName: controllerName}
}

var (
	_ controller.PredicateMetrics    = (*MetricsAdapter)(nil)
	_ multiphase.DiffMetrics         = (*MetricsAdapter)(nil)
	_ controller.StatusUpdateMetrics = (*MetricsAdapter)(nil)
)

// EventFiltered implements controller.PredicateMetrics.
func (a *MetricsAdapter) EventFiltered(eventType string) {
	PredicateFilteredEvents.WithLabelValues(a.controllerName, eventType).Inc()
}

// DryRunSkipped implements multiphase.DiffMetrics: the local pre-filter found no
// drift, so the dry-run PATCH was not sent.
func (a *MetricsAdapter) DryRunSkipped(key multiphase.ObjectKey) {
	SSADryRunTotal.WithLabelValues(a.controllerName, key.Namespace, key.Name, "skipped").Inc()
}

// DryRunPerformed implements multiphase.DiffMetrics: a real dry-run PATCH ran.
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
