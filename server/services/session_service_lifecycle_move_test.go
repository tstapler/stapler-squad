package services

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

type fakeMovedTo struct {
	host string
	err  error
}

func (f fakeMovedTo) MovedTo(context.Context, string) (string, bool, error) {
	return f.host, f.host != "" || f.err != nil, f.err
}

func archivedSession(t *testing.T, title string) (*forkTestFixture, string) {
	t.Helper()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	addPausedSession(t, fix, title)
	_, err := fix.svc.ArchiveSession(context.Background(), connect.NewRequest(&sessionv1.ArchiveSessionRequest{SessionId: title}))
	require.NoError(t, err)
	return fix, title
}

func TestUnarchiveSession_should_ReturnFailedPrecondition_When_SessionWasMoved(t *testing.T) {
	t.Parallel()
	fix, title := archivedSession(t, "moved-source")
	fix.svc.SetMoveTombstoneLookup(fakeMovedTo{host: "workspace-7"})

	_, err := fix.svc.UnarchiveSession(context.Background(), connect.NewRequest(&sessionv1.UnarchiveSessionRequest{SessionId: title}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "This session was moved to workspace-7. Use Move back or Take it back.")
	assert.NotNil(t, fix.poller.FindInstance(title).Snapshot().ArchivedAt, "archived_at is unchanged")
}

func TestUnarchiveSession_should_FailClosed_When_MovedLookupErrors(t *testing.T) {
	t.Parallel()
	fix, title := archivedSession(t, "lookup-error")
	fix.svc.SetMoveTombstoneLookup(fakeMovedTo{err: errors.New("db down")})

	_, err := fix.svc.UnarchiveSession(context.Background(), connect.NewRequest(&sessionv1.UnarchiveSessionRequest{SessionId: title}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	assert.NotNil(t, fix.poller.FindInstance(title).Snapshot().ArchivedAt)
}

func TestUnarchiveSession_should_Succeed_When_SessionNeverMoved(t *testing.T) {
	t.Parallel()
	fix, title := archivedSession(t, "never-moved")
	fix.svc.SetMoveTombstoneLookup(fakeMovedTo{})

	_, err := fix.svc.UnarchiveSession(context.Background(), connect.NewRequest(&sessionv1.UnarchiveSessionRequest{SessionId: title}))

	require.NoError(t, err)
	assert.Nil(t, fix.poller.FindInstance(title).Snapshot().ArchivedAt)
}

func TestUnarchiveSession_should_Succeed_When_NoLookupInstalled(t *testing.T) {
	t.Parallel()
	fix, title := archivedSession(t, "no-lookup")

	_, err := fix.svc.UnarchiveSession(context.Background(), connect.NewRequest(&sessionv1.UnarchiveSessionRequest{SessionId: title}))

	require.NoError(t, err)
}
