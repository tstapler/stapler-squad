package backlog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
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

// Legacy rows have no BaseCommitSha: the branch is judged from the worktree's
// base, whatever the stored count says.
func TestMostRecentWorkCommitShippedToMain_should_JudgeFromWorktreeBase_When_BaseCommitShaEmpty(t *testing.T) {
	t.Parallel()
	for name, authoredOnBranch := range map[string]bool{
		"own commit landed":                  true,
		"stale count over main's own commit": false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, _ := setupBounceMainRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			if !authoredOnBranch {
				runGitTestCmd(t, repoPath, "checkout", "main")
			}
			tip := commitFile(t, repoPath, "fix.txt", "the fix")
			runGitTestCmd(t, repoPath, "checkout", "main")
			runGitTestCmd(t, repoPath, "merge", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "merge", "main")
			itemID, workIS := workItem(t, storage, repoPath, "", domain.BacklogStatusInProgress)
			require.NoError(t, storage.UpdateItemSessionGitActivity(ctx, workIS.ID, tip, "", time.Now(), 3))

			sha, shipped := NewBacklogLifecycleListener(storage).mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

			assert.Equal(t, tip, sha)
			assert.Equal(t, authoredOnBranch, shipped)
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

// Pins a known miss: a rebased commit has no "commit:" reflog entry under its new
// SHA, so once landed it reads as not shipped and the item stays open.
func TestMostRecentWorkCommitShippedToMain_should_StayOpen_When_RebasedThenLanded(t *testing.T) {
	t.Parallel()
	for name, observedBeforeLanding := range map[string]bool{
		"refresh saw the rebased commit": true,
		"rebased and landed unobserved":  false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, baseSHA := setupBounceMainRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			commitFile(t, repoPath, "fix.txt", "the session's own fix")
			runGitTestCmd(t, repoPath, "checkout", "main")
			commitFile(t, repoPath, "other.txt", "someone else's commit")
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "rebase", "main")
			rebased := headSHA(t, repoPath)
			itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)
			listener := NewBacklogLifecycleListener(storage)
			if observedBeforeLanding {
				listener.refreshWorkSessionGitActivity(ctx)
			}
			runGitTestCmd(t, repoPath, "checkout", "main")
			runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			listener.refreshWorkSessionGitActivity(ctx)

			sha, shipped := listener.mostRecentWorkCommitShippedToMain(ctx, itemID, repoPath)

			assert.Equal(t, rebased, sha)
			assert.False(t, shipped)
		})
	}
}

// Local main lags origin/main, so only the origin ref shows the pulled-in commit
// is someone else's.
func TestRefreshWorkSessionGitActivity_should_NotCreditCommits_When_FastForwardedFromOriginMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", "upstream")
	upstreamTip := commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "update-ref", "refs/remotes/origin/main", upstreamTip)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch, baseSHA)
	runGitTestCmd(t, repoPath, "merge", "origin/main")
	runGitTestCmd(t, repoPath, "branch", "-D", "upstream")
	itemID, _ := workItem(t, storage, repoPath, baseSHA, domain.BacklogStatusInProgress)

	NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())

	assert.Zero(t, lastWorkSummary(t, storage, itemID).CommitCountSinceSpawn)
}

// reconcileSuperseded runs one production-ordered sweep over a pr_pending item on
// ffBranch and reports whether its PR was closed as superseded.
func reconcileSuperseded(t *testing.T, storage *session.Storage, repoPath, prBase string) bool {
	t.Helper()
	ctx := context.Background()
	listener := NewBacklogLifecycleListener(storage)
	checker := failingCIChecker()
	overridePRPendingChecker(t, listener, checker)
	listener.SetPRFixSpawner(&fakePRFixSpawner{})
	listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
		return &github.PRInfo{HeadRef: ffBranch, BaseRef: prBase}, nil
	})
	listener.refreshWorkSessionGitActivity(ctx)
	listener.ReconcilePRPending(ctx, storage.Repo)
	return checker.closeCalled
}

