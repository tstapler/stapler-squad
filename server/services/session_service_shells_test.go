package services

// session_service_shells_test.go — unit tests for the shell RPC handlers:
// SpawnShell, StopShell, RestartShell, ListShells, DeleteShell.
//
// Test strategy:
//   - Error-path tests (missing session ID, session not in DB, session not running)
//     require no tmux and use only storage + poller fixture plumbing.
//   - Success-path tests pre-populate an Instance's in-memory shell registry via
//     shells.Shells.AddShellInMemory to avoid spawning real tmux processes.
//   - RestartShell_Success is omitted: RestartShell always spawns a new sibling
//     tmux session (handle.Spawn), which requires a live tmux server; this belongs
//     in integration tests rather than unit tests.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/shells"
)

// makeStoppedShell returns a Shell in the Stopped state with closed channels so
// that DeleteShell's watcherDone drain completes immediately.
func makeStoppedShell(id, name string) *shells.Shell {
	exitCh := make(chan struct{})
	close(exitCh)
	watcherDone := make(chan struct{})
	close(watcherDone)
	return &shells.Shell{
		ID:         id,
		Name:       name,
		Command:    "/bin/sh",
		WorkingDir: "/tmp",
		Status:     shells.ShellStatusStopped,
		OrderIndex: 0,
		StartedAt:  time.Now(),
	}
}

// makeRunningShell returns a Shell in the Running state.
// watcherDone is left as nil — callers that need DeleteShell to drain
// must close it or use makeStoppedShell.
func makeRunningShell(id, name string) *shells.Shell {
	return &shells.Shell{
		ID:         id,
		Name:       name,
		Command:    "/bin/sh",
		WorkingDir: "/tmp",
		Status:     shells.ShellStatusRunning,
		OrderIndex: 0,
		StartedAt:  time.Now(),
	}
}

// shellsFixture extends forkTestFixture with a convenience method for adding a
// session to both storage (so resolveSessionTitle finds it) and to the poller
// (so FindLiveInstance returns the live instance).
type shellsFixture struct {
	*forkTestFixture
}

func setupShellsFixture(t *testing.T) *shellsFixture {
	t.Helper()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	return &shellsFixture{fix}
}

// addLiveSession creates a paused session in storage (so ListInstanceData finds it)
// and returns the loaded Instance registered with the poller.
func (f *shellsFixture) addLiveSession(t *testing.T, title string) *instance.Instance {
	t.Helper()
	addPausedSession(t, f.forkTestFixture, title)
	// addPausedSession already calls addInstanceToPoller with the loaded instance.
	// Retrieve it from the poller so the caller can manipulate it.
	inst := f.svc.FindLiveInstance(title)
	require.NotNilf(t, inst, "addLiveSession: poller must hold %q after addPausedSession", title)
	return inst
}

// addStorageOnlySession creates a session in storage but does NOT add it to the poller,
// simulating a session that exists in the DB but has no live running instance.
func (f *shellsFixture) addStorageOnlySession(t *testing.T, title string) {
	t.Helper()
	inst := instance.NewWithData(fields.Data{
		Title:     title,
		Path:      "/tmp/test",
		Status:    domain.Paused,
		Program:   "claude",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})
	err := f.storage.AddInstance(inst)
	require.NoErrorf(t, err, "addStorageOnlySession: failed to persist %q", title)
}

// --------------------------------------------------------------------------
// SpawnShell tests
// --------------------------------------------------------------------------

func TestSpawnShell_EmptySessionId(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)

	_, err := fix.svc.SpawnShell(context.Background(), connect.NewRequest(&sessionv1.SpawnShellRequest{
		SessionId: "",
		Command:   "/bin/sh",
	}))

	assertConnectCode(t, err, connect.CodeInvalidArgument)
}

func TestSpawnShell_SessionNotFound(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)

	_, err := fix.svc.SpawnShell(context.Background(), connect.NewRequest(&sessionv1.SpawnShellRequest{
		SessionId: "no-such-session",
		Command:   "/bin/sh",
	}))

	assertConnectCode(t, err, connect.CodeNotFound)
}

