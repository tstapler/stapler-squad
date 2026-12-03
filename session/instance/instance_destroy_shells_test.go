package instance

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/shells"
)

func TestDestroy_should_StopTheSessionsShells(t *testing.T) {
	t.Parallel()
	for name, started := range map[string]bool{"started": true, "never started": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "destroy-shells"})
			inst.started().Store(started)
			inst.Shells().AddShellInMemory(&shells.Shell{ID: "a", Status: shells.ShellStatusRunning})
			// AddShellInMemory stores the shell as given, with no tmux handle to close.

			require.NoError(t, inst.Destroy())

			got := inst.Shells().ListShellsInMemory()
			require.Len(t, got, 1)
			assert.Equal(t, shells.ShellStatusStopped, got[0].Status)
		})
	}
}

// recordingShellRepo records when the persisted shells are listed, and can hold the call.
type recordingShellRepo struct {
	shells.ShellRepository
	log  *callLog
	hold chan struct{}
}

func (r recordingShellRepo) ListShellsForSession(ctx context.Context, _, _ string) ([]domain.ShellData, error) {
	r.log.add("shells.list")
	if r.hold != nil {
		select {
		case <-r.hold:
		case <-ctx.Done():
		}
	}
	return nil, nil
}

// closeRecordingPM is a process manager with a live pane that records the agent's kill.
type closeRecordingPM struct {
	proccontract.ProcessManager
	log *callLog
}

func (p closeRecordingPM) HasSession() bool { return true }
func (p closeRecordingPM) Close() error     { p.log.add("pm.Close"); return nil }

// Shells sit in the worktree that Destroy removes, but a record kept for a dirty worktree keeps
// them: they stop after the agent's kill, not before it.
func TestDestroy_should_StopShellsAfterKillingTheAgent(t *testing.T) {
	t.Parallel()
	log := &callLog{}
	inst := func() *Instance {
		built := NewWithData(fields.Data{Title: "destroy-order"})
		built.processManager = closeRecordingPM{log: log}
		return built
	}()
	inst.started().Store(true)
	inst.Shells().SetShellRepository(recordingShellRepo{log: log})

	require.NoError(t, inst.Destroy())

	assert.Equal(t, []string{"pm.Close", "shells.list"}, log.all())
}

// A shell that will not stop must not eat the whole destroy budget, on either path.
func TestDestroy_should_NotWaitForeverOnShells(t *testing.T) {
	t.Parallel()
	for name, started := range map[string]bool{"started": true, "never started": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hold := make(chan struct{})
			t.Cleanup(func() { close(hold) })
			inst := func() *Instance {
				built := NewWithData(fields.Data{Title: "destroy-bounded"})
				built.shellStopTimeout = 50 * time.Millisecond
				built.processManager = closeRecordingPM{log: &callLog{}}
				return built
			}()
			inst.started().Store(started)
			inst.Shells().SetShellRepository(recordingShellRepo{log: &callLog{}, hold: hold})

			done := make(chan error, 1)
			go func() { done <- inst.Destroy() }()

			select {
			case err := <-done:
				assert.NoError(t, err)
			case <-time.After(3 * time.Second):
				t.Fatal("Destroy waited on a shell that never stopped")
			}
		})
	}
}

// Kill keeps the record, and an explicit restart must work again.
func TestReopenAfterKill_should_UndoDestroysRefusals(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "reopen"})
	inst.started().Store(true)
	require.NoError(t, inst.Destroy())
	require.False(t, piHost{inst}.MayRun(), "a destroyed session may not run")

	inst.ReopenAfterKill()

	assert.True(t, piHost{inst}.MayRun())
}

// The refusals come back when the restart or resume that reopened them fails.
func TestReopenAfterKill_should_PutTheRefusalsBack_When_TheRestartFails(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "reopen-undo"})
	inst.started().Store(true)
	require.NoError(t, inst.Destroy())

	undo := inst.ReopenAfterKill()
	require.True(t, piHost{inst}.MayRun())
	undo()

	assert.False(t, piHost{inst}.MayRun())
	assert.False(t, inst.piSaves.begin(), "no pi save may start for a destroyed session")
}

// A restart that fails after its new pane came up leaves a usable session: marking it destroyed
// would leave a live pane behind an instance that refuses its shells and pi status.
func TestReopenAfterKill_should_KeepTheReopening_When_ARestartLeftALivePane(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{Title: "reopen-live-pane"})
		built.processManager = pm
		return built
	}()
	inst.started().Store(true)
	require.NoError(t, inst.Destroy())
	undo := inst.ReopenAfterKill()
	pm.attached, pm.alive = true, true
	require.True(t, inst.Terminal().TmuxAlive())

	undo()

	assert.False(t, inst.IsDestroyed(), "a live pane keeps its instance usable")
	assert.True(t, piHost{inst}.MayRun())
}

