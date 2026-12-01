package sessioncreate

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

// retryFailed stores a Failed session and retries it, running whatever the retry
// dispatches through f.deps.Track.
func retryFailed(t *testing.T, f *fixture, title string) *instance.Instance {
	t.Helper()
	inst := f.storedInstance(t, title)
	instance.SetStatusForTest(t, inst, domain.Failed, nil)
	f.deps.FindLive = func(string) *instance.Instance { return inst }

	_, err := f.handler().RetrySessionCreation(context.Background(),
		connect.NewRequest(&sessionv1.RetrySessionCreationRequest{Id: title}))
	require.NoError(t, err)
	return inst
}

func storedStatus(t *testing.T, f *fixture, title string) domain.Status {
	t.Helper()
	data, err := f.storage.FindInstanceDataByID(title)
	require.NoError(t, err)
	return data.Status
}

func TestRetrySessionCreation_should_RecordFailed_When_TheRetriedPipelineFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.deps.ResolutionTimeout = func() time.Duration { return time.Nanosecond }

	inst := retryFailed(t, f, "retry-fails-again")

	assert.Equal(t, domain.Failed, domain.Status(inst.GetStatus()))
	assert.Equal(t, "StartupError", inst.FailureReason())
	assert.Equal(t, domain.Failed, storedStatus(t, f, inst.Title))
}

func TestStaleCreationSweeper_should_FlipARetriedSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.deps.Track = func(func()) {} // the retried pipeline never makes progress

	inst := retryFailed(t, f, "retry-goes-stale")
	NewStaleCreationSweeper(newTestNotifierPoller(inst), f.storage, nil).flipStale(context.Background(), inst)

	assert.Equal(t, domain.Failed, domain.Status(inst.GetStatus()))
	assert.Equal(t, domain.Failed, storedStatus(t, f, inst.Title))
}

// A restart reloads the instance from its row, so the fence must come with it.
func TestStaleCreationSweeper_should_FlipARetriedSession_When_ReloadedAfterARestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.deps.Track = func(func()) {}
	inst := retryFailed(t, f, "retry-then-restart")
	require.NoError(t, f.storage.UpdateInstance(inst)) // the pipeline's first progress write

	data, err := f.storage.FindInstanceDataByID(inst.Title)
	require.NoError(t, err)
	reloaded, err := instance.FromInstanceDataDeferred(*data)
	require.NoError(t, err)
	require.Equal(t, inst.CreationEpoch(), reloaded.CreationEpoch())
	NewStaleCreationSweeper(newTestNotifierPoller(reloaded), f.storage, nil).flipStale(context.Background(), reloaded)

	assert.Equal(t, domain.Failed, storedStatus(t, f, inst.Title))
}

func TestRetrySessionCreation_should_NotDispatch_When_NoStoredRowTakesTheEpoch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.deps.Track = func(func()) { t.Error("no pipeline may be dispatched without a stored fence") }
	inst := f.storedInstance(t, "retry-rowless")
	instance.SetStatusForTest(t, inst, domain.Failed, nil)
	f.deps.FindLive = func(string) *instance.Instance { return inst }
	require.NoError(t, f.storage.DeleteInstance(inst.Title))

	_, err := f.handler().RetrySessionCreation(context.Background(),
		connect.NewRequest(&sessionv1.RetrySessionCreationRequest{Id: "retry-rowless"}))

	assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	assert.Equal(t, domain.Failed, domain.Status(inst.GetStatus()))
}

func TestRetrySessionCreation_should_StayFailed_When_TheEpochCannotBeStored(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	closed := svctest.CreateTestStorage(t)
	require.NoError(t, closed.GetEntClient().Close())
	f.deps.ConcreteStorage = func() *session.Storage { return closed }
	f.deps.Track = func(func()) { t.Error("no pipeline may be dispatched without a stored fence") }
	inst := f.storedInstance(t, "retry-unfenced")
	instance.SetStatusForTest(t, inst, domain.Failed, nil)
	f.deps.FindLive = func(string) *instance.Instance { return inst }

	_, err := f.handler().RetrySessionCreation(context.Background(),
		connect.NewRequest(&sessionv1.RetrySessionCreationRequest{Id: inst.Title}))

	assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	assert.Equal(t, domain.Failed, domain.Status(inst.GetStatus()), "the session must stay retryable")
}