// supersededOnFFBranch seeds the pr_pending item and its worktree row on ffBranch.
func supersededOnFFBranch(t *testing.T, storage *session.Storage, repoPath, baseSHA string) {
	t.Helper()
	addOrigin(t, repoPath, "tstapler/stapler-squad")
	supersededItem(t, storage, repoPath, baseSHA, 342)
	attachWorktree(t, storage, repoPath, ffBranch, baseSHA)
}

// The stored count stays above zero after the attempt is discarded; only the
// re-count against the branch keeps the PR open.
func TestReconcilePRPending_should_NotCloseAsSuperseded_When_OwnCommitWasDiscarded(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	commitFile(t, repoPath, "attempt.txt", "abandoned attempt")
	supersededOnFFBranch(t, storage, repoPath, baseSHA)
	NewBacklogLifecycleListener(storage).refreshWorkSessionGitActivity(context.Background())
	runGitTestCmd(t, repoPath, "checkout", "main")
	commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "reset", "--hard", "main")

	assert.False(t, reconcileSuperseded(t, storage, repoPath, "main"))
}

// masterDefaultRepo returns a repo whose origin/HEAD names master.
func masterDefaultRepo(t *testing.T) (repoPath, baseSHA string) {
	t.Helper()
	repoPath, baseSHA = setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "branch", "-M", "master")
	runGitTestCmd(t, repoPath, "update-ref", "refs/remotes/origin/master", baseSHA)
	runGitTestCmd(t, repoPath, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
	return repoPath, baseSHA
}

// landedPR is a pr_pending item whose own commit is on main, ready to be swept
// with find answering the PR lookup.
type landedPR struct {
	repoPath string
	storage  *session.Storage
	itemID   string
	listener *BacklogLifecycleListener
	spawner  *fakePRFixSpawner
	notifier *sessiontest.FakeNotifier
	lookups  int
}

func newLandedPR(t *testing.T, checker *fakePRPendingChecker, find func() (*github.PRInfo, error)) *landedPR {
	t.Helper()
	ctx := context.Background()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
	commitFile(t, repoPath, "fix.txt", "the session's own fix")
	runGitTestCmd(t, repoPath, "checkout", "main")
	runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
	runGitTestCmd(t, repoPath, "update-ref", "refs/remotes/origin/main", "main")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	supersededOnFFBranch(t, storage, repoPath, baseSHA)
	items, err := storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	require.Len(t, items, 1)

	f := &landedPR{repoPath: repoPath, storage: storage, itemID: items[0].ID, listener: NewBacklogLifecycleListener(storage),
		spawner: &fakePRFixSpawner{}, notifier: &sessiontest.FakeNotifier{}}
	overridePRPendingChecker(t, f.listener, checker)
	f.listener.SetPRFixSpawner(f.spawner)
	f.listener.SetNotifier(f.notifier)
	f.listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
		f.lookups++
		return find()
	})
	f.listener.refreshWorkSessionGitActivity(ctx)
	return f
}

func (f *landedPR) sweep() { f.listener.ReconcilePRPending(context.Background(), f.storage.Repo) }

func (f *landedPR) openReasons(t *testing.T) []domain.StuckReason {
	t.Helper()
	rows, err := f.storage.FindOpenStuckStates(context.Background())
	require.NoError(t, err)
	reasons := make([]domain.StuckReason, 0, len(rows))
	for _, r := range rows {
		reasons = append(reasons, r.Reason)
	}
	return reasons
}

func intoReleaseBranch() (*github.PRInfo, error) {
	return &github.PRInfo{HeadRef: ffBranch, BaseRef: "release-1.x"}, nil
}

func unhealthyCheckers() map[string]func() *fakePRPendingChecker {
	return map[string]func() *fakePRPendingChecker{
		"ci_failing": failingCIChecker,
		"closed":     func() *fakePRPendingChecker { return &fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}} },
	}
}

