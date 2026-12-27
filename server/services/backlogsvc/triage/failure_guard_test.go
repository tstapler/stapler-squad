package triage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestTriageFailureGuard_ParseErrorCapTripsAndResets(t *testing.T) {
	t.Parallel()
	cfg := config.BacklogCircuitBreakerConfig{TriageParseErrorCap: 3}
	var g triageFailureGuard
	assert.False(t, g.RecordParseError("a", cfg))
	assert.False(t, g.RecordParseError("a", cfg))
	assert.True(t, g.RecordParseError("a", cfg), "third consecutive parse_error trips")
	assert.False(t, g.RecordParseError("a", cfg), "counter reset after trip")

	g.OnTriageSuccess("a")
	assert.False(t, g.RecordParseError("a", cfg))
	assert.False(t, g.RecordParseError("a", cfg), "success reset the count, so two more do not trip")
}

func TestTriageFailureGuard_DefaultParseErrorCapIsThree(t *testing.T) {
	t.Parallel()
	var g triageFailureGuard
	cfg := config.BacklogCircuitBreakerConfig{}
	assert.False(t, g.RecordParseError("a", cfg))
	assert.False(t, g.RecordParseError("a", cfg))
	assert.True(t, g.RecordParseError("a", cfg), "third consecutive parse_error trips")
}

func TestTriageFailureGuard_PoolSaturatedHoldExpires(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	g := triageFailureGuard{now: func() time.Time { return now }}
	cfg := config.BacklogCircuitBreakerConfig{}
	assert.False(t, g.IsHeld("a"))
	assert.False(t, g.RecordPoolSaturated("a", cfg))
	assert.True(t, g.IsHeld("a"))
	now = now.Add(29 * time.Minute)
	assert.True(t, g.IsHeld("a"))
	now = now.Add(2 * time.Minute)
	assert.False(t, g.IsHeld("a"), "default 30m hold elapsed")
}

func TestTriageFailureGuard_PoolSaturatedChronicCapTripsWithinWindow(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	g := triageFailureGuard{now: func() time.Time { return now }}
	cfg := config.BacklogCircuitBreakerConfig{}
	assert.False(t, g.RecordPoolSaturated("a", cfg))
	now = now.Add(31 * time.Minute)
	assert.False(t, g.RecordPoolSaturated("a", cfg))
	now = now.Add(31 * time.Minute)
	assert.True(t, g.RecordPoolSaturated("a", cfg), "third failure inside 2h trips")
	assert.False(t, g.IsHeld("a"), "trip clears the hold; the durable row gates now")
}

func TestTriageFailureGuard_PoolSaturatedOutsideWindowDoesNotTrip(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	g := triageFailureGuard{now: func() time.Time { return now }}
	cfg := config.BacklogCircuitBreakerConfig{}
	for i := 0; i < 5; i++ {
		assert.False(t, g.RecordPoolSaturated("a", cfg), "failures 3h apart never accumulate")
		now = now.Add(3 * time.Hour)
	}
}

func TestTriageFailureGuard_OnTriageSuccessResetsAllState(t *testing.T) {
	t.Parallel()
	var g triageFailureGuard
	cfg := config.BacklogCircuitBreakerConfig{TriageParseErrorCap: 2}
	g.RecordParseError("a", cfg)
	g.RecordPoolSaturated("a", cfg)
	g.RecordPoolSaturated("a", cfg)
	g.OnTriageSuccess("a")
	assert.False(t, g.IsHeld("a"))
	assert.False(t, g.RecordParseError("a", cfg))
	assert.False(t, g.RecordPoolSaturated("a", cfg), "pool count restarted, so this is failure 1 of 3")
	assert.False(t, g.RecordPoolSaturated("a", cfg))
}

func TestTripTriageCircuit_OpensStuckRowAndNotifiesAtTripTime(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(100)
	d := stubDeps(t, storage)
	d.EventBus = func() *events.EventBus { return bus }
	h := New(d)
	item := newGuardItem(t, storage, domain.BacklogStatusReady)
	ch, _ := bus.Subscribe(t.Context())

	h.tripTriageCircuit(t.Context(), item.ID, "my item", domain.BacklogStatusReady, "triage output could not be parsed")

	_, ok, err := storage.OpenStuckState(t.Context(), item.ID, domain.StuckReasonOrphanedTriage)
	require.NoError(t, err)
	assert.True(t, ok, "orphaned_triage row opened immediately")
	var n *events.Event
	select {
	case n = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("no trip notification published")
	}
	assert.Equal(t, int32(sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR), n.NotificationType)
	assert.Contains(t, n.NotificationMessage, "my item")
	assert.Contains(t, n.NotificationMessage, "could not be parsed")
}

func TestTriageFailureGuard_DifferentFailureKindBreaksTheStreak(t *testing.T) {
	t.Parallel()
	cfg := config.BacklogCircuitBreakerConfig{TriageParseErrorCap: 2, TriagePoolSaturatedCap: 2}
	g := &triageFailureGuard{now: func() time.Time { return time.Unix(1000, 0) }}

	assert.False(t, g.RecordParseError("a", cfg))
	assert.False(t, g.RecordPoolSaturated("a", cfg), "pool_saturated between parse_errors resets the parse_error streak")
	assert.False(t, g.RecordParseError("a", cfg), "streak restarted, so one parse_error does not trip a cap of 2")
	assert.False(t, g.RecordPoolSaturated("a", cfg), "parse_error between pool_saturated failures resets that streak")
}
