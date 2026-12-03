package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// forkTestFixture sets up a SessionService wired with a ReviewQueuePoller so
// that findInstance() works correctly (it requires the poller to be set).
type forkTestFixture struct {
	svc     *SessionService
	bus     *events.EventBus
	storage *session.Storage
	poller  *session.ReviewQueuePoller
	cleanup func()
}

func setupForkTestFixture(t testing.TB) *forkTestFixture {
	t.Helper()

	repo := session.NewTestEntRepository(t)

	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)

	bus := events.NewEventBus(16)
	svc := NewSessionService(storage, bus)

	// t.Cleanup runs in LIFO order, so registering the bus teardown here —
	// before svc.Shutdown()'s cleanup below — guarantees Shutdown() (which
	// blocks on any in-flight trackCleanup-tracked goroutines, e.g. from
	// DeleteSession/Destroy()) always runs BEFORE the bus is closed. The repo
	// is closed via its own t.Cleanup registered inside NewTestEntRepository,
	// which (being registered first, earlier in this function) runs last.
	// Callers historically invoked the returned cleanup field themselves (via
	// t.Cleanup(fix.cleanup) or defer fix.cleanup()) which raced ahead of
	// Shutdown's own t.Cleanup — see
	// TestSessionRetentionSweeper_ConvergesWhenAllSiblingsBecomeEligible's
	// "Fail in goroutine after test has completed" panic. The field is now a
	// no-op so those existing call sites remain harmless.
	t.Cleanup(func() {
		bus.Close()
	})
	t.Cleanup(func() { svc.Shutdown() })

	// Wire the ReviewQueuePoller so findInstance() can resolve instances.
	queue := queue.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	poller := session.NewReviewQueuePoller(queue, statusMgr, nil)
	svc.SetReviewQueuePoller(poller)
	// Registered after Shutdown's cleanup so it runs first: any session the test
	// created through CreateSession must not leave its SessionDriver polling.
	t.Cleanup(func() { svctest.StopPollerSessionDrivers(poller) })

	return &forkTestFixture{
		svc:     svc,
		bus:     bus,
		storage: storage,
		poller:  poller,
		cleanup: func() {},
	}
}

// makeInstanceWithCheckpoint creates a minimal Instance that has one checkpoint.
func makeInstanceWithCheckpoint(title string) (*instance.Instance, string) {
	cpID := "test-checkpoint-id"
	inst := instance.NewWithData(fields.Data{
		Title:   title,
		Path:    "/tmp/test",
		Status:  domain.Active,
		Program: "claude",
		Checkpoints: domain.CheckpointList{
			{
				ID:        cpID,
				Label:     "baseline",
				Timestamp: time.Now(),
			},
		},
	})
	return inst, cpID
}

// --------------------------------------------------------------------------
// Input validation tests
// --------------------------------------------------------------------------

func TestForkSession_MissingSessionID(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "",
		CheckpointId: "cp-1",
		NewTitle:     "forked",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
}

func TestForkSession_MissingCheckpointID(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "some-session",
		CheckpointId: "",
		NewTitle:     "forked",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
}

func TestForkSession_MissingNewTitle(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "some-session",
		CheckpointId: "cp-1",
		NewTitle:     "",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
}

func TestForkSession_SessionNotFound(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "nonexistent-session",
		CheckpointId: "cp-1",
		NewTitle:     "forked",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeNotFound, connectErr.Code())
}

func TestForkSession_DuplicateTitle(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	// Register two instances: source "src" and another with the would-be fork title "fork".
	src, _ := makeInstanceWithCheckpoint("src")
	existing, _ := makeInstanceWithCheckpoint("fork")
	svctest.AddInstanceToPoller(fix.poller, src)
	svctest.AddInstanceToPoller(fix.poller, existing)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "src",
		CheckpointId: "cp-1",
		NewTitle:     "fork", // already exists
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeAlreadyExists, connectErr.Code())
}

func TestForkSession_CheckpointNotFound(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	src, _ := makeInstanceWithCheckpoint("src")
	svctest.AddInstanceToPoller(fix.poller, src)

	_, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "src",
		CheckpointId: "no-such-checkpoint",
		NewTitle:     "forked",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	// ForkFromCheckpoint returns an error when checkpoint is not found, which
	// the handler wraps as CodeFailedPrecondition.
	assert.Equal(t, connect.CodeFailedPrecondition, connectErr.Code())
}

func TestForkSession_Success(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	src, cpID := makeInstanceWithCheckpoint("src")
	svctest.AddInstanceToPoller(fix.poller, src)

	resp, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "src",
		CheckpointId: cpID,
		NewTitle:     "forked",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Session)
	assert.Equal(t, "forked", resp.Msg.Session.Title)
}

