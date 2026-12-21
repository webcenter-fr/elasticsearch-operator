package common

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	TotalErrors = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "elasticsearch_operator_errors_total",
			Help: "Number of errors from all controllers",
		},
	)
	ControllerErrors = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "elasticsearch_operator_errors_controller",
		Help: "Number of errors per controllers",
	}, []string{"controller", "namespace", "name"})
	ControllerInstances = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "elasticsearch_operator_instances_controller",
		Help: "Number of instance per controllers",
	}, []string{"controller", "namespace", "name"})
	// PredicateFilteredEvents counts the watch events dropped by the
	// generation-changed predicate: status/metadata-only updates of the primary CR,
	// which is the self-triggered reconcile signal.
	PredicateFilteredEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "elasticsearch_operator_predicate_filtered_events_total",
		Help: "Watch events dropped by the generation-changed predicate (status/metadata-only updates of the primary CR - the self-triggered reconcile signal)",
	}, []string{"controller", "event_type"})
	// SSADryRunTotal counts the SSA dry-run classification outcomes per child
	// object: result=skipped (local pre-filter avoided the dry-run PATCH) or
	// performed (real dry-run PATCH ran).
	SSADryRunTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "elasticsearch_operator_ssa_dryrun_total",
		Help: "SSA dry-run classification outcomes per child object: result=skipped (local pre-filter avoided the dry-run PATCH) or performed (real dry-run PATCH ran)",
	}, []string{"controller", "namespace", "name", "result"})
	// StatusUpdatesTotal counts deferred status subresource writes per controller:
	// result=skipped (status unchanged, no API write) or performed (status written).
	StatusUpdatesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "elasticsearch_operator_status_updates_total",
		Help: "Deferred status subresource writes per controller: result=skipped (status unchanged, no API write) or performed (status written)",
	}, []string{"controller", "result"})
)

func init() {
	// Register custom metrics with the global prometheus registry
	metrics.Registry.MustRegister(
		TotalErrors,
		ControllerErrors,
		ControllerInstances,
		PredicateFilteredEvents,
		SSADryRunTotal,
		StatusUpdatesTotal,
	)
}
