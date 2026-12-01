package shells

import (
	"context"
	"os"
	"os/exec"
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

func (f *fakeTmux) Start(*exec.Cmd) (*os.File, *exec.Cmd, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	f.mu.Lock()
	f.writers = append(f.writers, w)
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
	rows []domain.ShellData

	mu       sync.Mutex
	statuses map[string]string
}

func (r *statusRepo) CreateShell(context.Context, string, domain.ShellData) error { return nil }

func (r *statusRepo) ListShells(context.Context, string) ([]domain.ShellData, error) {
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
	repo := &statusRepo{rows: []domain.ShellData{
		{ID: "unreconciled", TmuxSessionName: "s_shell_unreconciled", Status: string(ShellStatusRunning)},
	}}
	view := state.View(fakeHost{title: "s", tmuxName: "s"})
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
