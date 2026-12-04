package backlog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

const (
	ffSession = "bug047-work-session" // shared with attachWorktree
	ffBranch  = "backlog/fast-forwarded"
)

// fastForwardedRepo reproduces the live shape: a work branch spawned at base,
// main advancing by someone else's commit, then the session running
// `git merge main`, which fast-forwards its branch onto main's tip.
func fastForwardedRepo(t *testing.T) (repoPath, baseSHA, mainTip string) {
	t.Helper()
	repoPath, baseSHA = setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "branch", ffBranch)
	mainTip = commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "merge", "main")
	require.Equal(t, mainTip, headSHA(t, repoPath), "merge main must have fast-forwarded")
	return repoPath, baseSHA, mainTip
}

func commitFile(t *testing.T, repoPath, name, msg string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, name), []byte(msg+"\n"), 0o644))
	runGitTestCmd(t, repoPath, "add", name)
	runGitTestCmd(t, repoPath, "commit", "-m", msg)
	return headSHA(t, repoPath)
}

func headSHA(t *testing.T, repoPath string) string {
	t.Helper()
	return strings.TrimSpace(runGitTestCmd(t, repoPath, "rev-parse", "HEAD"))
}

// workItem creates an item in status with one work session on ffBranch, seeded
// the way spawn seeds it.
func workItem(t *testing.T, storage *session.Storage, repoPath, baseSHA string, status domain.BacklogStatus) (string, backlogdto.ItemSessionSummary) {
	t.Helper()
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "fast-forwarded item", Status: string(status), RepoPath: repoPath,
	})
	require.NoError(t, err)
	workIS, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: ffSession, SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	if baseSHA != "" {
		require.NoError(t, storage.SetItemSessionBaseCommit(ctx, workIS.ID, baseSHA))
	}
	inst := newTestInstance("fast-forward-instance")
	inst.UUID = ffSession
	// Worktree rows require a base commit even when the ItemSession row predates it.
	wtBase := baseSHA
	if wtBase == "" {
		wtBase = strings.TrimSpace(runGitTestCmd(t, repoPath, "rev-list", "--max-parents=0", "HEAD"))
	}
	inst.GitManager().Worktree = git.NewGitWorktreeFromStorage(repoPath, repoPath, "fast-forward-instance", ffBranch, wtBase)
	require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
	return item.ID, lastWorkSummary(t, storage, item.ID)
}

func lastWorkSummary(t *testing.T, storage *session.Storage, itemID string) backlogdto.ItemSessionSummary {
	t.Helper()
	sessions, err := storage.ListItemSessions(context.Background(), itemID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	return sessions[0]
}

func bounce(t *testing.T, storage *session.Storage, itemID string) {
	t.Helper()
	for i := 0; i < 3; i++ {
		for _, to := range []domain.BacklogStatus{domain.BacklogStatusReview, domain.BacklogStatusInProgress} {
			_, err := storage.RawTransitionBacklogItemStatus(context.Background(), itemID, to, nil, instance.TriggeredBySystem)
			require.NoError(t, err)
		}
	}
}

func TestMostRecentWorkCommitShippedToMain_should_ReturnFalse_When_BranchFastForwardedFromMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA, mainTip := fastForwardedRepo(t)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)

	sha, shipped := NewBacklogLifecycleListener(storage).mostRecentWorkCommitShippedToMain(context.Background(), itemID, repoPath)

	assert.Equal(t, mainTip, sha)
	assert.False(t, shipped, "main's own commit pulled in by merge main is not this session's shipped work")
}

func TestRefreshWorkSessionGitActivity_should_NotCreditMainsCommits_When_BranchFastForwarded(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA, _ := fastForwardedRepo(t)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)

	NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())

	got := lastWorkSummary(t, storage, itemID)
	assert.Zero(t, got.CommitCountSinceSpawn)
	assert.Empty(t, got.LastCommitSha)
}

// Runs the two steps in production sweep order: the git-activity refresh is
// first, so the shipped check only ever sees refreshed metadata.
func TestReconcileBouncingItems_should_notTransitionToDone_When_BranchFastForwardedFromMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA, _ := fastForwardedRepo(t)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
	bounce(t, storage, itemID)
	listener := NewBacklogLifecycleListener(storage)

	listener.refreshWorkSessionGitActivity(ctx)
	listener.reconcileBouncingItems(ctx, storage.Repo)

	fetched, err := storage.GetBacklogItem(ctx, itemID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), fetched.Status)
	open, err := storage.Repo.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, domain.StuckReasonBouncing, open[0].Reason)
}

func TestMostRecentWorkCommitShippedToMain_should_ReturnTrue_When_AuthoredCommitIsOnMain(t *testing.T) {
	t.Parallel()
	for name, observedBeforeLanding := range map[string]bool{
		"refresh saw it before it landed":    true,
		"committed and landed between ticks": false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, baseSHA := setupBounceMainRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			authored := commitFile(t, repoPath, "fix.txt", "the session's own fix")
			itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			listener := NewBacklogLifecycleListener(storage)
			if observedBeforeLanding {
				listener.refreshWorkSessionGitActivity(ctx)
			}
			runGitTestCmd(t, repoPath, "checkout", "main")
			runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			listener.refreshWorkSessionGitActivity(ctx)

			got := lastWorkSummary(t, storage, itemID)
			assert.Equal(t, 1, got.CommitCountSinceSpawn)
			assert.Equal(t, authored, got.LastCommitSha)
			sha, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)
			assert.Equal(t, authored, sha)
			assert.True(t, shipped)
		})
	}
}