// A fix session would merge main into the PR's branch and push it, so a landed
// commit on a PR into another branch is held under its own reason, and the rows
// that offer a retry or call the PR ready are cleared.
func TestReconcilePRPending_should_HoldAndNotifyOnce_When_PRTargetsAnotherBranch(t *testing.T) {
	t.Parallel()
	for name, newChecker := range unhealthyCheckers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			checker := newChecker()
			f := newLandedPR(t, checker, intoReleaseBranch)
			for _, stale := range []domain.StuckReason{domain.StuckReasonPRReadyUnmerged, domain.StuckReasonPRNeedsFix} {
				_, err := f.storage.MarkStuck(ctx, f.itemID, stale, domain.BacklogStatusPRPending, "from an earlier sweep")
				require.NoError(t, err)
			}

			f.sweep()
			f.sweep()

			assert.False(t, checker.closeCalled)
			assert.False(t, f.spawner.spawnCalled, "no fix session may be started")
			assert.Equal(t, []string{"PR targets another branch"}, f.notifier.Titles())
			assert.Equal(t, []domain.StuckReason{domain.StuckReasonPRLandedHeld}, f.openReasons(t))
			assert.Equal(t, 2, f.lookups, "one PR lookup per sweep")
		})
	}
}

// A snoozed row is hidden from the open-row query; hidden is not "never told".
func TestReconcilePRPending_should_StayQuiet_When_HeldRowIsSnoozed(t *testing.T) {
	t.Parallel()
	f := newLandedPR(t, failingCIChecker(), intoReleaseBranch)
	f.sweep()
	_, err := f.storage.SnoozeStuckState(context.Background(), f.itemID, domain.StuckReasonPRLandedHeld, time.Now().Add(time.Hour))
	require.NoError(t, err)

	f.sweep()
	f.sweep()

	assert.Len(t, f.notifier.Titles(), 1)
}

// A failed lookup says nothing about the PR: no close, no fix session, and a row
// that shows why the item is waiting.
func TestReconcilePRPending_should_SkipAndRecord_When_PRLookupFails(t *testing.T) {
	t.Parallel()
	for failure, lookupErr := range map[string]error{"rate_limited": github.ErrRateLimited, "bad_gateway": errors.New("502 Bad Gateway")} {
		for name, newChecker := range unhealthyCheckers() {
			t.Run(failure+"/"+name, func(t *testing.T) {
				t.Parallel()
				checker := newChecker()
				f := newLandedPR(t, checker, func() (*github.PRInfo, error) { return nil, lookupErr })

				f.sweep()
				f.sweep()

				assert.False(t, checker.closeCalled)
				assert.False(t, f.spawner.spawnCalled, "no fix session may be started")
				assert.Empty(t, f.notifier.Titles())
				assert.Equal(t, []domain.StuckReason{domain.StuckReasonPRLandedHeld}, f.openReasons(t))
				assert.Equal(t, 2, f.lookups, "one PR lookup per sweep")
			})
		}
	}
}

// An earlier fix cycle's row would still offer "Retry now" beside the deferral.
func TestReconcilePRPending_should_ClearFixRow_When_LookupFails(t *testing.T) {
	t.Parallel()
	f := newLandedPR(t, failingCIChecker(), func() (*github.PRInfo, error) { return nil, github.ErrRateLimited })
	_, err := f.storage.MarkStuck(context.Background(), f.itemID, domain.StuckReasonPRNeedsFix, domain.BacklogStatusPRPending, "earlier cycle")
	require.NoError(t, err)

	f.sweep()

	assert.Equal(t, []domain.StuckReason{domain.StuckReasonPRLandedHeld}, f.openReasons(t))
}

func TestReconcilePRPending_should_NotifyOnce_When_LookupKeepsFailingPastTheDwell(t *testing.T) {
	t.Parallel()
	failing := true
	f := newLandedPR(t, failingCIChecker(), func() (*github.PRInfo, error) {
		if failing {
			return nil, errors.New("401 Bad credentials")
		}
		return intoReleaseBranch()
	})
	f.listener.landedLookupDwell = time.Nanosecond

	for _, fail := range []bool{true, true, false, true, false} {
		failing = fail
		f.sweep()
	}

	assert.Equal(t, []string{"PR lookup keeps failing"}, f.notifier.Titles(), "one notice per failed episode")
}