// TestForkSession_WiresMCPServerURLProvider is the regression test for
// backlog e6c2a88e's fork-path gap: ForkFromCheckpoint builds the new
// instance via NewInstance, which -- unlike CreateWorktreeSession/
// CreateDirectorySession -- never sets MCPServerURL in InstanceOptions, so a
// forked session would launch with no --mcp-config at all unless ForkSession
// explicitly wires the provider itself. Asserts via the "creating session"
// log line (see TestResumeHibernatedSession_WiresProvider's doc comment for
// why: Start(true) runs on its own goroutine against the same *Instance this
// test holds no other handle to observe launch completion on).
func TestForkSession_WiresMCPServerURLProvider(t *testing.T) {
	logs := svctest.CaptureLogs(t)
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	fix.svc.SetMCPServerURL(func() string { return "http://localhost:19193/mcp" })

	src, cpID := makeInstanceWithCheckpoint("fork-provider-src")
	svctest.AddInstanceToPoller(fix.poller, src)

	resp, err := fix.svc.ForkSession(context.Background(), connect.NewRequest(&sessionv1.ForkSessionRequest{
		SessionId:    "fork-provider-src",
		CheckpointId: cpID,
		NewTitle:     "fork-provider-dst",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Session)
	t.Cleanup(func() {
		if inst := fix.svc.findInstance("fork-provider-dst"); inst != nil {
			_ = inst.KillSession()
		}
	})

	wait.RequireEventually(t, func() bool {
		return strings.Contains(logs.String(), "creating session") && strings.Contains(logs.String(), "fork-provider-dst")
	}, 15*time.Second, 20*time.Millisecond, "forked session's initTmuxSession log line must appear")

	assert.Contains(t, logs.String(), "--mcp-config",
		"forked session's launch command must carry --mcp-config")
	assert.Contains(t, logs.String(), "19193",
		"forked session's launch command must use the wired provider's URL")
}

// --------------------------------------------------------------------------
// GetSessionDiff – UUID ID lookup (regression: frontend passes UUIDs)
// --------------------------------------------------------------------------

// TestGetSessionDiff_FindsByUUID verifies that GetSessionDiff resolves the
// incoming session ID via UUID using the ReviewQueuePoller's MatchesID check.
// Before the fix, only Title was matched, so UUID callers got CodeNotFound.
func TestGetSessionDiff_FindsByUUID(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	const testUUID = "22222222-2222-2222-2222-222222222222"
	svctest.AddInstanceToPoller(fix.poller, instance.NewWithData(fields.Data{
		UUID:    testUUID,
		Title:   "diff-session",
		Path:    "/tmp/test-diff",
		Status:  domain.Active,
		Program: "claude",
	}))

	resp, err := fix.svc.GetSessionDiff(context.Background(), connect.NewRequest(&sessionv1.GetSessionDiffRequest{
		Id: testUUID,
	}))

	// Must NOT return CodeNotFound. /tmp/test-diff is not a git repo, so the
	// diff will be empty — but the session must be found by UUID.
	require.NoError(t, err, "GetSessionDiff should find the session by UUID")
	require.NotNil(t, resp)
}

// TestGetSessionDiff_FindsByTitle verifies that legacy Title-based lookups
// still work after the UUID migration.
func TestGetSessionDiff_FindsByTitle(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	svctest.AddInstanceToPoller(fix.poller, instance.NewWithData(fields.Data{
		Title:   "diff-by-title",
		Path:    "/tmp/test-diff-title",
		Status:  domain.Active,
		Program: "claude",
	}))

	resp, err := fix.svc.GetSessionDiff(context.Background(), connect.NewRequest(&sessionv1.GetSessionDiffRequest{
		Id: "diff-by-title",
	}))

	require.NoError(t, err, "GetSessionDiff should still find the session by Title")
	require.NotNil(t, resp)
}

// TestGetSessionDiff_UnknownIDReturnsNotFound verifies that an ID matching no
// session UUID or Title produces CodeNotFound.
func TestGetSessionDiff_UnknownIDReturnsNotFound(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	_, err := fix.svc.GetSessionDiff(context.Background(), connect.NewRequest(&sessionv1.GetSessionDiffRequest{
		Id: "no-such-session",
	}))

	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	assert.Equal(t, connect.CodeNotFound, connectErr.Code())
}

// TestGetSessionDiff_CompletedDirectoryModeSessionReturnsRealDiff guards the
// fix for a completed (not live) session with no git worktree
// (Worktree.WorktreePath == "") but a real Path — a "directory" session.
// Before the fix, GetSessionDiff's completed-session branch only computed
// diff stats when Worktree.WorktreePath was set, so a directory-mode
// session's real changes were silently discarded in favor of an empty
// DiffStats{} — this must fail against that pre-fix code (no else-if branch
// at all) and pass now that one exists.
func TestGetSessionDiff_CompletedDirectoryModeSessionReturnsRealDiff(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "new-file.txt"), []byte("uncommitted change\n"), 0o644))

	// Persisted (not live — never registered with the poller), directory-mode:
	// Path set, no Worktree. GetSessionDiff's findInstance() must miss this
	// session and fall through to the completed-session storage lookup.
	const testUUID = "33333333-3333-3333-3333-333333333333"
	require.NoError(t, fix.storage.AddInstance(instance.NewWithData(fields.Data{
		UUID:    testUUID,
		Title:   "directory-mode-diff-session",
		Path:    repoPath,
		Status:  domain.Stopped,
		Program: "claude",
	})))

	resp, err := fix.svc.GetSessionDiff(context.Background(), connect.NewRequest(&sessionv1.GetSessionDiffRequest{
		Id: testUUID,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.DiffStats)
	assert.Positive(t, resp.Msg.DiffStats.Added,
		"a completed directory-mode session's real uncommitted changes must be reflected in the diff, not silently discarded")
}
