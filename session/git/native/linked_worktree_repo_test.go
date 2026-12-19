package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A repo path that is itself a linked worktree has a `.git` file, not a directory. git puts the
// admin dir of a worktree added from it in the common dir (the main repo's .git/worktrees).

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	require.NoError(t, err)
	return r
}

func TestResolveCommonDir_should_MatchGitCLI_ForMainAndLinkedWorktrees(t *testing.T) {
	t.Parallel()
	fx := WorktreeAdminFixture(t, "feature-x")

	for name, repo := range map[string]string{"main": fx.RepoPath, "linked": fx.WorktreePath} {
		got, err := ResolveCommonDir(repo)
		require.NoError(t, err, name)
		want := strings.TrimSpace(runGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
		assert.Equal(t, realPath(t, want), realPath(t, got), name)
	}
}

func TestResolveCommonDir_should_FallBackToDotGit_When_PathIsNotARepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := ResolveCommonDir(dir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, ".git"), got, "keeps the old behaviour for a path with no .git")
}

func TestSetupNewWorktree_should_AddFromALinkedWorktree_And_GitCLIAgrees(t *testing.T) {
	t.Parallel()
	fx := WorktreeAdminFixture(t, "feature-x")
	newPath := filepath.Join(t.TempDir(), "feature-y")

	_, err := SetupNewWorktree(SetupParams{RepoPath: fx.WorktreePath, WorktreePath: newPath, BranchName: "feature-y"})
	require.NoError(t, err)

	adminDir := filepath.Join(fx.RepoPath, ".git", "worktrees", "feature-y")
	_, statErr := os.Stat(adminDir)
	assert.NoError(t, statErr, "the admin dir lives in the main repo's common dir")
	_, statErr = os.Stat(filepath.Join(fx.WorktreePath, ".git", "worktrees"))
	assert.Error(t, statErr, "nothing is created under the linked worktree's .git file")

	list := runGit(t, fx.RepoPath, "worktree", "list", "--porcelain")
	assert.Contains(t, list, "feature-y", "git lists the new worktree")
	assert.Equal(t, "feature-y", strings.TrimSpace(runGit(t, newPath, "rev-parse", "--abbrev-ref", "HEAD")))
	assert.Empty(t, strings.TrimSpace(runGit(t, newPath, "status", "--porcelain")), "git sees a clean, valid worktree")
	assert.Equal(t, realPath(t, filepath.Join(fx.RepoPath, ".git")),
		realPath(t, strings.TrimSpace(runGit(t, newPath, "rev-parse", "--path-format=absolute", "--git-common-dir"))))
}

func TestAllocateAdminDirName_should_PickTheSameDirGitWould_When_RepoIsALinkedWorktree(t *testing.T) {
	t.Parallel()
	fx := WorktreeAdminFixture(t, "feature-x")
	gitPath := filepath.Join(t.TempDir(), "other")
	runGit(t, fx.WorktreePath, "worktree", "add", "-b", "via-git", gitPath)
	want := filepath.Join(fx.RepoPath, ".git", "worktrees", "other")
	_, err := os.Stat(want)
	require.NoError(t, err, "git itself used the common dir")

	got, err := AllocateAdminDirName(fx.WorktreePath, "other")
	require.NoError(t, err)

	assert.Equal(t, realPath(t, filepath.Join(fx.RepoPath, ".git", "worktrees"))+"/other1", realPath(t, filepath.Dir(got))+"/"+filepath.Base(got),
		"the name collides with git's own admin dir, so it takes git's numeric suffix")
}

func TestListRemoveAndPrune_should_UseTheCommonDir_When_RepoIsALinkedWorktree(t *testing.T) {
	t.Parallel()
	fx := WorktreeAdminFixture(t, "feature-x")
	newPath := filepath.Join(t.TempDir(), "feature-y")
	_, err := SetupNewWorktree(SetupParams{RepoPath: fx.WorktreePath, WorktreePath: newPath, BranchName: "feature-y"})
	require.NoError(t, err)

	fromLinked, err := ListWorktrees(fx.WorktreePath)
	require.NoError(t, err)
	fromMain, err := ListWorktrees(fx.RepoPath)
	require.NoError(t, err)
	assert.Equal(t, fromMain, fromLinked, "both paths see the same worktrees")
	assert.Len(t, fromLinked, 2)

	// Prune: deleting the directory out from under git makes the entry prunable from either path.
	require.NoError(t, os.RemoveAll(newPath))
	require.NoError(t, PruneWorktrees(fx.WorktreePath))
	_, statErr := os.Stat(filepath.Join(fx.RepoPath, ".git", "worktrees", "feature-y"))
	assert.True(t, os.IsNotExist(statErr), "prune from a linked worktree removed the common-dir admin dir")

	// Remove: a second worktree removed through the linked path.
	second := filepath.Join(t.TempDir(), "feature-z")
	_, err = SetupNewWorktree(SetupParams{RepoPath: fx.WorktreePath, WorktreePath: second, BranchName: "feature-z"})
	require.NoError(t, err)
	require.NoError(t, RemoveWorktree(fx.WorktreePath, second))
	_, statErr = os.Stat(filepath.Join(fx.RepoPath, ".git", "worktrees", "feature-z"))
	assert.True(t, os.IsNotExist(statErr))
	assert.NotContains(t, runGit(t, fx.RepoPath, "worktree", "list", "--porcelain"), "feature-z")
}
