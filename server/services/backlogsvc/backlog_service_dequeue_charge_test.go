package backlogsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
)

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