// An archived session is deliberately retired; reopening is for a record that was only killed.
func TestReopenAfterKill_should_RefuseAnArchivedSession(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "reopen-archived"})
	inst.started().Store(true)
	require.NoError(t, inst.Destroy())
	inst.SetArchivedAt(ptrTime(time.Now()))

	inst.ReopenAfterKill()

	assert.False(t, piHost{inst}.MayRun())
	assert.True(t, inst.IsDestroyed())
}

// A Destroy that is still running must not be undone by a concurrent reopen.
func TestReopenAfterKill_should_RefuseWhileADestroyIsRunning(t *testing.T) {
	t.Parallel()
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	inst := func() *Instance {
		built := NewWithData(fields.Data{Title: "reopen-racing"})
		built.shellStopTimeout = 5 * time.Second
		return built
	}()
	inst.Shells().SetShellRepository(recordingShellRepo{log: &callLog{}, hold: hold})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = inst.Destroy()
	}()
	require.Eventually(t, inst.IsDestroyed, 5*time.Second, time.Millisecond)

	inst.ReopenAfterKill()

	assert.True(t, inst.IsDestroyed(), "the destroy is still in flight")
}

// The caller deletes the session's row as soon as StopShellsWithin returns, and persisted shells
// are found through that row, so the listing is waited for even when it outlasts the bound.
func TestStopShellsWithin_should_WaitForTheListing_When_ItOutlastsTheBound(t *testing.T) {
	t.Parallel()
	hold := make(chan struct{})
	log := &callLog{}
	inst := NewWithData(fields.Data{Title: "list-slow"})
	inst.Shells().SetShellRepository(recordingShellRepo{log: log, hold: hold})
	time.AfterFunc(200*time.Millisecond, func() { close(hold) })

	inst.StopShellsWithin(20 * time.Millisecond)

	assert.Contains(t, log.all(), "shells.list")
	select {
	case <-hold:
	default:
		t.Fatal("StopShellsWithin returned before the listing finished")
	}
}

// A record Kill kept is revived by RecoverFromStopped (wake revive, the driver, HotRestoreIfLive)
// and by the resume entry points; each reopens what Destroy refused, or the revived session has
// no controller, pi status source or shells.
func TestRevival_should_ReopenAKilledRecord(t *testing.T) {
	t.Parallel()
	for name, tc := range revivalPaths() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, _ := killedInstance(t, name, tc.status)

			tc.revive(inst)

			assert.False(t, inst.IsDestroyed(), "the revived record still refuses its controller, pi status and shells")
		})
	}
}

// A session being deleted is killed too, but a stale holder reviving it between Destroy and the
// row delete must not bring it back: nothing would destroy it again.
func TestRevival_should_StayRefused_When_TheRecordIsBeingDeleted(t *testing.T) {
	t.Parallel()
	for name, tc := range revivalPaths() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, pm := killedInstance(t, name, tc.status)
			inst.MarkDeleted()
			inst.started().Store(false) // so a revival that slipped through would really start a pane
			before := inst.GetLifecycleStatus()

			tc.revive(inst)
			// What every caller of RecoverFromStopped does next.
			startErr := inst.Start(false)

			assert.True(t, inst.IsDestroyed())
			assert.False(t, piHost{inst}.MayRun())
			assert.Equal(t, before, inst.GetLifecycleStatus(), "a deleted record's status must not move")
			assert.Zero(t, pm.starts.Load(), "no pane may be started for a record being deleted")
			assert.ErrorIs(t, startErr, ErrSessionDeleted)
		})
	}
}

type revivalPath struct {
	status domain.Status
	revive func(*Instance)
}

func revivalPaths() map[string]revivalPath {
	return map[string]revivalPath{
		"RecoverFromStopped": {domain.Stopped, func(i *Instance) { i.RecoverFromStopped() }},
		"ResumeFromCrash":    {domain.Crashed, func(i *Instance) { _ = i.ResumeFromCrash(context.Background()) }},
		"ResumeFromHibernation": {domain.Hibernated, func(i *Instance) {
			_ = i.ResumeFromHibernation(context.Background())
		}},
		"Restart": {domain.Active, func(i *Instance) { _ = i.Restart(false, "") }},
	}
}

