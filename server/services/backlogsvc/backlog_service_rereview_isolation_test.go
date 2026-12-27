package backlogsvc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Runs two items' re-reviews through a real Pool, whose per-key session reuse
// is what would otherwise join their conversations.
func TestTriggerReReview_should_NotShareAConversation_Across_Items(t *testing.T) {
	t.Parallel()
	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	runner := headless.NewFakeRunner(
		`{"type":"result","session_id":"conv-a","result":"{}"}`,
		`{"type":"result","session_id":"conv-b","result":"{}"}`,
	)
	svc.SetHeadlessPool(headless.NewPoolWithRunner(headless.PoolConfig{}, runner))
	svc.SetCapabilityCheck(headless.NewPassedCapabilitySelfCheckForTesting())

	for range 2 {
		itemID := setupItemWithWorkDiff(t, storage, repo)
		_, err := svc.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: itemID}))
		require.NoError(t, err)
	}

	require.Equal(t, 2, runner.CallCount())
	assert.NotContains(t, runner.ArgsForCall(1), "--resume", "second item resumed the first item's conversation")
}

// setupItemWithWorkDiff returns an item in review whose work session has a
// committed diff, which is what routes a re-review down the no-WorkDir path.
func setupItemWithWorkDiff(t *testing.T, storage *session.Storage, repo *session.EntRepository) string {
	t.Helper()
	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)
	svctest.RunGitTestCmd(t, repoDir, "branch", "-M", "main")
	base := strings.TrimSpace(svctest.RunGitTestCmd(t, repoDir, "rev-parse", "HEAD"))

	branch := "backlog/isolation"
	worktreeDir := t.TempDir()
	svctest.RunGitTestCmd(t, repoDir, "worktree", "add", "-b", branch, worktreeDir, "main")
	require.NoError(t, os.WriteFile(filepath.Join(worktreeDir, "feature.txt"), []byte("work\n"), 0o644))
	svctest.RunGitTestCmd(t, worktreeDir, "add", "feature.txt")
	svctest.RunGitTestCmd(t, worktreeDir, "commit", "-m", "feature")

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "isolation item", RepoPath: repoDir, Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)
	itemID := item.ID
	uuid := "work-" + itemID
	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: itemID, SessionUUID: uuid, SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, repo.Create(t.Context(), domain.InstanceData{
		Title: uuid, UUID: uuid, Path: worktreeDir, WorkingDir: worktreeDir, Branch: branch,
		Status: domain.Paused, Program: "claude", CreatedAt: now, UpdatedAt: now,
		Worktree: domain.GitWorktreeData{
			RepoPath: repoDir, WorktreePath: worktreeDir, SessionName: uuid,
			BranchName: branch, BaseCommitSHA: base,
		},
	}))
	return itemID
}
