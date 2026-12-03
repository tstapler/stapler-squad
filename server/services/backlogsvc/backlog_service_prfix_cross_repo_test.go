package backlogsvc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// A PR in another repo has no branch in this workspace to merge main into or
// push: the fix session is only told where the PR is.
func TestAutoReopenForPRFix_should_SkipBranchSync_When_PRIsInAnotherRepo(t *testing.T) {
	t.Parallel()
	originDir, repoPath := setupPRFixSyncRepo(t)
	const workBranch = "backlog/pr-fix-cross-repo"
	workWT := filepath.Join(t.TempDir(), "work-wt")
	svctest.RunGitTestCmd(t, repoPath, "worktree", "add", "-b", workBranch, workWT)
	require.NoError(t, os.WriteFile(filepath.Join(originDir, "main-fix.txt"), []byte("fix on main\n"), 0o644))
	svctest.RunGitTestCmd(t, originDir, "add", "main-fix.txt")
	svctest.RunGitTestCmd(t, originDir, "commit", "-m", "fix landed on main")

	storage, repo := createTestStorageWithRepo(t)
	creator := &mockSessionCreator{}
	svc := NewBacklogService(storage, creator, nil, nil, nil, nil)
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "cross-repo PR fix", RepoPath: repoPath, Status: string(domain.BacklogStatusPRPending),
	})
	require.NoError(t, err)
	prURL, prNumber := "https://github.com/example/upstream/pull/201", 201
	_, err = storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrURL: &prURL, PrNumber: &prNumber}, nil)
	require.NoError(t, err)
	attachPRFixWorkSession(t, storage, repo, item, "cross-repo-work-uuid", repoPath, workWT, workBranch)

	require.NoError(t, svc.AutoReopenForPRFix(ctx, item.ID, "CI failing"))

	require.Len(t, creator.calls, 1)
	assert.Contains(t, creator.calls[0].prompt, "The PR is in example/upstream, not this workspace's repository.")
	assert.NotContains(t, creator.calls[0].prompt, "[Branch sync]")
	_, refErr := exec.Command("git", "-C", originDir, "rev-parse", "--verify", "refs/heads/"+workBranch).CombinedOutput() //nolint:norawexec // test assertion
	assert.Error(t, refErr, "nothing may be pushed to the workspace origin")
}
