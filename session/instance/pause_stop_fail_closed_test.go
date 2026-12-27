package instance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/gitwt"
)

// brokenWorktreeInstance returns a started worktree Instance whose worktree
// directory exists but is not a git checkout, so the dirty check errors.
func brokenWorktreeInstance(t *testing.T) (*Instance, string) {
	t.Helper()
	wtDir := t.TempDir()
	precious := filepath.Join(wtDir, "precious.txt")
	require.NoError(t, os.WriteFile(precious, []byte("uncommitted work"), 0o644))

	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "dirty-check-fails",
			Status:      domain.Active,
			IsWorktree:  true,
			Permissions: domain.GetManagedPermissions(),
		})
		built.gitManager = gitwt.Manager{
			Worktree: git.NewGitWorktreeFromStorage(t.TempDir(), wtDir, "dirty-check-fails", "branch", ""),
		}
		return built
	}()
	inst.started().Store(true)
	return inst, precious
}

func TestPause_should_FailClosedAndKeepWorktree_When_DirtyCheckErrors(t *testing.T) {
	t.Parallel()
	inst, precious := brokenWorktreeInstance(t)

	err := inst.Pause()

	require.ErrorIs(t, err, ErrDirtyStateUnknown)
	assert.FileExists(t, precious)
	assert.Equal(t, domain.Active, inst.Status, "status must not advance when pause was refused")
}

func TestStopByUser_should_FailClosedAndKeepWorktree_When_DirtyCheckErrors(t *testing.T) {
	t.Parallel()
	inst, precious := brokenWorktreeInstance(t)

	err := inst.StopByUser()

	require.ErrorIs(t, err, ErrDirtyStateUnknown)
	assert.FileExists(t, precious)
	assert.Equal(t, domain.Active, inst.Status, "status must not advance when stop was refused")
}

// An untracked file must be reported as work to commit and must survive
// worktree removal on the branch (go-git's hard reset would have deleted it).
func TestWorktreeNeedsCommit_should_PreserveUntrackedFile_When_WorktreeRemoved(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, repoPath)

	wt, branch, err := git.NewGitWorktree(repoPath, "untracked-survives")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	t.Cleanup(func() { _ = wt.Cleanup() })

	inst := func() *Instance {
		built := NewWithData(fields.Data{IsWorktree: true})
		built.gitManager = gitwt.Manager{Worktree: wt}
		return built
	}()
	require.NoError(t, os.WriteFile(filepath.Join(wt.GetWorktreePath(), "untracked.txt"), []byte("keep me"), 0o644))

	needs, err := inst.worktreeNeedsCommit()
	require.NoError(t, err)
	require.True(t, needs, "untracked file must count as uncommitted work")

	require.NoError(t, inst.GitManager().CommitChanges("save"))
	require.NoError(t, inst.GitManager().Remove())

	repo, err := git.OpenRepo(repoPath)
	require.NoError(t, err)
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	require.NoError(t, err)
	commit, err := repo.CommitObject(ref.Hash())
	require.NoError(t, err)
	f, err := commit.File("untracked.txt")
	require.NoError(t, err)
	content, err := f.Contents()
	require.NoError(t, err)
	assert.Equal(t, "keep me", content)
}

func TestWorktreeNeedsCommit_should_BeFalse_When_WorktreeDirMissing(t *testing.T) {
	t.Parallel()
	inst := func() *Instance {
		built := NewWithData(fields.Data{IsWorktree: true})
		built.gitManager = gitwt.Manager{Worktree: git.NewGitWorktreeFromStorage(t.TempDir(), filepath.Join(t.TempDir(), "gone"), "s", "b", "")}
		return built
	}()

	needs, err := inst.worktreeNeedsCommit()

	require.NoError(t, err)
	assert.False(t, needs)
}