// A rebased commit has no "commit:" reflog entry under its new SHA; it must
// still count while it is not yet on main.
func TestRefreshWorkSessionGitActivity_should_CountRebasedCommits_When_NotOnMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	commitFile(t, repoPath, "fix.txt", "the session's own fix")
	runGitTestCmd(t, repoPath, "checkout", "main")
	commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "rebase", "main")
	rebased := headSHA(t, repoPath)
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)

	NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())

	got := lastWorkSummary(t, storage, itemID)
	assert.Equal(t, 1, got.CommitCountSinceSpawn, "main's commit under the rebase is not the session's")
	assert.Equal(t, rebased, got.LastCommitSha)
}

// Legacy rows have no BaseCommitSha, so the commit count is the only evidence.
func TestMostRecentWorkCommitShippedToMain_should_UseCommitCount_When_BaseCommitShaEmpty(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		count       int
		wantShipped bool
	}{
		"no commits":  {count: 0, wantShipped: false},
		"has commits": {count: 3, wantShipped: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, _, mainTip := fastForwardedRepo(t)
			itemID, workIS := workItem(t, storage, repoPath, "", domain.BacklogStatusInProgress)
			if tc.count > 0 {
				require.NoError(t, storage.UpdateItemSessionGitActivity(ctx, workIS.ID, mainTip, "", time.Now(), tc.count))
			}

			sha, shipped := NewBacklogLifecycleListener(storage).mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

			assert.Equal(t, mainTip, sha)
			assert.Equal(t, tc.wantShipped, shipped)
		})
	}
}

// The PR head-branch check passes on a branch-name match, so it does not protect
// a fast-forwarded branch; the commit-count guard has to.
func TestReconcilePRPending_should_NotCloseAsSuperseded_When_BranchFastForwardedFromMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA, _ := fastForwardedRepo(t)
	addOrigin(t, repoPath, "tstapler/stapler-squad")
	item, _ := supersededItem(t, storage, repoPath, baseSHA, 342)
	attachWorktree(t, storage, repoPath, ffBranch, baseSHA)
	listener := NewBacklogLifecycleListener(storage)
	checker := failingCIChecker()
	overridePRPendingChecker(t, listener, checker)
	listener.SetPRFixSpawner(&fakePRFixSpawner{})
	stubMatchingPRByNumberFinder(listener, ffBranch)

	listener.refreshWorkSessionGitActivity(ctx)
	listener.ReconcilePRPending(ctx, storage.Repo)

	assert.False(t, checker.closeCalled, "a branch that only fast-forwarded from main supersedes nothing")
	fetched, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusPRPending), fetched.Status)
}

// The stored count cannot be trusted alone: each of these leaves it above zero
// while main's tip holds nothing the branch itself produced.
func TestMostRecentWorkCommitShippedToMain_should_ReturnFalse_When_StoredCountIsStale(t *testing.T) {
	t.Parallel()
	for name, arrange := range map[string]func(t *testing.T, storage *session.Storage, repoPath, baseSHA string) string{
		"row inflated by the old base..head count": func(t *testing.T, storage *session.Storage, repoPath, baseSHA string) string {
			runGitTestCmd(t, repoPath, "branch", ffBranch)
			tip := commitFile(t, repoPath, "other.txt", "someone else's commit")
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "merge", "main")
			itemID, workIS := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			require.NoError(t, storage.UpdateItemSessionGitActivity(context.Background(), workIS.ID, tip, "", time.Now(), 1))
			return itemID
		},
		"own commit discarded by reset onto main": func(t *testing.T, storage *session.Storage, repoPath, baseSHA string) string {
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			commitFile(t, repoPath, "attempt.txt", "abandoned attempt")
			itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())
			runGitTestCmd(t, repoPath, "checkout", "main")
			commitFile(t, repoPath, "other.txt", "someone else's commit")
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "reset", "--hard", "main")
			return itemID
		},
		"fast-forward onto a sibling branch that later lands": func(t *testing.T, storage *session.Storage, repoPath, baseSHA string) string {
			runGitTestCmd(t, repoPath, "branch", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", "-b", "sibling")
			commitFile(t, repoPath, "sibling.txt", "another branch's commit")
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "merge", "sibling")
			itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())
			runGitTestCmd(t, repoPath, "checkout", "main")
			runGitTestCmd(t, repoPath, "merge", "--no-ff", "sibling")
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			return itemID
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, baseSHA := setupBounceMainRepo(t)
			itemID := arrange(t, storage, repoPath, baseSHA)
			listener := NewBacklogLifecycleListener(storage)
			listener.refreshWorkSessionGitActivity(ctx)
			require.Positive(t, lastWorkSummary(t, storage, itemID).CommitCountSinceSpawn, "scenario must leave a stale count")

			_, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

			assert.False(t, shipped)
		})
	}
}
