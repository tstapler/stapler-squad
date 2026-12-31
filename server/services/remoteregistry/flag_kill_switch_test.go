package remoteregistry

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStdio_should_RefuseToSpawn_When_FlagTurnedOffAfterTransportBuilt(t *testing.T) {
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	var on atomic.Bool
	on.Store(true)
	h.reg.flagEnabled = func(string) bool { return on.Load() }
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	before := MetricCount(MetricProcessStarts, "stdio", "dev-1", "ok")
	on.Store(false)
	_, runErr := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo still-running")

	require.ErrorIs(t, runErr, ErrKindDisabled)
	require.Equal(t, before, MetricCount(MetricProcessStarts, "stdio", "dev-1", "ok"), "wrapper must not start")
}

func TestStdio_should_EvictPooledConnectionAndEndWrapper_When_FlagTurnedOffAfterDial(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	exited := make(chan struct{}, 4)
	h.factory.onWrapperExit = func() { exited <- struct{}{} }
	var on atomic.Bool
	on.Store(true)
	h.reg.flagEnabled = func(string) bool { return on.Load() }
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	_, err = tr.Runner().Run(ctxT(t), "/", "sh", "-c", "true")
	require.NoError(t, err)
	_, pooled := h.pool.Peek("dev-1")
	require.True(t, pooled, "the connection is pooled before the flag flips")

	on.Store(false)
	_, runErr := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo still-served")

	require.ErrorIs(t, runErr, ErrKindDisabled)
	_, pooled = h.pool.Peek("dev-1")
	require.False(t, pooled, "flag-off must evict the pooled connection")
	select {
	case <-exited:
	case <-ctxT(t).Done():
		t.Fatal("the wrapper process was not ended")
	}
}

func TestRegistry_should_EvictCachedTransport_When_KindFlagTurnsOffAndLookupRuns(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	var on atomic.Bool
	on.Store(true)
	h.reg.flagEnabled = func(string) bool { return on.Load() }
	first, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	on.Store(false)
	_, err = h.reg.Transport("dev-1")
	require.ErrorIs(t, err, ErrKindDisabled)
	on.Store(true)
	second, err := h.reg.Transport("dev-1")

	require.NoError(t, err)
	require.NotSame(t, first, second, "the disabled kind's cached transport was evicted, not resurrected")
}

func TestRegistry_should_EndIdleWrapper_When_KindFlagTurnsOffAndLookupRuns(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	exited := make(chan struct{}, 4)
	h.factory.onWrapperExit = func() { exited <- struct{}{} }
	var on atomic.Bool
	on.Store(true)
	h.reg.flagEnabled = func(string) bool { return on.Load() }
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	_, err = tr.Runner().Run(ctxT(t), "/", "sh", "-c", "true")
	require.NoError(t, err)

	on.Store(false)
	_, err = h.reg.Transport("dev-1") // nothing calls Run on the held runner again
	require.ErrorIs(t, err, ErrKindDisabled)

	select {
	case <-exited:
	case <-ctxT(t).Done():
		t.Fatal("an idle pooled wrapper outlived the flag")
	}
}