func TestSpawnShell_SessionNotRunning(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	// Session exists in DB but is not registered with the poller (no live instance).
	fix.addStorageOnlySession(t, "paused-session")

	_, err := fix.svc.SpawnShell(context.Background(), connect.NewRequest(&sessionv1.SpawnShellRequest{
		SessionId: "paused-session",
		Command:   "/bin/sh",
	}))

	assertConnectCode(t, err, connect.CodeFailedPrecondition)
}

// --------------------------------------------------------------------------
// StopShell tests
// --------------------------------------------------------------------------

func TestStopShell_SessionNotFound(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)

	_, err := fix.svc.StopShell(context.Background(), connect.NewRequest(&sessionv1.StopShellRequest{
		SessionId: "no-such-session",
		ShellId:   "shell-1",
	}))

	assertConnectCode(t, err, connect.CodeNotFound)
}

func TestStopShell_Success(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "stop-test-session")

	const shellID = "shell-stop-001"
	inst.Shells().AddShellInMemory(makeRunningShell(shellID, "bash"))

	resp, err := fix.svc.StopShell(context.Background(), connect.NewRequest(&sessionv1.StopShellRequest{
		SessionId: "stop-test-session",
		ShellId:   shellID,
	}))

	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	assert.True(t, resp.Msg.Success)
	assert.Contains(t, resp.Msg.Message, shellID)
}

// --------------------------------------------------------------------------
// RestartShell tests
// --------------------------------------------------------------------------

func TestRestartShell_SessionNotFound(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)

	_, err := fix.svc.RestartShell(context.Background(), connect.NewRequest(&sessionv1.RestartShellRequest{
		SessionId: "no-such-session",
		ShellId:   "shell-1",
	}))

	assertConnectCode(t, err, connect.CodeNotFound)
}

// TestRestartShell_ShellNotFound verifies that RestartShell returns CodeInternal when
// the shell ID is not found in the live instance (the Instance method returns an error
// which the handler wraps as CodeInternal).
func TestRestartShell_ShellNotFound(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	fix.addLiveSession(t, "restart-test-session")

	_, err := fix.svc.RestartShell(context.Background(), connect.NewRequest(&sessionv1.RestartShellRequest{
		SessionId: "restart-test-session",
		ShellId:   "no-such-shell",
	}))

	// Shells.RestartShell returns an error for unknown shell IDs, wrapped as CodeInternal.
	assertConnectCode(t, err, connect.CodeInternal)
}

// --------------------------------------------------------------------------
// ListShells tests
// --------------------------------------------------------------------------

func TestListShells_EmptySession(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	fix.addLiveSession(t, "list-empty-session")

	resp, err := fix.svc.ListShells(context.Background(), connect.NewRequest(&sessionv1.ListShellsRequest{
		SessionId: "list-empty-session",
	}))

	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	assert.Empty(t, resp.Msg.Shells, "expected no shells for a freshly created session")
}

func TestListShells_ReturnsAll(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "list-populated-session")

	inst.Shells().AddShellInMemory(makeStoppedShell("shell-a", "alpha"))
	inst.Shells().AddShellInMemory(makeStoppedShell("shell-b", "beta"))

	resp, err := fix.svc.ListShells(context.Background(), connect.NewRequest(&sessionv1.ListShellsRequest{
		SessionId: "list-populated-session",
	}))

	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	assert.Len(t, resp.Msg.Shells, 2, "expected exactly 2 shells")

	ids := make(map[string]bool, 2)
	for _, sh := range resp.Msg.Shells {
		ids[sh.Id] = true
	}
	assert.True(t, ids["shell-a"], "shell-a must be in response")
	assert.True(t, ids["shell-b"], "shell-b must be in response")
}

// TestListShells_SessionNotRunning verifies that ListShells returns an empty list
// (not an error) when the session exists in storage but has no live instance.
// The handler intentionally returns [] rather than an error to support frontend
// polling during session startup.
func TestListShells_SessionNotRunning(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	fix.addStorageOnlySession(t, "list-not-running")

	resp, err := fix.svc.ListShells(context.Background(), connect.NewRequest(&sessionv1.ListShellsRequest{
		SessionId: "list-not-running",
	}))

	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	assert.Empty(t, resp.Msg.Shells)
}

// --------------------------------------------------------------------------
// DeleteShell tests
// --------------------------------------------------------------------------

func TestDeleteShell_SessionNotFound(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)

	_, err := fix.svc.DeleteShell(context.Background(), connect.NewRequest(&sessionv1.DeleteShellRequest{
		SessionId: "no-such-session",
		ShellId:   "shell-1",
	}))

	assertConnectCode(t, err, connect.CodeNotFound)
}

