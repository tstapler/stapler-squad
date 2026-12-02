package shells

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// fakeTmux records tmux subcommands and hands each attach a pipe whose writer ends the shell.
type fakeTmux struct {
	mu       sync.Mutex
	commands []string
	writers  []*os.File
	killed   map[string]bool
	attached chan struct{}
}

func newFakeTmux(t *testing.T) (*State, *fakeTmux) {
	t.Helper()
	f := &fakeTmux{attached: make(chan struct{}, 8)}
	state := &State{ptyFactory: f, cmdExec: f}
	state.Init()
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, w := range f.writers {
			_ = w.Close()
		}
	})
	return state, f
}

func (f *fakeTmux) record(cmd *exec.Cmd) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, strings.Join(cmd.Args[1:], " "))
	if f.killed == nil {
		f.killed = map[string]bool{}
	}
	switch {
	case slices.Contains(cmd.Args, "kill-session"):
		f.killed[argAfter(cmd.Args, "-t")] = true
	case slices.Contains(cmd.Args, "new-session"):
		delete(f.killed, argAfter(cmd.Args, "-s"))
	}
}

// argAfter is the argument following flag, "" when absent.
func argAfter(args []string, flag string) string {
	if at := slices.Index(args, flag); at >= 0 && at+1 < len(args) {
		return args[at+1]
	}
	return ""
}

func (f *fakeTmux) commandCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.commands)
}

