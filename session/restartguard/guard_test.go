package restartguard

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func title() string { return "t" }

func TestCheck_should_Allow_When_UnderThreshold(t *testing.T) {
	t.Parallel()
	var g Guard
	for i := range Threshold - 1 {
		require.NoError(t, g.Check(title), "attempt %d", i)
		g.Track(title)
	}
	assert.NoError(t, g.Check(title))
}

// The breaker must refuse, not only log: a session whose Start kept failing once retried
// forever, forking tmux subprocesses every time.
func TestCheck_should_Refuse_When_ThresholdReached(t *testing.T) {
	t.Parallel()
	var g Guard
	for range Threshold {
		g.Track(title)
	}
	err := g.Check(title)
	require.ErrorContains(t, err, `refusing to start "t"`)
	assert.ErrorContains(t, err, "crash loop")
}

// The breaker is a self-healing rate limiter, not a kill switch. The cooldown equals the
// window, so by the time it expires the timestamps that tripped it have aged out too.
func TestCheck_should_Allow_When_CooldownExpired(t *testing.T) {
	t.Parallel()
	var g Guard
	for range Threshold {
		g.Track(title)
	}
	require.Error(t, g.Check(title))

	g.mu.Lock()
	g.until = time.Now().Add(-time.Second)
	for i := range g.recent {
		g.recent[i] = time.Now().Add(-Window - time.Second)
	}
	g.mu.Unlock()

	require.NoError(t, g.Check(title))
	g.Track(title)
	assert.NoError(t, g.Check(title), "aged-out restarts must not count toward the next trip")
}