func TestDeleteShell_Success(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "delete-test-session")

	const shellID = "shell-delete-001"
	// Use a stopped shell. DeleteShell calls StopShell (no-op on already-stopped shells)
	// and then checks sh.watcherDone — a nil watcherDone is safe (the nil guard is in
	// DeleteShell itself). No real tmux interaction occurs.
	inst.Shells().AddShellInMemory(&shells.Shell{
		ID:         shellID,
		Name:       "bash",
		Command:    "/bin/sh",
		WorkingDir: "/tmp",
		Status:     shells.ShellStatusStopped,
		OrderIndex: 0,
		StartedAt:  time.Now(),
	})

	resp, err := fix.svc.DeleteShell(context.Background(), connect.NewRequest(&sessionv1.DeleteShellRequest{
		SessionId: "delete-test-session",
		ShellId:   shellID,
	}))

	require.NoError(t, err)
	require.NotNil(t, resp.Msg)
	assert.True(t, resp.Msg.Success)
	assert.Contains(t, resp.Msg.Message, shellID)

	// Verify the shell is no longer returned by ListShells.
	listResp, listErr := fix.svc.ListShells(context.Background(), connect.NewRequest(&sessionv1.ListShellsRequest{
		SessionId: "delete-test-session",
	}))
	require.NoError(t, listErr)
	assert.Empty(t, listResp.Msg.Shells, "shell must be removed from memory after DeleteShell")
}

// TestResolveSessionTitle_LiveInstanceSkipsStorage proves a live session resolves
// without touching storage: the fixture's storage holds no row for it, so any DB
// fallback would return NotFound.
func TestResolveSessionTitle_LiveInstanceSkipsStorage(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "live-only")
	require.NoError(t, fix.storage.DeleteInstance("live-only"))

	title, err := fix.svc.resolveSessionTitle("live-only")
	require.NoError(t, err)
	assert.Equal(t, "live-only", title)

	byUUID, err := fix.svc.resolveSessionTitle(inst.Snapshot().UUID)
	require.NoError(t, err)
	assert.Equal(t, "live-only", byUUID)
}

// A delete after a restart finds the session only in storage; its persisted shells must still be
// closed (the session's own tmux kill does not reach its sibling shell sessions).
func TestStopShellsBeforeDelete_should_CloseThePersistedShells_When_TheSessionIsNotLive(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := instance.NewWithData(fields.Data{
		Title: "shells-not-live", UUID: "uuid-shells-not-live", Path: "/tmp/test", Status: domain.Paused,
		Program: "claude", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		TmuxServerSocket: "ssq-test-no-such-server", // an isolated socket, so tmux touches no live server,
	})
	require.NoError(t, fix.storage.AddInstance(inst))
	repo := fix.storage.ShellRepository()
	require.NoError(t, repo.CreateShell(context.Background(), "shells-not-live", domain.ShellData{
		ID: "sh-1", Name: "sh", Command: "sh", TmuxSessionName: "shells-not-live_shell_sh-1",
	}))
	data := inst.ToInstanceData()

	fix.svc.stopShellsBeforeDelete(nil, data)

	require.Eventually(t, func() bool {
		rows, err := repo.ListShells(context.Background(), "shells-not-live")
		return err == nil && len(rows) == 1 && rows[0].Status == string(shells.ShellStatusStopped)
	}, 10*time.Second, 10*time.Millisecond, "the persisted shell was never marked stopped")
}

// updateRecordingRepo records the statuses written through it.
type updateRecordingRepo struct {
	shells.ShellRepository
	listDelay time.Duration // a slow listing, as under SQLite writer contention
	mu        sync.Mutex
	updated   map[string]string
}

func (r *updateRecordingRepo) ListShellsForSession(ctx context.Context, title, uuid string) ([]domain.ShellData, error) {
	<-time.After(r.listDelay) // stands in for a slow database read; it must outlast the budget
	return r.ShellRepository.ListShellsForSession(ctx, title, uuid)
}

func (r *updateRecordingRepo) UpdateShellStatus(ctx context.Context, id, status string, code *int) error {
	r.mu.Lock()
	if r.updated == nil {
		r.updated = map[string]string{}
	}
	r.updated[id] = status
	r.mu.Unlock()
	return r.ShellRepository.UpdateShellStatus(ctx, id, status, code)
}