func killedInstance(t *testing.T, name string, status domain.Status) (*Instance, *startPathProcessManager) {
	t.Helper()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:  "revive-" + name,
			Status: status,
			Path:   t.TempDir(),
		})
		built.processManager = pm
		return built
	}()
	inst.started().Store(true)
	FinishInstanceConstruction(inst)
	require.NoError(t, inst.Destroy())
	require.True(t, inst.IsDestroyed())
	return inst, pm
}

// An archived record was retired on purpose; reviving machinery must not undo Destroy's refusals.
func TestRecoverFromStopped_should_NotReopenAnArchivedRecord(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "revive-archived", Status: domain.Stopped})
	inst.started().Store(true)
	FinishInstanceConstruction(inst)
	require.NoError(t, inst.Destroy())
	inst.SetArchivedAt(ptrTime(time.Now()))

	inst.RecoverFromStopped()

	assert.True(t, inst.IsDestroyed())
}

// A Restart that is rejected (a deliberately stopped record is no restart target) must not have
// reopened anything on its way to the rejection.
func TestRestart_should_NotReopenAKilledRecord_When_ItIsRejected(t *testing.T) {
	t.Parallel()
	inst, _ := killedInstance(t, "restart-rejected", domain.Stopped)
	inst.started().Store(false)

	err := inst.Restart(false, "")

	require.ErrorIs(t, err, ErrCannotRestart)
	assert.True(t, inst.IsDestroyed())
}

// The mark is cleared when the delete fails and the row stays: the record can then be reopened.
func TestClearDeleted_should_AllowAReopen_When_TheDeleteFailed(t *testing.T) {
	t.Parallel()
	inst, _ := killedInstance(t, "delete-failed", domain.Stopped)
	inst.MarkDeleted()
	inst.ReopenAfterKill()
	require.True(t, inst.IsDestroyed())

	inst.ClearDeleted()
	inst.ReopenAfterKill()

	assert.False(t, inst.IsDestroyed())
}

// The race the split reopen had: a delete that lands after the reopen began (it holds the shells'
// lock) but before it commits must win, leaving the record destroyed and refusing shells. The hook
// runs between taking the lock and the commit, so the ordering does not depend on scheduling.
func TestReopenAfterKill_should_LoseToADeleteThatLandsFirst(t *testing.T) {
	t.Parallel()
	inst, _ := killedInstance(t, "reopen-vs-delete", domain.Stopped)
	inst.shellState.SetHooksForTest(nil, inst.MarkDeleted)

	inst.ReopenAfterKill()

	assert.True(t, inst.IsDestroyed())
	_, err := inst.Shells().SpawnShell(context.Background(), shells.SpawnShellRequest{Command: "sh"})
	assert.Error(t, err, "a deleted record must refuse shells")
}

// A client reconnecting after the delete killed the pane must not make the backend recreate it:
// RestoreProcess is a pane start that bypasses Start, so it refuses a destroyed or deleted record.
func TestRestoreProcess_should_Refuse_When_TheRecordIsDestroyedOrDeleted(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*Instance){
		"destroyed": func(*Instance) {},
		"deleted":   func(i *Instance) { i.MarkDeleted() },
	}
	for name, mark := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, pm := killedInstance(t, "restore-"+name, domain.Stopped)
			mark(inst)

			err := inst.RestoreProcess(t.TempDir())

			require.ErrorIs(t, err, ErrSessionDeleted)
			assert.False(t, pm.ptyAttached, "the backend must not be asked to restore a pane")
		})
	}
}

func TestRestoreProcess_should_Restore_When_TheRecordIsLive(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:  "restore-live",
			Status: domain.Active,
			Path:   t.TempDir(),
		})
		built.processManager = pm
		return built
	}()
	FinishInstanceConstruction(inst)

	require.NoError(t, inst.RestoreProcess(t.TempDir()))

	assert.True(t, pm.ptyAttached)
}

// A paused record's resume starts a pane without going through Start, so it checks the mark itself.
func TestResume_should_Refuse_When_TheRecordIsBeingDeleted(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "resume-deleted",
			Status:      domain.Paused,
			Path:        t.TempDir(),
			Permissions: domain.GetManagedPermissions(),
		})
		built.processManager = pm
		return built
	}()
	FinishInstanceConstruction(inst)
	require.True(t, inst.Permissions.CanResume, "test setup: the record must pass the permission check")
	inst.MarkDeleted()

	err := inst.Resume()

	require.ErrorIs(t, err, ErrSessionDeleted)
	assert.Zero(t, pm.starts.Load(), "no pane may be started for a record being deleted")
	assert.Equal(t, domain.Paused, inst.Snapshot().Status)
}
