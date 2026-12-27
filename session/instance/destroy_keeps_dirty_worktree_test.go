package instance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/gitwt"
)

// startedWorktreeInstance returns a started Instance backed by a real, clean git worktree.
func startedWorktreeInstance(t *testing.T, name string) *Instance {
	t.Helper()
	repoPath := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, repoPath)

	wt, _, err := git.NewGitWorktree(repoPath, name)
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	t.Cleanup(func() { _ = wt.Cleanup() })

	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       name,
			Status:      domain.Active,
			IsWorktree:  true,
			Permissions: domain.GetManagedPermissions(),
		})
		built.gitManager = gitwt.Manager{Worktree: wt}
		return built
	}()
	inst.started().Store(true)
	return inst
}

// dirtyWorktree leaves an untracked file in inst's worktree and returns its path.
func dirtyWorktree(t *testing.T, inst *Instance) string {
	t.Helper()
	precious := filepath.Join(inst.GitManager().GetWorktreePath(), "precious.txt")
	require.NoError(t, os.WriteFile(precious, []byte("uncommitted work"), 0o644))
	return precious
}

func TestCheckWorktreeRemovable(t *testing.T) {
	t.Parallel()

	t.Run("clean worktree is removable", func(t *testing.T) {
		t.Parallel()
		inst := startedWorktreeInstance(t, "check-clean")
		assert.NoError(t, inst.CheckWorktreeRemovable())
	})

	t.Run("untracked file blocks removal", func(t *testing.T) {
		t.Parallel()
		inst := startedWorktreeInstance(t, "check-dirty")
		dirtyWorktree(t, inst)
		assert.ErrorIs(t, inst.CheckWorktreeRemovable(), ErrWorktreeDirty)
	})

	t.Run("unreadable dirty state fails closed", func(t *testing.T) {
		t.Parallel()
		inst, _ := brokenWorktreeInstance(t)
		assert.ErrorIs(t, inst.CheckWorktreeRemovable(), ErrDirtyStateUnknown)
	})

	t.Run("worktree gone from disk is removable", func(t *testing.T) {
		t.Parallel()
		inst := func() *Instance {
			built := NewWithData(fields.Data{IsWorktree: true})
			built.gitManager = gitwt.Manager{Worktree: git.NewGitWorktreeFromStorage(t.TempDir(), filepath.Join(t.TempDir(), "gone"), "s", "b", "")}
			return built
		}()
		assert.NoError(t, inst.CheckWorktreeRemovable())
	})

	t.Run("session without a worktree is removable", func(t *testing.T) {
		t.Parallel()
		inst := NewWithData(fields.Data{IsWorktree: true})
		assert.NoError(t, inst.CheckWorktreeRemovable())
	})
}

func TestDestroy_should_KeepDirtyWorktree_When_NotForced(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "destroy-dirty")
	precious := dirtyWorktree(t, inst)

	err := inst.Destroy()

	require.ErrorIs(t, err, ErrWorktreeDirty)
	assert.FileExists(t, precious)
}

func TestForceDestroy_should_RemoveDirtyWorktree(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "destroy-force")
	precious := dirtyWorktree(t, inst)

	require.NoError(t, inst.ForceDestroy())

	assert.NoFileExists(t, precious)
	assert.NoDirExists(t, inst.GitManager().GetWorktreePath())
}

func TestDestroy_should_RemoveCleanWorktree(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "destroy-clean")

	require.NoError(t, inst.Destroy())

	assert.NoDirExists(t, inst.GitManager().GetWorktreePath())
}

// A failed restore must leave the worktree alone even when it is clean: it predates the
// attempt, and a transient failure (e.g. tmux killed at startup) is not a reason to delete it.
func TestCleanupAfterFailedStart_should_KeepWorktree_When_Restoring(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "restore-failed")

	require.NoError(t, inst.cleanupAfterFailedStart(false))

	assert.DirExists(t, inst.GitManager().GetWorktreePath())
}

func TestCleanupAfterFailedStart_should_RemoveCleanWorktree_When_FirstTimeSetup(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "setup-failed")

	require.NoError(t, inst.cleanupAfterFailedStart(true))

	assert.NoDirExists(t, inst.GitManager().GetWorktreePath())
}

// unpushedSubmoduleGitDir plants, in inst's worktree admin dir, the git dir a removed
// submodule leaves behind, holding a commit that is on no remote.
func unpushedSubmoduleGitDir(t *testing.T, inst *Instance) string {
	t.Helper()
	redirect, err := os.ReadFile(filepath.Join(inst.GitManager().GetWorktreePath(), ".git"))
	require.NoError(t, err)
	adminDir := strings.TrimSpace(strings.TrimPrefix(string(redirect), "gitdir: "))
	source := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, source)
	module := filepath.Join(adminDir, "modules", "lib")
	require.NoError(t, os.MkdirAll(filepath.Dir(module), 0o750))
	require.NoError(t, os.Rename(filepath.Join(source, ".git"), module))
	return module
}

func TestRemoval_should_KeepCleanWorktree_When_RemovedSubmoduleHoldsUnpushedCommit(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(*Instance) error{
		"destroy": (*Instance).Destroy,
		"pause":   (*Instance).Pause,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := startedWorktreeInstance(t, "submodule-"+name)
			inst.Permissions.CanPause = true
			module := unpushedSubmoduleGitDir(t, inst)

			err := remove(inst)

			require.ErrorContains(t, err, "submodule git dir lib")
			assert.DirExists(t, module)
		})
	}
}
