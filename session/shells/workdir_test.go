package shells

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

type pathHost struct {
	fakeHost
	activeDir, workingDir, socket string
}

func (h pathHost) ActiveDir() string        { return h.activeDir }
func (h pathHost) WorkingDir() string       { return h.workingDir }
func (h pathHost) TmuxServerSocket() string { return h.socket }

func workspaceTree(t *testing.T) (base, ws string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	ws = filepath.Join(base, "repo")
	for _, d := range []string{"repo/sub", "repo-other", "outside", "worktree/sub"} {
		require.NoError(t, os.MkdirAll(filepath.Join(base, d), 0o750))
	}
	require.NoError(t, os.WriteFile(filepath.Join(ws, "file"), nil, 0o600))
	require.NoError(t, os.Symlink(filepath.Join(base, "outside"), filepath.Join(ws, "link")))
	require.NoError(t, os.Symlink(filepath.Join(ws, "sub"), filepath.Join(ws, "inner")))
	return base, ws
}

func dirFor(t *testing.T, activeDir, workingDir, requested string) string {
	t.Helper()
	var s State
	dir, err := s.View(pathHost{activeDir: activeDir, workingDir: workingDir}).workingDirFor(requested)
	require.NoError(t, err)
	return dir
}

func TestWorkingDirFor_ShouldStayInsideTheSessionWorkspace(t *testing.T) {
	t.Parallel()
	base, ws := workspaceTree(t)

	assert.Equal(t, filepath.Join(ws, "sub"), dirFor(t, ws, "", filepath.Join(ws, "sub")))
	assert.Equal(t, ws, dirFor(t, ws, "", ""))
	assert.Equal(t, filepath.Join(ws, "sub"), dirFor(t, ws, "sub", ""), "the session's relative subdirectory")
	assert.Equal(t, filepath.Join(ws, "sub"), dirFor(t, ws, "", filepath.Join(ws, "inner")), "resolved path is used")
	for _, requested := range []string{
		filepath.Join(base, "repo-other"), ws + "/../outside", filepath.Join(ws, "link"),
		filepath.Join(ws, "missing"), filepath.Join(ws, "file"),
	} {
		assert.Equal(t, ws, dirFor(t, ws, "", requested), requested)
	}
	assert.Empty(t, dirFor(t, "", "", filepath.Join(base, "outside")), "no workspace")
}

func TestWorkingDirFor_ShouldUseTheWorktreeNotTheMainCheckout(t *testing.T) {
	t.Parallel()
	base, repo := workspaceTree(t)
	worktree := filepath.Join(base, "worktree")
	var s State
	view := s.View(pathHost{activeDir: worktree})

	for requested, want := range map[string]string{
		"": worktree, filepath.Join(worktree, "sub"): filepath.Join(worktree, "sub"), repo: worktree,
	} {
		got, err := view.workingDirFor(requested)
		require.NoError(t, err)
		assert.Equal(t, want, got, "requested %q", requested)
	}
}

// A stored directory is checked again, so a restart whose workspace is gone fails.
func TestRestartShell_ShouldCheckTheStoredWorkingDirAgain(t *testing.T) {
	t.Parallel()
	gone := filepath.Join(t.TempDir(), "gone")
	socket := "ssq-shells-restart-" + filepath.Base(t.TempDir())
	t.Cleanup(func() { _ = safeexec.CommandContext(context.Background(), "tmux", "-L", socket, "kill-server").Run() })
	var s State
	view := s.View(pathHost{activeDir: gone, socket: socket})
	view.AddShellInMemory(&Shell{ID: "a", Command: "true", WorkingDir: gone})

	err := view.RestartShell(context.Background(), "a")

	require.ErrorIs(t, err, ErrWorkspaceUnavailable)
}
