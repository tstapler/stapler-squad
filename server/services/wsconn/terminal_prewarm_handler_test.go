package wsconn

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/streamhubrollout"
	"github.com/tstapler/stapler-squad/session/external"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/procbackend"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

// These tests drive the prewarm through streamTerminal, the handler every stream enters, so they
// cover the routing and refusals that the prewarmTerminal unit tests above cannot see.

const federatedPrewarmSessionID = "host_01ARZ3NDEKTSV4RRFFQ69G5FAV/some-session"

// handlerPrewarmFixture is prewarmFixture plus a handler that resolves the session by title.
func handlerPrewarmFixture(t *testing.T, title string) (*ConnectRPCWebSocketHandler, *instance.Instance, *sessionv1.CurrentPaneRequest, string) {
	t.Helper()
	h, inst, req, key := prewarmFixture(t, title)
	poller := svctest.NewEmptyPoller()
	poller.SetInstances([]*instance.Instance{inst})
	h.sessionService = &services.SessionService{ReviewQueuePoller: poller}
	return h, inst, req, key
}

// streamPrewarm runs one StreamTerminal request through h.streamTerminal.
func streamPrewarm(t *testing.T, h *ConnectRPCWebSocketHandler, sessionID, shellID string, req *sessionv1.CurrentPaneRequest) error {
	t.Helper()
	stream, _, cleanup := createTestWebSocketPair(t)
	t.Cleanup(cleanup)
	msg, err := proto.Marshal(&sessionv1.TerminalData{
		SessionId: sessionID,
		ShellId:   shellID,
		Data:      &sessionv1.TerminalData_CurrentPaneRequest{CurrentPaneRequest: req},
	})
	require.NoError(t, err)
	stream.requestMsg = msg
	return h.streamTerminal(stream)
}