// One notice each time the PR goes from healthy to failing, however the hold row
// comes and goes in between.
func TestReconcilePRPending_should_NotifyOncePerHealthyToFailedTransition(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	failing := checker.status
	f := newLandedPR(t, checker, intoReleaseBranch)
	f.sweep()
	f.sweep()
	// Released without a healthy PR: new work that then lands too.
	commitFile(t, f.repoPath, "more.txt", "further work")
	f.sweep()
	require.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
	runGitTestCmd(t, f.repoPath, "update-ref", "refs/remotes/origin/main", ffBranch)
	f.listener.refreshWorkSessionGitActivity(context.Background())
	f.sweep()
	require.Contains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
	assert.Equal(t, 1, countTitle(f.notifier.Titles(), "PR targets another branch"), "no healthy PR since the last notice")

	for range 2 {
		checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
		f.sweep()
		checker.status = failing
		f.sweep()
		f.sweep()
	}

	assert.Equal(t, 3, countTitle(f.notifier.Titles(), "PR targets another branch"))
}

func countTitle(titles []string, want string) (n int) {
	for _, title := range titles {
		if title == want {
			n++
		}
	}
	return n
}

// The head mismatch keeps the merged item in pr_pending, so only the merged path
// itself can have released the hold.
func TestReconcilePRPending_should_ReleaseTheHold_When_PRIsMerged(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		headRef    string
		wantStatus domain.BacklogStatus
	}{
		"verified":   {ffBranch, domain.BacklogStatusDone},
		"unverified": {"someone-elses-branch", domain.BacklogStatusPRPending},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checker := failingCIChecker()
			head := ffBranch
			f := newLandedPR(t, checker, func() (*github.PRInfo, error) {
				return &github.PRInfo{HeadRef: head, BaseRef: "release-1.x"}, nil
			})
			f.sweep()
			require.Contains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
			checker.merged, head = true, tc.headRef

			f.sweep()

			assert.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
			item, err := f.storage.GetBacklogItem(context.Background(), f.itemID)
			require.NoError(t, err)
			assert.Equal(t, string(tc.wantStatus), item.Status)
		})
	}
}

// If the done write fails after the PR is closed, the item must keep its PR so the
// next sweep can finish, with no hold left behind.
func TestReconcilePRPending_should_FinishLater_When_DoneFailsAfterClosingThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	failing := true
	checker := &fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}}
	f := newLandedPR(t, checker, func() (*github.PRInfo, error) {
		if failing {
			return nil, github.ErrRateLimited
		}
		return &github.PRInfo{HeadRef: ffBranch, BaseRef: "main"}, nil
	})
	f.sweep()
	failing = false
	// Moving the item under the sweep's feet makes the done precondition fail.
	checker.onClose = func() {
		_, err := f.storage.RawTransitionBacklogItemStatus(ctx, f.itemID, domain.BacklogStatusInProgress, nil, instance.TriggeredBySystem)
		require.NoError(t, err)
	}
	f.sweep()
	_, err := f.storage.RawTransitionBacklogItemStatus(ctx, f.itemID, domain.BacklogStatusPRPending, nil, instance.TriggeredBySystem)
	require.NoError(t, err)
	item, err := f.storage.GetBacklogItem(ctx, f.itemID)
	require.NoError(t, err)
	require.Equal(t, 342, item.PrNumber, "the PR must survive a failed done write")
	assert.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
	checker.onClose = nil

	f.sweep()

	item, err = f.storage.GetBacklogItem(ctx, f.itemID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusDone), item.Status)
	assert.Zero(t, item.PrNumber)
	assert.False(t, f.spawner.spawnCalled)
}

