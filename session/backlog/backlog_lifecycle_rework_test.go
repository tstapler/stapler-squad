package backlog

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

const reworkSession = "rework-work-session"

// addReworkSession spawns a further work session on ffBranch at baseSHA.
func addReworkSession(t *testing.T, storage *session.Storage, itemID, repoPath, baseSHA string) {
	t.Helper()
	addWorkSession(t, storage, itemID, reworkSession, repoPath, baseSHA)
}

func addWorkSession(t *testing.T, storage *session.Storage, itemID, uuid, repoPath, baseSHA string) {
	t.Helper()
	ctx := context.Background()
	workIS, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: itemID, SessionUUID: uuid, SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	require.NoError(t, storage.SetItemSessionBaseCommit(ctx, workIS.ID, baseSHA))
	inst := newTestInstance(uuid + "-instance")
	inst.UUID = uuid
	inst.GitManager().Worktree = git.NewGitWorktreeFromStorage(repoPath, repoPath, uuid+"-instance", ffBranch, baseSHA)
	require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
}

func completeAndReopen(t *testing.T, storage *session.Storage, itemID string) {
	t.Helper()
	for _, to := range []domain.BacklogStatus{domain.BacklogStatusDone, domain.BacklogStatusInProgress} {
		_, err := storage.RawTransitionBacklogItemStatus(context.Background(), itemID, to, nil, instance.TriggeredBySystem)
		require.NoError(t, err)
	}
}

// Work that already completed the item once must not complete the reopened item.
func TestReconcileBouncingItems_should_notTransitionToDone_When_ReopenedReworkOnlyFastForwards(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	a1 := commitFile(t, repoPath, "fix.txt", "first attempt's fix")
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
	listener := NewBacklogLifecycleListener(storage)
	listener.refreshWorkSessionGitActivity(ctx)
	runGitTestCmd(t, repoPath, "checkout", "main")
	runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
	completeAndReopen(t, storage, itemID)
	addReworkSession(t, storage, itemID, repoPath, a1)
	commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "merge", "main")
	bounce(t, storage, itemID)

	listener.refreshWorkSessionGitActivity(ctx)
	listener.reconcileBouncingItems(ctx, storage.Repo)

	fetched, err := storage.GetBacklogItem(ctx, itemID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), fetched.Status)
}

// An earlier completion only discounts sessions older than it.
func TestMostRecentWorkCommitShippedToMain_should_ReturnTrue_When_ReopenedAttemptsEarlierSessionLanded(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
	completeAndReopen(t, storage, itemID)
	addWorkSession(t, storage, itemID, "second-attempt-session", repoPath, baseSHA)
	b1 := commitFile(t, repoPath, "fix.txt", "second attempt's fix")
	addReworkSession(t, storage, itemID, repoPath, b1)
	landAndFastForward(t, repoPath)

	_, shipped := NewBacklogLifecycleListener(storage).mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

	assert.True(t, shipped)
}

// landAndFastForward puts ffBranch on main without a PR, advances main, then
// fast-forwards ffBranch onto it.
func landAndFastForward(t *testing.T, repoPath string) {
	t.Helper()
	runGitTestCmd(t, repoPath, "checkout", "main")
	runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
	commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "merge", "main")
}

func TestMostRecentWorkCommitShippedToMain_should_ReturnTrue_When_EarlierSessionsCommitLanded(t *testing.T) {
	t.Parallel()
	for name, observed := range map[string]bool{
		"refresh saw the first session's commit": true,
		"rework spawned before any refresh":      false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, baseSHA := setupBounceMainRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			a1 := commitFile(t, repoPath, "fix.txt", "first session's fix")
			itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			listener := NewBacklogLifecycleListener(storage)
			if observed {
				listener.refreshWorkSessionGitActivity(ctx)
			}
			addReworkSession(t, storage, itemID, repoPath, a1)
			landAndFastForward(t, repoPath)
			listener.refreshWorkSessionGitActivity(ctx)

			_, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

			assert.True(t, shipped)
		})
	}
}

func TestMostRecentWorkCommitShippedToMain_should_ReturnFalse_When_NoSessionAuthoredAnything(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA, mainTip := fastForwardedRepo(t)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
	addReworkSession(t, storage, itemID, repoPath, mainTip)
	runGitTestCmd(t, repoPath, "checkout", "main")
	commitFile(t, repoPath, "more.txt", "yet another commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "merge", "main")
	listener := NewBacklogLifecycleListener(storage)
	listener.refreshWorkSessionGitActivity(ctx)

	_, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

	assert.False(t, shipped)
}

func TestReconcilePRPending_should_CloseAsSuperseded_When_EarlierSessionsCommitLanded(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	a1 := commitFile(t, repoPath, "fix.txt", "first session's fix")
	addOrigin(t, repoPath, "tstapler/stapler-squad")
	item, _ := supersededItem(t, storage, repoPath, baseSHA, 342)
	addReworkSession(t, storage, item.ID, repoPath, a1)
	landAndFastForward(t, repoPath)

	assert.True(t, reconcileSuperseded(t, storage, repoPath, "main"))
}

// Rows written before BaseCommitSha existed fall back to the worktree's base.
func TestMostRecentWorkCommitShippedToMain_should_ReturnTrue_When_BaseCommitShaEmptyAndOwnCommitLanded(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, _ := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	commitFile(t, repoPath, "fix.txt", "the session's own fix")
	itemID, _ := workItem(t, storage, repoPath, "", domain.BacklogStatusInProgress)
	landAndFastForward(t, repoPath)
	listener := NewBacklogLifecycleListener(storage)
	listener.refreshWorkSessionGitActivity(ctx)

	_, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

	assert.True(t, shipped)
}