// A stale cached "clean" must not make CommitChanges skip the commit that the
// uncached check just called for.
func TestWorktreeNeedsCommit_should_ReachCommit_When_DirtyCacheIsStaleClean(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, repoPath)
	wt, branch, err := git.NewGitWorktree(repoPath, "stale-clean")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	t.Cleanup(func() { _ = wt.Cleanup() })
	inst := func() *Instance {
		built := NewWithData(fields.Data{IsWorktree: true})
		built.gitManager = gitwt.Manager{Worktree: wt}
		return built
	}()

	dirty, err := inst.GitManager().IsDirty() // primes the clean cache
	require.NoError(t, err)
	require.False(t, dirty)
	require.NoError(t, os.WriteFile(filepath.Join(wt.GetWorktreePath(), "late.txt"), []byte("late"), 0o644))

	needs, err := inst.worktreeNeedsCommit()
	require.NoError(t, err)
	require.True(t, needs)
	require.NoError(t, inst.GitManager().CommitChanges("save"))

	repo, err := git.OpenRepo(repoPath)
	require.NoError(t, err)
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	require.NoError(t, err)
	commit, err := repo.CommitObject(ref.Hash())
	require.NoError(t, err)
	_, err = commit.File("late.txt")
	require.NoError(t, err, "late.txt must be committed despite the stale clean cache")
}

func TestCommitBeforeRemove_should_FailClosed_When_DirtyCheckErrors(t *testing.T) {
	t.Parallel()
	inst, precious := brokenWorktreeInstance(t)

	err := inst.commitBeforeRemove("msg")

	require.ErrorIs(t, err, ErrDirtyStateUnknown)
	assert.FileExists(t, precious)
}

func TestForceStopByUser_should_StopAndKeepWorktree_When_DirtyCheckErrors(t *testing.T) {
	t.Parallel()
	inst, precious := brokenWorktreeInstance(t)
	pm := &fakeStopByUserProcessManager{hasSession: true}
	inst.processManager = pm

	err := inst.ForceStopByUser()

	require.NoError(t, err)
	assert.Equal(t, domain.Stopped, inst.Status)
	assert.FileExists(t, precious, "force stop must never delete the worktree contents")
	assert.True(t, pm.closeCalled, "force stop must still kill the tmux session")
}

func TestForceStopByUser_should_StillRefuse_When_TransitionIllegal(t *testing.T) {
	t.Parallel()
	inst, precious := brokenWorktreeInstance(t)
	inst.Status = domain.Restoring
	pm := &fakeStopByUserProcessManager{hasSession: true}
	inst.processManager = pm

	err := inst.ForceStopByUser()

	var transErr domain.ErrInvalidTransition
	require.ErrorAs(t, err, &transErr)
	assert.False(t, pm.closeCalled)
	assert.FileExists(t, precious)
}

// A known-dirty tree must still be committed by a forced stop: force only
// bypasses the unknown-state case.
func TestForceStopByUser_should_CommitDirtyTree_When_DirtyStateIsKnown(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, repoPath)
	wt, branch, err := git.NewGitWorktree(repoPath, "force-known-dirty")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	t.Cleanup(func() { _ = wt.Cleanup() })
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "force-known-dirty",
			Status:      domain.Active,
			IsWorktree:  true,
			Permissions: domain.GetManagedPermissions(),
		})
		built.gitManager = gitwt.Manager{Worktree: wt}
		return built
	}()
	inst.started().Store(true)
	inst.processManager = &fakeStopByUserProcessManager{hasSession: true}
	require.NoError(t, os.WriteFile(filepath.Join(wt.GetWorktreePath(), "work.txt"), []byte("w"), 0o644))

	require.NoError(t, inst.ForceStopByUser())

	assert.Equal(t, domain.Stopped, inst.Status)
	repo, err := git.OpenRepo(repoPath)
	require.NoError(t, err)
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	require.NoError(t, err)
	commit, err := repo.CommitObject(ref.Hash())
	require.NoError(t, err)
	_, err = commit.File("work.txt")
	require.NoError(t, err, "known-dirty work must be committed, not skipped")
}