func TestReconcilePRPending_should_KeepTheHold_When_PRIsOnlyPendingOrUnknown(t *testing.T) {
	t.Parallel()
	for name, interim := range map[string]*git.PRStatus{
		"ci_pending": {Mergeable: "MERGEABLE", CIPending: true},
		"unknown":    {Mergeable: "UNKNOWN"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checker := failingCIChecker()
			failingStatus := checker.status
			f := newLandedPR(t, checker, intoReleaseBranch)
			for range 3 {
				checker.status = failingStatus
				f.sweep()
				checker.status = interim
				f.sweep()
			}

			assert.Contains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
			assert.Len(t, f.notifier.Titles(), 1)
		})
	}
}

// With no default-branch ref left, "did it land" has no answer, which is not "no".
func TestReconcilePRPending_should_KeepTheHold_When_LandedCheckErrors(t *testing.T) {
	t.Parallel()
	f := newLandedPR(t, failingCIChecker(), intoReleaseBranch)
	f.sweep()
	runGitTestCmd(t, f.repoPath, "branch", "-D", "main")
	runGitTestCmd(t, f.repoPath, "update-ref", "-d", "refs/remotes/origin/main")

	f.sweep()

	assert.False(t, f.spawner.spawnCalled)
	assert.Contains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
}

func TestReconcilePRPending_should_ReleaseTheHold_When_NewCommitIsNotLanded(t *testing.T) {
	t.Parallel()
	for name, newChecker := range unhealthyCheckers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLandedPR(t, newChecker(), intoReleaseBranch)
			f.sweep()
			commitFile(t, f.repoPath, "more.txt", "further work, not on main")

			f.sweep()

			assert.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
			assert.True(t, f.spawner.spawnCalled, "unlanded work takes the normal fix path")
		})
	}
}

func TestSelfHealStuck_should_ResolveTheHold_When_ItemLeavesPRPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newLandedPR(t, failingCIChecker(), intoReleaseBranch)
	f.sweep()
	_, err := f.storage.RawTransitionBacklogItemStatus(ctx, f.itemID, domain.BacklogStatusDone, nil, instance.TriggeredByUser)
	require.NoError(t, err)

	f.listener.selfHealStuck(ctx, f.storage.Repo)

	assert.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
}

// A row recorded for a failed lookup has not told anyone yet.
func TestReconcilePRPending_should_Notify_When_LookupRecoversIntoAHold(t *testing.T) {
	t.Parallel()
	failing := true
	f := newLandedPR(t, failingCIChecker(), func() (*github.PRInfo, error) {
		if failing {
			return nil, github.ErrRateLimited
		}
		return intoReleaseBranch()
	})
	f.sweep()
	failing = false

	f.sweep()

	assert.Equal(t, []string{"PR targets another branch"}, f.notifier.Titles())
}

// Once the sweep no longer holds the item, the row must not outlive the hold.
func TestReconcilePRPending_should_ReleaseTheHold_When_PRIsHealthyAgain(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	f.sweep()
	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}

	f.sweep()

	assert.NotContains(t, f.openReasons(t), domain.StuckReasonPRLandedHeld)
}

// A commit on the default branch supersedes only a PR that targets it; a hotfix
// PR into a release branch still has somewhere to merge.
func TestReconcilePRPending_should_CloseAsSuperseded_OnlyWhen_PRTargetsTheDefaultBranch(t *testing.T) {
	t.Parallel()
	for prBase, wantClosed := range map[string]bool{"master": true, "release-1.x": false, "": false} {
		t.Run("base="+prBase, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			repoPath, baseSHA := masterDefaultRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			commitFile(t, repoPath, "fix.txt", "the session's own fix")
			runGitTestCmd(t, repoPath, "checkout", "master")
			runGitTestCmd(t, repoPath, "merge", "--ff-only", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			supersededOnFFBranch(t, storage, repoPath, baseSHA)

			assert.Equal(t, wantClosed, reconcileSuperseded(t, storage, repoPath, prBase))
		})
	}
}

