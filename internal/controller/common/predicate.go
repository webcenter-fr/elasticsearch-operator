package common

import (
	"reflect"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

// NewPrimaryObjectPredicate returns the watch predicate shared by every controller
// for its primary custom resource. It drops the self-triggered reconcile signal (the
// status-only updates the operator itself writes, which never bump
// metadata.generation) while keeping every event that must reach the reconciler:
//
//   - create, delete and generic events always pass. A delete always passes so the
//     finalizer flow keeps working (the apiserver also bumps metadata.generation when
//     a deletion timestamp is set on an object with pending finalizers).
//   - an update passes when metadata.generation changed (spec change).
//   - an update passes when the annotations changed. Annotation-only updates do not
//     bump metadata.generation, but they drive documented features (force-renew TLS,
//     ignore-reconcile, rollout markers) that would otherwise never be reconciled
//     again once a cluster is healthy and no other event fires.
//
// Every dropped update is reported to the metrics adapter, so
// elasticsearch_operator_predicate_filtered_events_total measures exactly the events
// this predicate filters out.
func NewPrimaryObjectPredicate(controllerName string) predicate.Predicate {
	return &primaryObjectPredicate{
		generation: controller.NewGenerationChangedPredicate(),
		metrics:    NewMetricsAdapter(controllerName),
	}
}

// primaryObjectPredicate composes the library generation-changed predicate with an
// annotation-changed check, and reports the remaining filtered updates.
type primaryObjectPredicate struct {
	generation predicate.Predicate
	metrics    controller.PredicateMetrics
}

var _ predicate.Predicate = &primaryObjectPredicate{}

// Create implements predicate.Predicate and always lets the event through.
func (p *primaryObjectPredicate) Create(event.CreateEvent) bool {
	return true
}

// Delete implements predicate.Predicate and always lets the event through, so the
// finalizer flow is never blocked.
func (p *primaryObjectPredicate) Delete(event.DeleteEvent) bool {
	return true
}

// Generic implements predicate.Predicate and always lets the event through.
func (p *primaryObjectPredicate) Generic(event.GenericEvent) bool {
	return true
}

// Update implements predicate.Predicate: it passes when metadata.generation changed
// or when the annotations changed, and reports the filtered event otherwise.
func (p *primaryObjectPredicate) Update(e event.UpdateEvent) bool {
	if e.ObjectOld == nil || e.ObjectNew == nil {
		return false
	}

	if p.generation.Update(e) {
		return true
	}

	if !reflect.DeepEqual(e.ObjectOld.GetAnnotations(), e.ObjectNew.GetAnnotations()) {
		return true
	}

	if p.metrics != nil {
		p.metrics.EventFiltered(controller.PredicateEventUpdate)
	}

	return false
}
