package unfinishedwork

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/unfinished"
	"github.com/tstapler/stapler-squad/testutil/gitfake"
)

// The worktreeHeadSHA tests swap the process-wide git backend, so they are not parallel.

const headSHA = "0123456789abcdef0123456789abcdef01234567"

func TestWorktreeHeadSHA_RoutesResolveRefThroughBackend(t *testing.T) {
	rig := gitfake.NewRig(t)
	rig.Install(t)
	rig.GoGit.OnResolveRef = func(backend.RepoLocation, backend.RefName) (backend.CommitSHA, error) { return headSHA, nil }

	assert.Equal(t, headSHA, worktreeHeadSHA(context.Background(), "/wt"))
	rig.RequireOnlyGoGit(t, backend.OpResolveRef)
	assert.Equal(t, "HEAD", rig.GoGit.Calls()[0].Arg)
}

func TestWorktreeHeadSHA_EmptyOnError(t *testing.T) {
	fake := gitfake.New("backend")
	gitfake.Use(t, fake)
	fake.OnResolveRef = func(backend.RepoLocation, backend.RefName) (backend.CommitSHA, error) { return "", backend.ErrUnborn }

	assert.Empty(t, worktreeHeadSHA(context.Background(), "/wt"))
}

// repoReader lists no worktrees; "/slow" waits for release and "/broken" fails.
type repoReader struct{ release chan struct{} }

func (r repoReader) ListWorktrees(repoPath string) ([]unfinished.WorktreeInfo, error) {
	switch repoPath {
	case "/slow":
		<-r.release
	case "/broken":
		return nil, errors.New("not a repository")
	}
	return nil, nil
}
func (repoReader) ResolveDefaultBranch(string) string  { return "" }
func (repoReader) HasUncommitted(string) (bool, error) { return false, nil }
func (repoReader) AheadBehind(context.Context, string, string) (int, int, error) {
	return 0, 0, nil
}
func (repoReader) CommitMessages(context.Context, string, string, int) ([]string, error) {
	return nil, nil
}
func (repoReader) DiffShortstat(string) (unfinished.DiffStat, error) {
	return unfinished.DiffStat{}, nil
}

// startScanning runs a scanner over repoReader and returns it with a source of its scan-completed events.
func startScanning(t *testing.T, reader unfinished.VCSReader, release chan struct{}) (*UnfinishedWorkService, func() *events.Event) {
	t.Helper()
	bus := events.NewEventBus(32)
	scanner := unfinished.NewScannerWithReader(bus, nil, reader)
	ctx, cancel := context.WithCancel(context.Background())
	published, _ := bus.Subscribe(ctx)
	scanner.Start(ctx)
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	t.Cleanup(func() { open(); cancel(); scanner.Wait(); bus.Close() })
	next := func() *events.Event {
		deadline := time.After(10 * time.Second)
		for {
			select {
			case ev := <-published:
				if ev.Type == unfinished.EventUnfinishedScanCompleted {
					return ev
				}
			case <-deadline:
				t.Fatal("no scan completed")
				return nil
			}
		}
	}
	return NewUnfinishedWorkService(scanner, nil, bus, nil, nil), next
}

func TestScanCompleted_ShouldBeHeldBack_UntilEveryTrackedRepoHasAnswered(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	svc, next := startScanning(t, repoReader{release: release}, release)
	svc.scanner.AddRepo("/slow")
	svc.scanner.AddRepo("/fast")

	assert.Nil(t, svc.convertUnfinishedEvent(next()), "/slow has not answered, so nothing can claim to be clean")
	release <- struct{}{}
	assert.NotNil(t, svc.convertUnfinishedEvent(next()).GetScanCompleted())
}

func TestScanCompleted_ShouldNameARepoThatCouldNotBeListed(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	svc, next := startScanning(t, repoReader{release: release}, release)
	svc.scanner.AddRepo("/broken")

	done := svc.convertUnfinishedEvent(next()).GetScanCompleted()
	require.NotNil(t, done)
	assert.Equal(t, []string{"/broken"}, done.GetFailedRepos(), "an empty list must not read as clean")
}

func TestScanCompleted_ShouldFollow_WhenTheOnlyUnansweredRepoIsRemoved(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	svc, next := startScanning(t, repoReader{release: release}, release)
	svc.scanner.AddRepo("/slow")
	svc.scanner.RemoveRepo("/slow")

	assert.NotNil(t, svc.convertUnfinishedEvent(next()).GetScanCompleted())
}

// A new watcher must learn that the snapshot is final without waiting for the next scan, which
// never comes when no repo is tracked.
func TestWatchUnfinishedWork_ShouldEndAnEmptySnapshotWithScanCompleted(t *testing.T) {
	t.Parallel()
	svc, cleanup := setupUWSFixture(t)
	t.Cleanup(cleanup)

	_, handler := sessionv1connect.NewUnfinishedWorkServiceHandler(svc)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sessionv1connect.NewUnfinishedWorkServiceClient(server.Client(), server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.WatchUnfinishedWork(ctx, connect.NewRequest(&sessionv1.WatchUnfinishedWorkRequest{}))
	require.NoError(t, err)
	defer func() { assert.NoError(t, stream.Close()) }()

	require.True(t, stream.Receive(), "no event: %v", stream.Err())
	marker := stream.Msg().GetScanCompleted()
	require.NotNil(t, marker)
	assert.Nil(t, marker.GetCompletedAt(), "no scan has run, so there is no completion time")
}

// ---------------------------------------------------------------------------
// GetWorktreeDiff (UnfinishedWorkService)
// ---------------------------------------------------------------------------

// newMinimalUnfinishedWorkService constructs an UnfinishedWorkService with a
// real (but empty) Scanner backed by a temp-dir StateStore. No background
// scan goroutines are started, so it is safe to use in unit tests.
func newMinimalUnfinishedWorkService(t *testing.T) *UnfinishedWorkService {
	t.Helper()
	tmpDir := t.TempDir()
	stateStore, err := unfinished.NewStateStore(tmpDir + "/state.json")
	require.NoError(t, err)
	bus := events.NewEventBus(16)
	scanner := unfinished.NewScanner(bus, stateStore)
	return NewUnfinishedWorkService(scanner, stateStore, bus, nil, nil)
}

// TestGetWorktreeDiff_EmptyRepoPath verifies that missing repo_path or branch
// yields CodeNotFound (the scanner returns !ok, which the handler maps to
// CodeNotFound — the handler has no explicit empty-field validation).
func TestGetWorktreeDiff_EmptyRepoPath(t *testing.T) {
	t.Parallel()
	svc := newMinimalUnfinishedWorkService(t)

	_, err := svc.GetWorktreeDiff(context.Background(), connect.NewRequest(&sessionv1.GetWorktreeDiffRequest{
		RepoPath: "",
		Branch:   "",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeNotFound, connectErr.Code())
}

// TestGetWorktreeDiff_SessionNotFound verifies that a repo+branch pair that
// has not been scanned returns CodeNotFound.
func TestGetWorktreeDiff_SessionNotFound(t *testing.T) {
	t.Parallel()
	svc := newMinimalUnfinishedWorkService(t)

	_, err := svc.GetWorktreeDiff(context.Background(), connect.NewRequest(&sessionv1.GetWorktreeDiffRequest{
		RepoPath: "/nonexistent/repo",
		Branch:   "main",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeNotFound, connectErr.Code())
}