// A side branch called main is not the default branch: its commits neither count
// as landed nor justify closing.
func TestReconcilePRPending_should_NotCloseAsSuperseded_When_FastForwardedFromNonDefaultMain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	repoPath, baseSHA := masterDefaultRepo(t)
	runGitTestCmd(t, repoPath, "checkout", "-b", "main")
	commitFile(t, repoPath, "side.txt", "unrelated commit on a side branch called main")
	runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch, baseSHA)
	runGitTestCmd(t, repoPath, "merge", "main")
	supersededOnFFBranch(t, storage, repoPath, baseSHA)

	assert.False(t, reconcileSuperseded(t, storage, repoPath, "master"))
}

// A legacy row's stored count must not close a PR once the branch holds only
// main's commits.
func TestReconcilePRPending_should_NotCloseAsSuperseded_When_LegacyRowCountIsStale(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	repoPath, baseSHA := setupBounceMainRepo(t)
	runGitTestCmd(t, repoPath, "branch", ffBranch)
	tip := commitFile(t, repoPath, "other.txt", "someone else's commit")
	runGitTestCmd(t, repoPath, "checkout", ffBranch)
	runGitTestCmd(t, repoPath, "merge", "main")
	addOrigin(t, repoPath, "tstapler/stapler-squad")
	item, workIS := supersededItem(t, storage, repoPath, "", 342)
	attachWorktree(t, storage, repoPath, ffBranch, baseSHA)
	require.NoError(t, storage.UpdateItemSessionGitActivity(ctx, workIS.ID, tip, "", time.Now(), 1))

	assert.False(t, reconcileSuperseded(t, storage, repoPath, "main"))

	fetched, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusPRPending), fetched.Status)
}

// With the session row gone, the ItemSession's own branch name is the only one
// left; without it, main's commits must not count as this session's.
func TestCloseIfSupersededByMain_should_RequireOwnCommit_When_WorktreeRowMissing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		branchName string
		ownCommit  bool
		wantClosed bool
	}{
		"branch kept, own commit landed": {branchName: ffBranch, ownCommit: true, wantClosed: true},
		"branch kept, only main's":       {branchName: ffBranch},
		"no branch name, only main's":    {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			repoPath, baseSHA := setupBounceMainRepo(t)
			runGitTestCmd(t, repoPath, "checkout", "-b", ffBranch)
			if !tc.ownCommit {
				runGitTestCmd(t, repoPath, "checkout", "main")
			}
			tip := commitFile(t, repoPath, "fix.txt", "the fix")
			runGitTestCmd(t, repoPath, "checkout", "main")
			runGitTestCmd(t, repoPath, "merge", ffBranch)
			runGitTestCmd(t, repoPath, "checkout", ffBranch)
			runGitTestCmd(t, repoPath, "merge", "main")
			addOrigin(t, repoPath, "owner/repo")
			item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
				Title: "session row deleted", Status: string(domain.BacklogStatusPRPending), RepoPath: repoPath,
			})
			require.NoError(t, err)
			workIS, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
				ItemID: item.ID, SessionUUID: "deleted-session", SessionRole: instance.SessionRoleWork, BranchName: tc.branchName,
			})
			require.NoError(t, err)
			require.NoError(t, storage.SetItemSessionBaseCommit(ctx, workIS.ID, baseSHA))
			require.NoError(t, storage.UpdateItemSessionGitActivity(ctx, workIS.ID, tip, "", time.Now(), 1))
			prURL, prNumber := "https://github.com/owner/repo/pull/7", 7
			updated, err := storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrURL: &prURL, PrNumber: &prNumber}, nil)
			require.NoError(t, err)
			listener := NewBacklogLifecycleListener(storage)
			stubMatchingPRByNumberFinder(listener, ffBranch)
			checker := &fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}}
			work := lastWorkSummary(t, storage, item.ID)

			listener.closeIfSupersededByMain(ctx, checker, updated)
			_, authoredErr := listener.authoredWork(ctx, repoPath, item.ID, []backlogdto.ItemSessionSummary{work}, &work, tip)

			assert.Equal(t, tc.wantClosed, checker.closeCalled)
			assert.Equal(t, tc.branchName == "", authoredErr != nil, "no branch is 'cannot tell', not 'no'")
		})
	}
}