func (f *fakeTmux) ran(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.commands {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func (f *fakeTmux) Run(cmd *exec.Cmd) error                      { f.record(cmd); return nil }
func (f *fakeTmux) Output(cmd *exec.Cmd) ([]byte, error)         { f.record(cmd); return []byte("0"), nil }
func (f *fakeTmux) CombinedOutput(cmd *exec.Cmd) ([]byte, error) { f.record(cmd); return nil, nil }
func (f *fakeTmux) Close()                                       {}

// Start attaches to a session; attaching to a killed one ends at once, as tmux does.
func (f *fakeTmux) Start(cmd *exec.Cmd) (*os.File, *exec.Cmd, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	f.mu.Lock()
	f.writers = append(f.writers, w)
	if f.killed[argAfter(cmd.Args, "-t")] {
		_ = w.Close()
	}
	f.mu.Unlock()
	f.attached <- struct{}{}
	return r, nil, nil
}

func (f *fakeTmux) StartWithSize(cmd *exec.Cmd, _ *pty.Winsize) (*os.File, *exec.Cmd, error) {
	return f.Start(cmd)
}

// exit waits for the next attach, writes one chunk and ends the n-th attached shell.
func (f *fakeTmux) exit(t *testing.T, n int) {
	t.Helper()
	select {
	case <-f.attached:
	case <-time.After(10 * time.Second):
		t.Fatal("shell was never attached")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	_, err := f.writers[n].WriteString("bye")
	require.NoError(t, err)
	require.NoError(t, f.writers[n].Close())
}

type statusRepo struct {
	ShellRepository
	rows     []domain.ShellData
	rowsUUID string

	fake *fakeTmux // when set, ListShellsForSession records its command count

	mu             sync.Mutex
	statuses       map[string]string
	listCalls      int
	commandsAtList int
}

func (r *statusRepo) CreateShell(context.Context, string, domain.ShellData) error { return nil }

func (r *statusRepo) ListShells(context.Context, string) ([]domain.ShellData, error) {
	return r.rows, nil
}

// ListShellsForSession serves rows only to the session with the repo's own UUID, and records how
// many tmux commands had run when it was asked.
func (r *statusRepo) ListShellsForSession(_ context.Context, _, sessionUUID string) ([]domain.ShellData, error) {
	r.mu.Lock()
	r.listCalls++
	if r.fake != nil {
		r.commandsAtList = r.fake.commandCount()
	}
	defer r.mu.Unlock()
	if sessionUUID != r.rowsUUID {
		return nil, nil
	}
	return r.rows, nil
}

func (r *statusRepo) UpdateShellStatus(ctx context.Context, id, status string, _ *int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.statuses == nil {
		r.statuses = map[string]string{}
	}
	r.statuses[id] = status
	return nil
}

func (r *statusRepo) status(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statuses[id]
}

func awaitExit(t *testing.T, view Shells, id string) {
	t.Helper()
	sh, ok := view.state.registry.Get(id)
	require.True(t, ok)
	select {
	case <-sh.watcherDone:
	case <-time.After(10 * time.Second):
		t.Fatal("exit watcher never finished")
	}
}

func TestSpawnShell_should_RecordALaterExit_When_TheRequestContextIsAlreadyCancelled(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	ctx, cancel := context.WithCancel(context.Background())
	sh, err := view.SpawnShell(ctx, SpawnShellRequest{Command: "sh"})
	require.NoError(t, err)
	cancel() // the RPC returned

	fake.exit(t, 0)
	awaitExit(t, view, sh.ID)

	assert.Equal(t, string(ShellStatusStopped), repo.status(sh.ID))
	got, _ := state.registry.Get(sh.ID)
	assert.Equal(t, ShellStatusStopped, got.Status)
}

func TestRestartShell_should_RecordALaterExit_When_TheRequestContextIsAlreadyCancelled(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	sh, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	require.NoError(t, err)
	fake.exit(t, 0)
	awaitExit(t, view, sh.ID)

	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, view.RestartShell(ctx, sh.ID))
	cancel()
	require.Equal(t, string(ShellStatusRunning), repo.status(sh.ID))
	fake.exit(t, 1)
	awaitExit(t, view, sh.ID)

	assert.Equal(t, string(ShellStatusStopped), repo.status(sh.ID))
}

func TestStopAll_should_KillEveryShellAndRefuseNewOnes_When_SessionDestroyed(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{rowsUUID: "uuid-1", rows: []domain.ShellData{
		{ID: "unreconciled", TmuxSessionName: "s_shell_unreconciled", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s", uuid: "uuid-1"})
	view.SetShellRepository(repo)
	sh, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	require.NoError(t, err)

	view.StopAll(context.Background())

	assert.True(t, fake.ran("kill-session -t "+sh.TmuxSessionName))
	assert.True(t, fake.ran("kill-session -t s_shell_unreconciled"))
	assert.Equal(t, string(ShellStatusStopped), repo.status(sh.ID))
	assert.Equal(t, string(ShellStatusStopped), repo.status("unreconciled"))
	_, err = view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	assert.ErrorIs(t, err, errSessionDestroyed)
	assert.ErrorIs(t, view.RestartShell(context.Background(), sh.ID), errSessionDestroyed)
}

// A second call, concurrent or later, has nothing left to do: it must not stop shells again or
// list the persisted rows again.
func TestStopAll_should_BeIdempotent(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{fake: fake}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	_, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	require.NoError(t, err)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			view.StopAll(context.Background())
		}()
	}
	wg.Wait()
	after := fake.commandCount()
	view.StopAll(context.Background())

	assert.Equal(t, after, fake.commandCount(), "a later call ran tmux commands")
	assert.Equal(t, 1, repo.listCalls, "the persisted rows were listed once")
}

// The persisted rows are read before anything is stopped, so a caller that deletes the session's
// row right after starting the stop (with a short wait) still has them found.
func TestStopAll_should_ListPersistedShellsBeforeStoppingAny(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{fake: fake}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	_, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	require.NoError(t, err)
	before := fake.commandCount()

	view.StopAll(context.Background())

	assert.Equal(t, before, repo.commandsAtList, "the listing came after tmux commands that stop shells")
}

// RestartShell holds spawnMu while it waits for the old watcher, and StopAll waits for spawnMu
// inside Destroy's 5s chain budget, so that wait must stay well below it.
func TestWaitForWatcher_should_GiveUpAtItsBound(t *testing.T) {
	t.Parallel()
	never := make(chan struct{})

	start := time.Now()
	waitForWatcher("sh", never, 20*time.Millisecond)

	assert.Less(t, time.Since(start), time.Second)
	assert.Less(t, restartWatcherWait, 5*time.Second, "RestartShell's wait must fit inside Destroy's 5s budget")
}

// A RestartShell can hold spawnMu for seconds. The persisted rows are read before StopAll waits
// for it, so a caller that gave up waiting and deleted the rows still has its shells stopped.
func TestStopAll_should_StopTheListedShells_When_TheRowsAreGoneByTheTimeItGetsTheLock(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{rowsUUID: "uuid-1", rows: []domain.ShellData{
		{ID: "orphan", TmuxSessionName: "s_shell_orphan", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s", uuid: "uuid-1"})
	view.SetShellRepository(repo)
	state.spawnMu.Lock() // a RestartShell in progress

	done := make(chan struct{})
	go func() {
		defer close(done)
		view.StopAll(context.Background())
	}()
	require.Eventually(t, func() bool {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		return repo.listCalls == 1
	}, 5*time.Second, time.Millisecond, "StopAll did not list the rows while waiting for the lock")
	repo.mu.Lock()
	repo.rows = nil // DeleteSession removed the rows
	repo.mu.Unlock()
	state.spawnMu.Unlock()
	<-done

	assert.True(t, fake.ran("kill-session -t s_shell_orphan"))
}

// Destroy's bounded stop must not queue behind another caller's unbounded listing.
func TestPrepareStop_should_GiveUpWaitingForAListingInFlight_When_ItsContextEnds(t *testing.T) {
	t.Parallel()
	state, _ := newFakeTmux(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	repo := &blockingListRepo{statusRepo: &statusRepo{}, release: release, started: make(chan struct{})}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	go view.PrepareStop(context.Background())
	<-repo.started

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	view.PrepareStop(ctx)

	assert.Less(t, time.Since(start), 2*time.Second)
}

// blockingListRepo's listing waits for release, as a slow database read does.
type blockingListRepo struct {
	*statusRepo
	release chan struct{}
	started chan struct{}
	once    sync.Once
}

func (r *blockingListRepo) ListShellsForSession(ctx context.Context, title, uuid string) ([]domain.ShellData, error) {
	r.once.Do(func() { close(r.started) })
	select {
	case <-r.release:
	case <-ctx.Done():
	}
	return r.statusRepo.ListShellsForSession(ctx, title, uuid)
}

// A StopAll queued behind spawnMu when the record is reopened belongs to the kill that came
// first; running it after the reopen would close the revived session's shells.
func TestStopAll_should_Skip_When_TheSessionIsReopenedWhileItWaits(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{rowsUUID: "uuid-1", rows: []domain.ShellData{
		{ID: "theirs", TmuxSessionName: "s_shell_theirs", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s", uuid: "uuid-1"})
	view.SetShellRepository(repo)
	// The hook parks StopAll right after it read the epoch, so the real reopen below commits
	// before StopAll gets the lock, whatever the scheduler does.
	atEpoch, resume := make(chan struct{}), make(chan struct{})
	state.SetHooksForTest(func() { close(atEpoch); <-resume }, nil)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		view.StopAll(context.Background())
	}()
	<-atEpoch
	view.Reopen()
	close(resume)
	<-stopped

	assert.False(t, fake.ran("kill-session -t s_shell_theirs"), "the stale stop closed a revived session's shell")
	_, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	assert.NoError(t, err, "the reopened session takes shells")
}

// The listing StopAll caches belongs to the generation it was read in: after a reopen the next
// StopAll reads the persisted rows again, even if a cached-return or UseListedForStop held the lock.
func TestStopAll_should_ListAgain_When_TheSessionWasReopenedSinceTheCachedListing(t *testing.T) {
	t.Parallel()
	state, _ := newFakeTmux(t)
	repo := &statusRepo{}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	view.UseListedForStop(context.Background(), nil, FreshGeneration)
	view.PrepareStop(context.Background())
	require.Zero(t, repo.listCalls, "the handed-over listing is used as it is")

	view.Reopen()
	view.PrepareStop(context.Background())

	assert.Equal(t, 1, repo.listCalls, "a reopen invalidates the handed-over rows")
}

// Rows read in an earlier generation are not handed over after a committed reopen.
func TestUseListedForStop_should_IgnoreRows_When_TheyWereReadBeforeAReopen(t *testing.T) {
	t.Parallel()
	state, _ := newFakeTmux(t)
	repo := &statusRepo{}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.SetShellRepository(repo)
	view.Reopen() // a committed reopen: generation 1

	view.UseListedForStop(context.Background(), nil, FreshGeneration)
	view.PrepareStop(context.Background())

	assert.Equal(t, 1, repo.listCalls, "the stale rows must not stand in for a fresh listing")
}

// A session re-created under the same title has its own shells; destroying the old one must not touch them.
func TestStopAll_should_LeaveAnotherSessionsShells_When_TheTitleIsReused(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{rowsUUID: "recreated", rows: []domain.ShellData{
		{ID: "theirs", TmuxSessionName: "s_shell_theirs", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s", uuid: "destroyed"})
	view.SetShellRepository(repo)

	view.StopAll(context.Background())

	assert.False(t, fake.ran("kill-session -t s_shell_theirs"))
	assert.Empty(t, repo.status("theirs"))
}

func TestReopen_should_AllowShellsAgain_When_ARetainedRecordIsRestarted(t *testing.T) {
	t.Parallel()
	state, _ := newFakeTmux(t)
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
	view.StopAll(context.Background())
	_, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	require.ErrorIs(t, err, errSessionDestroyed)

	view.Reopen()

	_, err = view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
	assert.NoError(t, err)
}

// The old watcher reports its EOF against whatever shell entry exists then; the restart must have
// waited for it, or it would mark the new shell stopped.
func TestRestartShell_should_FinishTheOldWatcher_Before_ReturningTheNewShell(t *testing.T) {
	t.Parallel()
	for range 50 {
		state, _ := newFakeTmux(t)
		view := state.View(fakeHost{title: "s", tmuxName: "s"})
		sh, err := view.SpawnShell(context.Background(), SpawnShellRequest{Command: "sh"})
		require.NoError(t, err)
		oldWatcher := sh.watcherDone

		require.NoError(t, view.RestartShell(context.Background(), sh.ID))

		select {
		case <-oldWatcher:
		default:
			t.Fatal("RestartShell returned while the old watcher was still running")
		}
	}
}

// Startup reconcile is called with a context that is cancelled right after; the watchers it
// starts must keep running.
func TestReconcileShells_should_KeepWatching_When_ItsContextIsCancelled(t *testing.T) {
	t.Parallel()
	state, fake := newFakeTmux(t)
	repo := &statusRepo{rowsUUID: "u", rows: []domain.ShellData{
		{ID: "alive", TmuxSessionName: "s_shell_alive", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s", uuid: "u"})
	view.SetShellRepository(repo)
	ctx, cancel := context.WithCancel(context.Background())
	view.ReconcileShells(ctx)
	cancel()

	fake.exit(t, 0)
	awaitExit(t, view, "alive")

	assert.Equal(t, string(ShellStatusStopped), repo.status("alive"))
}
