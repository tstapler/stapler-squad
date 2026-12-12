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
