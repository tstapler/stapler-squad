package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitWorktree_Cleanup_should_RemoveRemoteWorktreeAndMergedBranch_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)

	require.NoError(t, r.gw.Cleanup())

	_, statErr := os.Stat(r.wt)
	assert.True(t, os.IsNotExist(statErr), "worktree directory must be removed on the remote host")
	assert.True(t, r.spy.ran("worktree remove"), "removal must go through the runner")
	branches, err := r.spy.CommandRunner.Run(context.Background(), r.repo, "git", "branch", "--list", r.branch)
	require.NoError(t, err)
	assert.Empty(t, strings.TrimSpace(string(branches)), "a merged session branch is deleted")
}

func TestGitWorktree_Cleanup_should_KeepUnmergedRemoteBranch_When_BranchHasCommits(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	ctx := context.Background()
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "new.txt"), []byte("work\n"), 0o644))
	for _, args := range [][]string{{"add", "new.txt"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-m", "work"}} {
		out, err := r.spy.CommandRunner.Run(ctx, r.wt, "git", args...)
		require.NoError(t, err, string(out))
	}

	require.NoError(t, r.gw.Cleanup())

	_, statErr := os.Stat(r.wt)
	assert.True(t, os.IsNotExist(statErr))
	branches, err := r.spy.CommandRunner.Run(ctx, r.repo, "git", "branch", "--list", r.branch)
	require.NoError(t, err)
	assert.Contains(t, string(branches), r.branch, "commits that exist nowhere else must survive teardown")
}
