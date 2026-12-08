package backlogsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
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

func TestTriageFailureGuard_DefaultParseErrorCapIsOne(t *testing.T) {
	t.Parallel()
	var g triageFailureGuard
	assert.True(t, g.RecordParseError("a", config.BacklogCircuitBreakerConfig{}))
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
	svc, storage, itemID := newReadyItemThatCannotSpawn(t)
	bus := events.NewEventBus(100)
	svc.SetEventBus(bus)
	ch, _ := bus.Subscribe(t.Context())

	svc.tripTriageCircuit(t.Context(), itemID, "my item", domain.BacklogStatusReady, "triage output could not be parsed")

	_, ok, err := storage.OpenStuckState(t.Context(), itemID, domain.StuckReasonOrphanedTriage)
	require.NoError(t, err)
	assert.True(t, ok, "orphaned_triage row opened immediately")
	n := <-ch
	assert.Equal(t, int32(sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR), n.NotificationType)
	assert.Contains(t, n.NotificationMessage, "my item")
	assert.Contains(t, n.NotificationMessage, "could not be parsed")
}

func TestDequeueSpawnGuard_ReleaseIfUnchangedKeepsNewerHold(t *testing.T) {
	t.Parallel()
	var g dequeueSpawnGuard
	until := g.holdFor("a", time.Minute)
	g.releaseIfUnchanged("a", until)
	assert.False(t, g.held("a"), "pre-write hold released after the charge")

	until = g.holdFor("a", time.Minute)
	g.hold("a", time.Hour) // the charge's own fallback hold
	g.releaseIfUnchanged("a", until)
	assert.True(t, g.held("a"), "a hold set meanwhile survives")
}

func TestChargeDequeueSpawnFailure_HoldsItemWhileDurableWriteRuns(t *testing.T) {
	t.Parallel()
	svc, _, itemID := newReadyItemThatCannotSpawn(t)
	svc.cfg = &config.Config{}
	item, err := svc.storage.GetBacklogItem(t.Context(), itemID)
	require.NoError(t, err)
	var heldDuring bool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// A concurrent sweep tick polling the guard while the write runs.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if svc.spawnGuard.held(itemID) {
				heldDuring = true
				return
			}
		}
	}()
	svc.chargeDequeueSpawnFailure(t.Context(), *item, domain.BacklogStatusReady, errSpawnBoom)
	cancel()
	<-done
	assert.True(t, heldDuring, "dequeueSpawnBlocks must see a hold before MarkStuck completes")
}
