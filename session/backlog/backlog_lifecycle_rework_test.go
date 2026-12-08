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

// addReworkSession spawns a second work session on ffBranch at baseSHA.
func addReworkSession(t *testing.T, storage *session.Storage, itemID, repoPath, baseSHA string) {
	t.Helper()
	ctx := context.Background()
	workIS, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: itemID, SessionUUID: reworkSession, SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	require.NoError(t, storage.SetItemSessionBaseCommit(ctx, workIS.ID, baseSHA))
	inst := newTestInstance("rework-instance")
	inst.UUID = reworkSession
	inst.GitManager().Worktree = git.NewGitWorktreeFromStorage(repoPath, repoPath, "rework-instance", ffBranch, baseSHA)
	require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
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
