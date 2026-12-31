package backlogsvc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/tstapler/stapler-squad/config"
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

func TestWithDequeuePreWriteHold_HoldsItemWhileWriteRuns(t *testing.T) {
	t.Parallel()
	svc, _, itemID := newReadyItemThatCannotSpawn(t)
	svc.cfg = &config.Config{}
	var heldDuring bool
	svc.withDequeuePreWriteHold(itemID, func() { heldDuring = svc.spawnGuard.held(itemID) })
	assert.True(t, heldDuring, "dequeueSpawnBlocks must see a hold while the durable write runs")
	assert.False(t, svc.spawnGuard.held(itemID), "pre-write hold released once the write finishes")
}