// requireRefused asserts err is a refused prewarm that the client sees as FailedPrecondition, and that
// nothing about the session or its hub changed.
func requireRefused(t *testing.T, err error, inst *instance.Instance, key string) {
	t.Helper()
	require.ErrorIs(t, err, errPrewarmSkipped)
	assert.Equal(t, "failed_precondition", endStreamErrorCode(err))
	_, hubExists := HubRegistry.hubs.Load(key)
	assert.False(t, hubExists, "a refused prewarm must not create a hub")
	assert.False(t, inst.HasTerminalViewers(), "a refused prewarm must not hold the session")
	assert.True(t, inst.Snapshot().LastViewed.IsZero(), "a refused prewarm must not stamp last-viewed")
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_TheFlagIsOff(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-flag-off")
	bkfFlagWriter(t)(featureflags.ReviewQueuePrefetchFlagName, false)

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_TheHandlerHasNoFlagRegistry(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-no-registry")
	h.flags = nil // fails closed

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_ItTargetsAShell(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-shell")

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "shell-1", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_TheSessionIsExternal(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-external")
	h.sessionService = &services.SessionService{} // no poller: resolution falls through to discovery
	h.externalDiscovery = external.NewExternalSessionDiscovery()
	h.externalDiscovery.AddSessionForTest("sock", inst)

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_TheSessionIsFederated(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-federated")

	requireRefused(t, streamPrewarm(t, h, federatedPrewarmSessionID, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_ReturnNotFound_When_TheSessionDoesNotExist(t *testing.T) {
	h, _, req, _ := handlerPrewarmFixture(t, "hp-missing")

	err := streamPrewarm(t, h, "no-such-session", "", req)

	require.Error(t, err)
	assert.NotErrorIs(t, err, errPrewarmSkipped, "an unknown session is an error, not a skip")
	assert.Contains(t, err.Error(), "session not found: no-such-session")
	assert.NotEqual(t, "failed_precondition", endStreamErrorCode(err))
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_ASessionPrewarmIsAlreadyRunning(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-per-session")
	require.True(t, registerPrewarm(key, func() {}))
	t.Cleanup(func() { unregisterPrewarm(key) })

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_RefuseWithFailedPrecondition_When_AllGlobalSlotsAreTaken(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-global")
	for i := 0; i < cap(prewarmSlots); i++ {
		prewarmSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for i := 0; i < cap(prewarmSlots); i++ {
			<-prewarmSlots
		}
	})

	requireRefused(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req), inst, key)
}

func TestStreamTerminal_Prewarm_should_SizeTheHubAndEndCleanly_When_Accepted(t *testing.T) {
	h, inst, req, key := handlerPrewarmFixture(t, "hp-accepted")

	require.NoError(t, streamPrewarm(t, h, inst.Snapshot().Title, "", req))

	hub, ok := HubRegistry.hubs.Load(key)
	require.True(t, ok)
	assert.Equal(t, mustHubSize(t, 120, 40), hub.NegotiatedSize())
	assert.Zero(t, hub.SubscriberCount())
	assert.False(t, inst.HasTerminalViewers(), "the hibernation hold is released")
	assert.True(t, inst.Snapshot().LastViewed.IsZero(), "a prewarm is not a view")
}

// blockingPane parks every pane resize until release is closed; the tymux backend's resize takes no
// context, so only the hub's own deadline can end the wait for it.
type blockingPane struct {
	prewarmPane
	started chan struct{}
	release chan struct{}
	starts  atomic.Int32
}

func (p *blockingPane) SetWindowSize(int, int) error {
	if p.starts.Add(1) == 1 {
		close(p.started)
	}
	<-p.release
	return nil
}

// yieldRuns keeps -count reruns off each other's registry hub, which outlives a test.
var yieldRuns atomic.Int32

func TestStreamTerminal_Prewarm_should_YieldToARealAttach_And_KeepOffForTheBackoff(t *testing.T) {
	h, _, req, _ := handlerPrewarmFixture(t, "hp-yield")
	pane := &blockingPane{started: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { close(pane.release) }) // runs after the hub-side cleanups registered below
	inst := instance.NewManagedStartedInstanceForTest(t, fmt.Sprintf("hp-yield-blocking-%d", yieldRuns.Add(1)), procbackend.NewTymuxBackend(pane))
	poller := svctest.NewEmptyPoller()
	poller.SetInstances([]*instance.Instance{inst})
	h.sessionService = &services.SessionService{ReviewQueuePoller: poller}
	snap := inst.Snapshot()
	key := streamhubrollout.StreamHubSessionKey(snap.TmuxNameTitle(), snap.TmuxPrefix)
	t.Cleanup(func() { recentAttaches.Delete(key); unregisterPrewarm(key) })

	prewarmErr := make(chan error, 1)
	go func() { prewarmErr <- streamPrewarm(t, h, inst.Snapshot().Title, "", req) }()
	select {
	case <-pane.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the prewarm never reached its pane resize")
	}
	assert.True(t, inst.HasTerminalViewers(), "a running prewarm holds the session against hibernation")

	// A real attach begins with cancelPrewarm in streamViaHub; its empty handshake then fails fast.
	attachStream, _, cleanup := createTestWebSocketPair(t)
	t.Cleanup(cleanup)
	require.Error(t, h.streamViaHub(attachStream, inst))

	select {
	case err := <-prewarmErr:
		require.ErrorIs(t, err, errPrewarmSkipped)
		assert.Equal(t, "failed_precondition", endStreamErrorCode(err))
	case <-time.After(5 * time.Second):
		t.Fatal("a real attach did not cancel the prewarm")
	}
	hub, ok := HubRegistry.hubs.Load(key)
	require.True(t, ok)
	assert.Zero(t, hub.NegotiatedSize(), "a cut-short warm must be redone by the attach")
	assert.False(t, inst.HasTerminalViewers(), "the hold is released when the prewarm ends")

	// Within the back-off a new prewarm must not start (its pane resize would never be reached).
	resizesBefore := pane.starts.Load()
	err := streamPrewarm(t, h, inst.Snapshot().Title, "", req)
	require.ErrorIs(t, err, errPrewarmSkipped)
	assert.Equal(t, resizesBefore, pane.starts.Load(), "the back-off prewarm never reached the pane")
}