func (r *updateRecordingRepo) status(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.updated[id]
}

// Rebuilding the session from its stored record probes the disk and tmux, and can outlast the
// delete budget. The persisted rows are read before the rebuild, so the stop that carries on in
// the background still finds them after the delete removes the session row.
func TestStopStoredShells_should_StopTheShellsInTheBackground_When_TheRebuildOutlastsTheBudget(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := instance.NewWithData(fields.Data{
		Title: "shells-slow-rebuild", UUID: "uuid-shells-slow-rebuild", Path: "/tmp/test", Status: domain.Paused,
		Program: "claude", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		TmuxServerSocket: "ssq-test-no-such-server",
	})
	require.NoError(t, fix.storage.AddInstance(inst))
	// The listing outlasts the budget too: it is waited for, not bounded by it.
	repo := &updateRecordingRepo{ShellRepository: fix.storage.ShellRepository(), listDelay: 200 * time.Millisecond}
	require.NoError(t, repo.CreateShell(context.Background(), "shells-slow-rebuild", domain.ShellData{
		ID: "sh-1", Name: "sh", Command: "sh", TmuxSessionName: "shells-slow-rebuild_shell_sh-1",
	}))
	data := inst.ToInstanceData()
	release := make(chan struct{})
	slow := func(d domain.InstanceData) (*instance.Instance, error) {
		<-release
		return instance.FromInstanceDataDeferred(d)
	}

	fix.svc.stopStoredShells(data, slow, repo, 50*time.Millisecond)
	require.NoError(t, fix.storage.DeleteInstance("shells-slow-rebuild")) // the delete goes on without the stop
	close(release)

	require.Eventually(t, func() bool { return repo.status("sh-1") == string(shells.ShellStatusStopped) },
		30*time.Second, 10*time.Millisecond, "the shell was orphaned: its rows were read after the session row went")
}

// The bound holds for a rebuild that never finishes.
func TestStopStoredShells_should_ReturnWithinTheBudget_When_RebuildingTheSessionHangs(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	hang := func(domain.InstanceData) (*instance.Instance, error) {
		<-release
		return nil, errors.New("released")
	}

	start := time.Now()
	fix.svc.stopStoredShells(domain.InstanceData{Title: "hangs"}, hang, fix.storage.ShellRepository(), 50*time.Millisecond)

	assert.Less(t, time.Since(start), 2*time.Second)
}

// DeleteSession marks the live record before anything else can revive it: a stale revival between
// Destroy and the row delete would leave a live session that nothing destroys again.
func TestDeleteSession_should_MarkTheLiveRecordDeleted(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "delete-marks")

	_, err := fix.svc.DeleteSession(context.Background(), connect.NewRequest(&sessionv1.DeleteSessionRequest{Id: "delete-marks"}))

	require.NoError(t, err)
	assert.True(t, inst.IsDeleted())
}

// failingDeleteStore fails the row delete, as a locked or broken database does.
type failingDeleteStore struct{ session.InstanceStore }

func (failingDeleteStore) DeleteInstance(string) error { return errors.New("delete failed") }

// The row stays when its delete fails, so the record must not stay marked deleted: the user could
// never restart or resume it again.
func TestDeleteSession_should_ClearTheDeletedMark_When_TheRowDeleteFails(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "delete-fails")
	fix.svc.storage = failingDeleteStore{fix.svc.storage}

	_, err := fix.svc.DeleteSession(context.Background(), connect.NewRequest(&sessionv1.DeleteSessionRequest{Id: "delete-fails"}))

	require.Error(t, err)
	assert.False(t, inst.IsDeleted())
}

func TestStopShellsBeforeDelete_should_StopALiveSessionsShells(t *testing.T) {
	t.Parallel()
	fix := setupShellsFixture(t)
	inst := fix.addLiveSession(t, "shells-live")
	inst.Shells().AddShellInMemory(makeRunningShell("a", "a"))

	fix.svc.stopShellsBeforeDelete(inst, domain.InstanceData{})

	got := inst.Shells().ListShellsInMemory()
	require.Len(t, got, 1)
	assert.Equal(t, shells.ShellStatusStopped, got[0].Status)
}
