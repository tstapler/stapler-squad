package wsconn

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type hubFeedPM struct {
	proccontract.ProcessManager
	updates chan []byte
}

func (hubFeedPM) StartControlMode() error      { return nil }
func (hubFeedPM) StopControlMode() error       { return nil }
func (hubFeedPM) GetSessionIdentifier() string { return "" }

func (p hubFeedPM) SubscribeToControlModeUpdates() (string, chan []byte) {
	return "feed", p.updates
}

// The hub must get an instanceHubController: the pump and the registry reach the
// instance behind it by type assertion, so passing a bare Terminal still compiles
// but silently drops alt-screen tracking and Stage 2 escape analytics.
func TestResolveHubOrJoinLegacy_should_FeedTheInstanceFromTheHubPump(t *testing.T) {
	t.Parallel()
	pm := hubFeedPM{updates: make(chan []byte, 1)}
	inst := instance.NewStartedInstanceForTest(t, "hub-controller", pm)
	name := "hub-controller-" + t.Name()
	t.Cleanup(func() { close(pm.updates) })

	hub, done, err := (&ConnectRPCWebSocketHandler{}).resolveHubOrJoinLegacy(nil, inst, "hub-controller", name)
	require.NoError(t, err)
	require.False(t, done)
	t.Cleanup(func() { _ = hub.ForceTeardown() })

	pm.updates <- []byte("\x1b[?1049h")

	wait.RequireEventually(t, inst.GetAltScreenActive, 5*time.Second, time.Millisecond,
		"the pump must observe the alt-screen switch on the instance")
}

func TestInstanceHubController_should_ExposeTheEscapeAnalyticsSource(t *testing.T) {
	t.Parallel()
	inst := instance.NewStartedInstanceForTest(t, "hub-analytics", hubFeedPM{})

	source, ok := any(newInstanceHubController(inst)).(escapeAnalyticsStreamSource)

	require.True(t, ok)
	assert.Nil(t, source.GetEscapeParser())
	assert.Zero(t, source.GetTotalBytesWritten())
	assert.Same(t, inst, hubInstance(newInstanceHubController(inst)))
	assert.Nil(t, hubInstance(&fakeSessionController{}))
}
