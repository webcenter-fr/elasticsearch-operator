package common

import (
	"testing"

	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller"
	"github.com/disaster37/operator-sdk-extra/v3/pkg/controller/multiphase"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

func TestMetricsAdapterEventFiltered(t *testing.T) {
	adapter := NewMetricsAdapter("test-event-filtered")

	adapter.EventFiltered(controller.PredicateEventUpdate)

	assert.Equal(t, float64(1), testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test-event-filtered", controller.PredicateEventUpdate)))
}

func TestMetricsAdapterDryRun(t *testing.T) {
	adapter := NewMetricsAdapter("test-dryrun")
	key := multiphase.ObjectKey{Namespace: "default", Name: "my-statefulset"}

	adapter.DryRunSkipped(key)
	adapter.DryRunSkipped(key)
	adapter.DryRunPerformed(key)

	assert.Equal(t, float64(2), testutil.ToFloat64(SSADryRunTotal.WithLabelValues("test-dryrun", "default", "my-statefulset", "skipped")))
	assert.Equal(t, float64(1), testutil.ToFloat64(SSADryRunTotal.WithLabelValues("test-dryrun", "default", "my-statefulset", "performed")))
}

func TestMetricsAdapterStatusUpdate(t *testing.T) {
	adapter := NewMetricsAdapter("test-status-update")

	adapter.StatusUpdateSkipped()
	adapter.StatusUpdatePerformed()
	adapter.StatusUpdatePerformed()

	assert.Equal(t, float64(1), testutil.ToFloat64(StatusUpdatesTotal.WithLabelValues("test-status-update", "skipped")))
	assert.Equal(t, float64(2), testutil.ToFloat64(StatusUpdatesTotal.WithLabelValues("test-status-update", "performed")))
}

func TestSharedDriftChecker(t *testing.T) {
	assert.NotNil(t, SharedDriftChecker)
	assert.Equal(t, uint64(10), DriftCheckInterval)

	// ForceDryRun increments before comparing, so the first call per key does not
	// force a dry-run and the 10th does.
	key := multiphase.ObjectKey{Namespace: "default", Name: "drift-checker-es"}
	for i := 0; i < int(DriftCheckInterval)-1; i++ {
		assert.False(t, SharedDriftChecker.ForceDryRun(key), "call %d must not force a dry-run", i+1)
	}
	assert.True(t, SharedDriftChecker.ForceDryRun(key), "the 10th call must force a dry-run")

	// Counters are per key: another key starts from scratch.
	otherKey := multiphase.ObjectKey{Namespace: "default", Name: "drift-checker-other"}
	assert.False(t, SharedDriftChecker.ForceDryRun(otherKey))
}

func TestGenerationChangedPredicate(t *testing.T) {
	adapter := NewMetricsAdapter("test-predicate")
	p := controller.NewGenerationChangedPredicate(controller.WithPredicateMetrics(adapter))

	oldObj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", Generation: 1},
	}
	sameGeneration := oldObj.DeepCopy()
	statusOnlyUpdate := oldObj.DeepCopy()
	statusOnlyUpdate.Data = map[string]string{"foo": "bar"}
	newGeneration := oldObj.DeepCopy()
	newGeneration.Generation = 2

	t.Run("update without generation change is filtered and counted", func(t *testing.T) {
		before := testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test-predicate", controller.PredicateEventUpdate))

		assert.False(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: sameGeneration}))
		assert.False(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: statusOnlyUpdate}))

		assert.Equal(t, before+2, testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test-predicate", controller.PredicateEventUpdate)))
	})

	t.Run("update with generation change passes", func(t *testing.T) {
		before := testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test-predicate", controller.PredicateEventUpdate))

		assert.True(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: newGeneration}))

		assert.Equal(t, before, testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues("test-predicate", controller.PredicateEventUpdate)))
	})

	t.Run("create, delete and generic events always pass", func(t *testing.T) {
		assert.True(t, p.Create(event.CreateEvent{Object: oldObj}))
		assert.True(t, p.Delete(event.DeleteEvent{Object: oldObj}))
		assert.True(t, p.Generic(event.GenericEvent{Object: oldObj}))
	})
}

func TestPrimaryObjectPredicate(t *testing.T) {
	adapterLabels := []string{"test-primary-predicate", controller.PredicateEventUpdate}
	p := NewPrimaryObjectPredicate("test-primary-predicate")

	oldObj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", Generation: 1},
	}

	t.Run("generation change passes without counting a filtered event", func(t *testing.T) {
		before := testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...))

		newGeneration := oldObj.DeepCopy()
		newGeneration.Generation = 2

		assert.True(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: newGeneration}))
		assert.Equal(t, before, testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...)))
	})

	t.Run("annotation-only change passes without counting a filtered event", func(t *testing.T) {
		before := testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...))

		annotated := oldObj.DeepCopy()
		annotated.Annotations = map[string]string{"operator-sdk-extra.webcenter.fr/force-regenerate-tls": "true"}

		assert.True(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: annotated}))
		assert.Equal(t, before, testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...)))
	})

	t.Run("status-only change is filtered and counted", func(t *testing.T) {
		before := testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...))

		statusOnly := oldObj.DeepCopy()
		statusOnly.Labels = map[string]string{"foo": "bar"}

		assert.False(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: statusOnly}))
		assert.Equal(t, before+1, testutil.ToFloat64(PredicateFilteredEvents.WithLabelValues(adapterLabels...)))
	})

	t.Run("nil objects are filtered", func(t *testing.T) {
		assert.False(t, p.Update(event.UpdateEvent{ObjectOld: nil, ObjectNew: oldObj}))
		assert.False(t, p.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: nil}))
	})

	t.Run("create, delete and generic events always pass", func(t *testing.T) {
		assert.True(t, p.Create(event.CreateEvent{Object: oldObj}))
		assert.True(t, p.Delete(event.DeleteEvent{Object: oldObj}))
		assert.True(t, p.Generic(event.GenericEvent{Object: oldObj}))
	})
}
