package backlog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

const crossRepoPRURL = "https://github.com/tstapler/stapler-squad/pull/1785"

// installFakeGH puts a `gh` on PATH that knows PR #1785 only in
// tstapler/stapler-squad, like the real one run from another repo's checkout.
// It returns the file every `gh pr` invocation is logged to.
func installFakeGH(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `#!/bin/sh
[ "$1" = auth ] && exit 0
echo "$*" >> '` + calls + `'
case "$*" in
  *"--repo tstapler/stapler-squad"*) ;;
  *) echo "GraphQL: Could not resolve to a PullRequest with the number of 1785." >&2; exit 1 ;;
esac
case "$*" in
  *"--jq .state"*) echo MERGED ;;
  *) echo '{"state":"MERGED"}' ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func newCrossRepoItem(t *testing.T, storage *session.Storage, prURL string) (*backlogdto.BacklogItemData, string) {
	t.Helper()
	ctx := context.Background()
	repoPath := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "https://github.com/tstapler/stelekit.git"},
	} {
		out, err := safeexec.CommandContext(ctx, "git", append([]string{"-C", repoPath}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:              "cross-repo item",
		AcceptanceCriteria: `[]`,
		Priority:           1,
		Status:             string(domain.BacklogStatusPRPending),
		RepoPath:           repoPath,
	})
	require.NoError(t, err)
	prNumber := 1785
	updated, err := storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{
		PrURL:    &prURL,
		PrNumber: &prNumber,
	}, nil)
	require.NoError(t, err)
	return updated, repoPath
}

func stubSelfLogin(l *BacklogLifecycleListener, login string) {
	l.selfLogin = func(context.Context, string) (string, error) { return login, nil }
}

// stubPR makes the tracked PR look like info to a server logged in as "me".
func stubPR(l *BacklogLifecycleListener, info github.PRInfo) {
	l.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) { return &info, nil })
	stubSelfLogin(l, "me")
}

// Not parallel: installFakeGH uses t.Setenv.
func TestReconcilePRPending_CrossRepoMerged(t *testing.T) {
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	calls := installFakeGH(t)

	item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")
	listener := NewBacklogLifecycleListener(storage)
	listener.SetPRByNumberFinder(func(_ context.Context, _, prURL string, _ int) (*github.PRInfo, error) {
		assert.Equal(t, crossRepoPRURL, prURL)
		return &github.PRInfo{State: "merged", HeadRef: "feat/gutter", Author: "me"}, nil
	})
	stubSelfLogin(listener, "me")

	listener.ReconcilePRPending(ctx, storage.Repo)

	got, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusDone), got.Status)
	logged, err := os.ReadFile(calls)
	require.NoError(t, err)
	for _, line := range strings.Split(strings.TrimSpace(string(logged)), "\n") {
		assert.Contains(t, line, "--repo tstapler/stapler-squad")
	}
}

// An unparseable PrURL keeps the old behaviour: no --repo, so gh and the finder
// use the workspace remote.
func TestReconcilePRPending_MalformedPRURL(t *testing.T) {
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	calls := installFakeGH(t)

	item, repoPath := newCrossRepoItem(t, storage, "not-a-url")
	listener := NewBacklogLifecycleListener(storage)
	listener.ReconcilePRPending(ctx, storage.Repo)

	logged, err := os.ReadFile(calls)
	require.NoError(t, err)
	assert.Contains(t, string(logged), "pr view 1785")
	assert.NotContains(t, string(logged), "--repo")

	ref, err := repopath.ResolvePRRepo(item.PrURL, repoPath)
	require.NoError(t, err)
	assert.Equal(t, "tstapler/stelekit", ref.String())
}

// Not parallel: overrides the process-wide GitHub base URL.
func TestVerifyPRHeadBranch_CrossRepo(t *testing.T) {
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		parts := strings.Split(r.URL.Path, "/") // .../repos/OWNER/REPO/pulls/N
		full := strings.Join(parts[len(parts)-4:len(parts)-2], "/")
		_, _ = fmt.Fprintf(w, `{"number":1785,"state":"closed","merged":true,"head":{"ref":"feat/gutter"},"user":{"login":"me"},"base":{"repo":{"full_name":%q}}}`, full)
	}))
	defer srv.Close()
	t.Cleanup(github.SetGhBaseURLForTest(srv.URL))
	t.Setenv("GH_TOKEN", "test-token")

	storage, cleanup := createTestStorage(t)
	defer cleanup()
	_, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	listener := NewBacklogLifecycleListener(storage)
	stubSelfLogin(listener, "me")
	own := prOwnership{branches: []string{"feat/gutter"}}

	matches, err := listener.verifyPRBelongsToItem(context.Background(), repoPath, crossRepoPRURL, own, 1785)
	require.NoError(t, err)
	assert.True(t, matches)
	_, err = listener.verifyPRBelongsToItem(context.Background(), repoPath, "not-a-url", own, 1785)
	require.NoError(t, err)

	require.Len(t, requested, 2)
	assert.Contains(t, requested[0], "repos/tstapler/stapler-squad/pulls/1785")
	assert.Contains(t, requested[1], "repos/tstapler/stelekit/pulls/1785")
}

// A commit on the workspace repo's main must not close a PR in another repo,
// including when the workspace has no origin to compare it with.
func TestReconcilePRPending_CrossRepoNotClosedAsSuperseded(t *testing.T) {
	t.Parallel()
	for name, noOrigin := range map[string]bool{"other origin": false, "no origin": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertNotClosedAsSuperseded(t, noOrigin)
		})
	}
}

func assertNotClosedAsSuperseded(t *testing.T, noOrigin bool) {
	t.Helper()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()

	item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	if noOrigin {
		runGitTestCmd(t, repoPath, "remote", "remove", "origin")
	}
	runGitTestCmd(t, repoPath, "checkout", "-q", "-b", "main")
	runGitTestCmd(t, repoPath, "-c", "user.email=t@example.com", "-c", "user.name=T", "commit", "-q", "--allow-empty", "-m", "on main")
	sha := strings.TrimSpace(runGitTestCmd(t, repoPath, "rev-parse", "HEAD"))
	newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", sha)

	listener := NewBacklogLifecycleListener(storage)
	stubPR(listener, github.PRInfo{HeadRef: "feat/gutter", Author: "me"})
	checker := &fakePRPendingChecker{status: &git.PRStatus{CIFailing: true, FeedbackText: "build FAILED"}}
	overridePRPendingChecker(t, listener, checker)
	spawner := &fakePRFixSpawner{}
	listener.SetPRFixSpawner(spawner)

	listener.ReconcilePRPending(ctx, storage.Repo)

	assert.False(t, checker.closeCalled)
	assert.True(t, spawner.spawnCalled)
}

func TestFindPRPendingItemForEvent_CrossRepo(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item, _ := newCrossRepoItem(t, storage, crossRepoPRURL)

	ref := func(owner, repo, host string) github.RepoRef {
		r, err := github.NewRepoRefWithHost(owner, repo, host)
		require.NoError(t, err)
		return r
	}
	for _, same := range []github.RepoRef{
		ref("tstapler", "stapler-squad", ""),
		ref("TStapler", "Stapler-Squad", "GitHub.com"),
	} {
		got, found := findPRPendingItemForEvent(ctx, storage.Repo, same, 1785)
		require.True(t, found, same.String())
		assert.Equal(t, item.ID, got.ID.String())
	}

	_, found := findPRPendingItemForEvent(ctx, storage.Repo, ref("tstapler", "stelekit", ""), 1785)
	assert.False(t, found, "the workspace repo's PR #1785 is a different PR")
	_, found = findPRPendingItemForEvent(ctx, storage.Repo, ref("tstapler", "stapler-squad", "ghe.example.com"), 1785)
	assert.False(t, found, "the same name on another host is a different repo")
}

const failedActionsRun = `{"statusCheckRollup":[{"__typename":"CheckRun","name":"t","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/tstapler/stapler-squad/actions/runs/1/job/2"}],"mergeable":"MERGEABLE","state":"OPEN"}`

// An unverified PR from another repo notifies instead of feeding a fix session.
func TestReconcilePRPending_CrossRepoUnverifiedStartsNoFixSession(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	item, _ := newCrossRepoItem(t, storage, crossRepoPRURL)

	listener := NewBacklogLifecycleListener(storage)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{status: &git.PRStatus{CIFailing: true, FeedbackText: "text"}})
	spawner := &fakePRFixSpawner{}
	listener.SetPRFixSpawner(spawner)
	notifier := &sessiontest.FakeNotifier{}
	listener.SetNotifier(notifier)

	listener.ReconcilePRPending(context.Background(), storage.Repo)
	listener.ReconcilePRPending(context.Background(), storage.Repo)

	assert.False(t, spawner.spawnCalled)
	assert.Equal(t, []string{"Cross-repo PR needs you"}, notifier.Titles())
	rows, err := storage.Repo.FindOpenStuckStates(context.Background())
	require.NoError(t, err)
	_, held := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonPRNeedsFix)
	assert.True(t, held, "the hold must be visible in the stuck report")
}

// The flaky-rerun client reads the workspace remote, so it must not run here.
func TestReconcilePRPending_CrossRepoSkipsFlakyRerun(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")

	listener := NewBacklogLifecycleListener(storage)
	stubPR(listener, github.PRInfo{HeadRef: "feat/gutter", Author: "me"})
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{status: parsePRStatusPayloadForTest(t, []byte(failedActionsRun))})
	rerunner := &fakeCIRerun{files: []string{"Foo.kt"}, logs: map[int64]string{1: flakyLog}}
	listener.ciRerunner = rerunner
	spawner := &fakePRFixSpawner{}
	listener.SetPRFixSpawner(spawner)

	listener.ReconcilePRPending(context.Background(), storage.Repo)

	assert.Empty(t, rerunner.reruns)
	assert.True(t, spawner.spawnCalled)
}

type crossRepoWork int

const (
	workAhead           crossRepoWork = iota // the branch has its own commits
	workAtBase                               // the tip is the session's base commit
	workWithoutWorktree                      // the session has no worktree
)

// newCrossRepoReviewItem is a review item with a tracked cross-repo PR and a work
// session on feat/gutter, whose tip it returns.
func newCrossRepoReviewItem(t *testing.T, storage *session.Storage, work crossRepoWork) (*backlogdto.BacklogItemData, backlogdto.ItemSessionSummary, string) {
	t.Helper()
	ctx := context.Background()
	item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	runGitTestCmd(t, repoPath, "checkout", "-q", "-b", "feat/gutter")
	runGitTestCmd(t, repoPath, "-c", "user.email=t@example.com", "-c", "user.name=T", "commit", "-q", "--allow-empty", "-m", "rework")
	tip := strings.TrimSpace(runGitTestCmd(t, repoPath, "rev-parse", "HEAD"))
	switch work {
	case workWithoutWorktree:
		newUntrackedWorkSessionWithBranchName(t, storage, item.ID, "feat/gutter")
	case workAtBase:
		newTrackedWorkSessionOn(t, storage, item.ID, git.NewGitWorktreeFromStorage(repoPath, repoPath+"/../wt", "tracked-work-session", "feat/gutter", tip), "")
	default:
		newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")
	}
	review := string(domain.BacklogStatusReview)
	require.NoError(t, storage.Repo.Client.BacklogItem.UpdateOneID(uuid.MustParse(item.ID)).SetStatus(review).Exec(ctx))
	item.Status = review
	sessions, err := storage.ListItemSessions(ctx, item.ID)
	require.NoError(t, err)
	return item, sessions[0], tip
}

// Rework on a tracked cross-repo PR is pushed, and the PR is never replaced,
// auto-merged or sent for review. Work the PR will not pick up keeps the item in
// review. The wired runner must not be used.
func TestShipViaAgentOrFallback_CrossRepoPushesAndKeepsPR(t *testing.T) {
	t.Parallel()
	const held, kept = "Cross-repo PR needs you", "Auto-merge not enabled"
	open := github.PRInfo{State: "open", HeadRef: "feat/gutter", HeadRepo: "tstapler/stelekit", HeadSHA: "old"}
	otherBranch, otherFork, merged := open, open, open
	otherBranch.HeadRef = "elsewhere"
	otherFork.HeadRepo = "someone/stelekit"
	merged.State = "merged"
	for name, tc := range map[string]struct {
		info                        github.PRInfo
		work                        crossRepoWork
		headIsTip                   bool
		commitErr, pushErr, findErr error
		commits, pushes             bool
		status                      domain.BacklogStatus
		title                       string
	}{
		"open PR follows the branch":  {info: open, commits: true, pushes: true, status: domain.BacklogStatusPRPending, title: kept},
		"merged PR, nothing new":      {info: merged, headIsTip: true, commits: true, status: domain.BacklogStatusPRPending, title: kept},
		"merged PR, no own commits":   {info: merged, work: workAtBase, commits: true, status: domain.BacklogStatusPRPending, title: kept},
		"merged PR, new commits":      {info: merged, commits: true, pushes: true, status: domain.BacklogStatusReview, title: held},
		"PR head is another branch":   {info: otherBranch, commits: true, pushes: true, status: domain.BacklogStatusReview, title: held},
		"PR head is another fork":     {info: otherFork, commits: true, pushes: true, status: domain.BacklogStatusReview, title: held},
		"commit fails":                {info: open, commitErr: errors.New("index locked"), commits: true, status: domain.BacklogStatusReview, title: held},
		"push fails":                  {info: open, pushErr: errors.New("rejected"), commits: true, pushes: true, status: domain.BacklogStatusReview, title: held},
		"PR cannot be looked up":      {info: open, findErr: errors.New("boom"), status: domain.BacklogStatusReview, title: held},
		"PR head elsewhere, same tip": {info: otherBranch, headIsTip: true, commits: true, status: domain.BacklogStatusPRPending, title: kept},
		"no worktree":                 {info: open, work: workWithoutWorktree, status: domain.BacklogStatusPRPending, title: kept},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			item, is, tip := newCrossRepoReviewItem(t, storage, tc.work)
			info := tc.info
			if tc.headIsTip {
				info.HeadSHA = tip
			}
			listener := NewBacklogLifecycleListener(storage)
			listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) { return &info, tc.findErr })
			creator := &fakePRCreator{pushErr: tc.pushErr, commitErr: tc.commitErr}
			listener.SetPRCreatorFactory(func(_, _, _, _, _ string) prCreator { return creator })
			notifier := &sessiontest.FakeNotifier{}
			listener.SetNotifier(notifier)
			runner := &fakeOneShotShipRunner{prURL: "https://github.com/tstapler/stelekit/pull/2"}
			listener.SetOneShotShipRunner(runner)

			listener.shipViaAgentOrFallback(ctx, item, is)

			got, err := storage.GetBacklogItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, string(tc.status), got.Status)
			assert.Equal(t, crossRepoPRURL, got.PrURL)
			assert.Equal(t, tc.commits, creator.commitCalled)
			assert.Equal(t, tc.pushes, creator.pushCalled)
			assert.False(t, creator.createCalled || creator.autoMergeCalled || creator.copilotReviewCalled)
			assert.Empty(t, runner.calls)
			assert.Equal(t, []string{tc.title}, notifier.Titles())
		})
	}
}

func saveEndedPassVerdict(t *testing.T, storage *session.Storage, itemID string) {
	t.Helper()
	ctx := context.Background()
	review, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: uuid.NewString(), SessionRole: instance.SessionRoleReview})
	require.NoError(t, err)
	require.NoError(t, storage.SaveReviewVerdict(ctx, review.ID, backlogdto.ReviewVerdictData{OverallOutcome: domain.ReviewVerdictPass, PerCriterion: `[]`, Summary: "ok"}))
	require.NoError(t, storage.UpdateItemSessionEnded(ctx, review.ID, time.Now()))
}

// A held cross-repo item is not committed or pushed again by the unprocessed
// verdict sweep, snoozed or not, until a newer verdict arrives; its recorded
// failure is not one a merge retry repeats.
func TestReconcileUnprocessedReviewVerdicts_CrossRepoHeldOnce(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item, _, _ := newCrossRepoReviewItem(t, storage, workAhead)
	saveEndedPassVerdict(t, storage, item.ID)

	listener := NewBacklogLifecycleListener(storage)
	stubPR(listener, github.PRInfo{State: "merged", HeadRef: "feat/gutter", HeadSHA: "old", Author: "me"})
	pushes := 0
	listener.SetPRCreatorFactory(func(_, _, _, _, _ string) prCreator {
		pushes++
		return &fakePRCreator{}
	})
	sweep := func() {
		for range 3 {
			listener.reconcileUnprocessedReviewVerdicts(ctx, storage.Repo)
		}
	}

	sweep()
	assert.Equal(t, 1, pushes)
	rows, err := storage.Repo.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	row, found := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonPushFailed)
	require.True(t, found)
	assert.False(t, isNonFastForwardRecoverable(row.Context), row.Context)

	saveEndedPassVerdict(t, storage, item.ID)
	sweep()
	assert.Equal(t, 2, pushes, "a verdict newer than the failure is applied once")

	snoozed, err := storage.SnoozeStuckState(ctx, item.ID, domain.StuckReasonPushFailed, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.True(t, snoozed)
	sweep()
	assert.Equal(t, 2, pushes, "snoozing must not restart the commit and push")
}

// A rejected or uncheckable agent-output PR leaves the item without a PrURL; the
// sweep must not pay for another one-shot, snoozed or not.
func TestReconcileUnprocessedReviewVerdicts_RejectedOutputPRShipsOnce(t *testing.T) {
	t.Parallel()
	for name, findErr := range map[string]error{"rejected": nil, "lookup fails": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertOutputPRShipsOnce(t, findErr)
		})
	}
}

func assertOutputPRShipsOnce(t *testing.T, findErr error) {
	t.Helper()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item, _, _ := newCrossRepoReviewItem(t, storage, workAhead)
	empty, zero := "", 0
	_, err := storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrURL: &empty, PrNumber: &zero}, nil)
	require.NoError(t, err)
	saveEndedPassVerdict(t, storage, item.ID)

	listener := NewBacklogLifecycleListener(storage)
	stubSelfLogin(listener, "me")
	listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
		return &github.PRInfo{State: "open", HeadRef: "feat/gutter", Author: "stranger"}, findErr
	})
	runner := &fakeOneShotShipRunner{prURL: crossRepoPRURL}
	listener.SetOneShotShipRunner(runner)

	for range 3 {
		listener.reconcileUnprocessedReviewVerdicts(ctx, storage.Repo)
	}
	assert.Len(t, runner.calls, 1)

	snoozed, err := storage.SnoozeStuckState(ctx, item.ID, domain.StuckReasonPushFailed, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.True(t, snoozed)
	listener.reconcileUnprocessedReviewVerdicts(ctx, storage.Repo)
	assert.Len(t, runner.calls, 1)
}

// sameRepoShip is a same-repo PASS item whose one-shot ship fails by default and
// whose mechanical push fails until failPushes is used up.
type sameRepoShip struct {
	storage       *session.Storage
	listener      *BacklogLifecycleListener
	runner        *fakeOneShotShipRunner
	notifier      *sessiontest.FakeNotifier
	itemID        string
	pushes        atomic.Int32
	failPushes    atomic.Int32
	nothingToShip bool
}

func newSameRepoShip(t *testing.T, failPushes int32) *sameRepoShip {
	t.Helper()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	item, _ := newPushAndCreatePRTestFixture(t, storage)
	saveEndedPassVerdict(t, storage, item.ID)

	s := &sameRepoShip{
		storage: storage, itemID: item.ID, listener: NewBacklogLifecycleListener(storage),
		runner: &fakeOneShotShipRunner{err: errors.New("connection reset")}, notifier: &sessiontest.FakeNotifier{},
	}
	s.failPushes.Store(failPushes)
	s.listener.SetNotifier(s.notifier)
	s.listener.SetOneShotShipRunner(s.runner)
	s.listener.SetBranchReconciler(func(string, string) (*git.MergeMainResult, error) {
		return &git.MergeMainResult{UpToDate: true}, nil
	})
	s.listener.SetPRCreatorFactory(func(_, _, _, _, _ string) prCreator {
		creator := &fakePRCreator{createURL: sameRepoPRURL, createNumber: 7, noCommitsAheadOfMain: s.nothingToShip}
		if s.pushes.Add(1) <= s.failPushes.Load() {
			creator.pushErr = errors.New("connection reset")
		}
		return creator
	})
	return s
}

func (s *sameRepoShip) tick(n int) {
	for range n {
		s.listener.reconcileUnprocessedReviewVerdicts(context.Background(), s.storage.Repo)
		s.listener.reconcilePushFailedItems(context.Background(), s.storage.Repo)
	}
}

func (s *sameRepoShip) row(t *testing.T) backlogdto.StuckStateHistoryData {
	t.Helper()
	rows, err := s.storage.ListStuckStatesForItem(context.Background(), s.itemID)
	require.NoError(t, err)
	for _, row := range rows {
		if row.Reason == domain.StuckReasonPushFailed {
			return row
		}
	}
	t.Fatal("no push_failed row")
	return backlogdto.StuckStateHistoryData{}
}

// awaitRetry waits for the asynchronous retry to push and re-record its failure.
func (s *sameRepoShip) awaitRetry(t *testing.T, pushes int32, since time.Time) {
	t.Helper()
	wait.RequireEventually(t, func() bool {
		return s.pushes.Load() == pushes && s.row(t).LastCheckedAt.After(since)
	}, 5*time.Second, 5*time.Millisecond)
}

func (s *sameRepoShip) makeRetryDue(t *testing.T) {
	t.Helper()
	past := time.Now().Add(-time.Minute)
	applied, err := s.storage.RecordRemediationAttempt(context.Background(), s.itemID, domain.StuckReasonPushFailed, s.row(t).RemediationAttempts, &past)
	require.NoError(t, err)
	require.True(t, applied)
}

func (s *sameRepoShip) count(title string) int {
	n := 0
	for _, got := range s.notifier.Titles() {
		if got == title {
			n++
		}
	}
	return n
}

// tenTicks runs the sweep's own ship, the immediate first retry and nine more
// ticks, then checks the totals once that retry has recorded its failure.
func (s *sameRepoShip) tenTicks(t *testing.T, oneShots int, pushes int32) {
	t.Helper()
	ctx := context.Background()
	s.listener.reconcileUnprocessedReviewVerdicts(ctx, s.storage.Repo)
	since := time.Now() // after the sweep's own failure, so only the retry satisfies the wait
	s.listener.reconcilePushFailedItems(ctx, s.storage.Repo)
	s.tick(9)
	require.Len(t, s.runner.calls, oneShots)
	s.awaitRetry(t, pushes, since)
}

// failStatusWrites makes every write of status to fail, as a broken store would,
// until the returned heal is called.
func (s *sameRepoShip) failStatusWrites(to domain.BacklogStatus) (heal func()) {
	var healed atomic.Bool
	s.storage.Repo.Client.BacklogItem.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			im, ok := m.(*ent.BacklogItemMutation)
			if !ok || healed.Load() {
				return next.Mutate(ctx, m)
			}
			if status, set := im.Status(); set && status == string(to) {
				return nil, errors.New("disk I/O error")
			}
			return next.Mutate(ctx, m)
		})
	})
	return func() { healed.Store(true) }
}

// session returns the item's latest session of role.
func (s *sameRepoShip) session(t *testing.T, role string) backlogdto.ItemSessionSummary {
	t.Helper()
	sessions, err := s.storage.ListItemSessions(context.Background(), s.itemID)
	require.NoError(t, err)
	for _, is := range slices.Backward(sessions) {
		if is.Role == role {
			return is
		}
	}
	t.Fatalf("no %s session", role)
	return backlogdto.ItemSessionSummary{}
}

func (s *sameRepoShip) openPushFailedRow(t *testing.T) {
	t.Helper()
	applied, err := s.storage.MarkStuck(context.Background(), s.itemID, domain.StuckReasonPushFailed, domain.BacklogStatusReview, "push failed: connection reset")
	require.NoError(t, err)
	require.True(t, applied)
}

func (s *sameRepoShip) parkRow(t *testing.T) {
	t.Helper()
	later := time.Now().Add(time.Hour)
	applied, err := s.storage.RecordRemediationAttempt(context.Background(), s.itemID, domain.StuckReasonPushFailed, session.MaxRemediationAttempts, &later)
	require.NoError(t, err)
	require.True(t, applied)
}

const sameRepoPRURL = "https://github.com/tstapler/stapler-squad/pull/7"

// A ship whose final status write keeps failing is not repeated every tick.
func TestReconcileUnprocessedReviewVerdicts_FailedStatusWriteShipsOnce(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fails         domain.BacklogStatus
		agentShips    bool
		olderRow      bool
		nothingToShip bool
		pushes        int32
	}{
		"agent PR, pr_pending fails":                 {fails: domain.BacklogStatusPRPending, agentShips: true, pushes: 1},
		"mechanical PR, pr_pending fails":            {fails: domain.BacklogStatusPRPending, pushes: 2},
		"older row, newer verdict, pr_pending fails": {fails: domain.BacklogStatusPRPending, agentShips: true, olderRow: true, pushes: 1},
		"nothing to ship, done fails":                {fails: domain.BacklogStatusDone, nothingToShip: true, pushes: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSameRepoShip(t, 0)
			s.nothingToShip = tc.nothingToShip
			if tc.agentShips {
				s.runner.prURL, s.runner.err = sameRepoPRURL, nil
			}
			if tc.olderRow {
				s.openPushFailedRow(t)
				s.parkRow(t)
				saveEndedPassVerdict(t, s.storage, s.itemID)
			}
			s.failStatusWrites(tc.fails)

			s.tenTicks(t, 1, tc.pushes)

			assert.EqualValues(t, tc.pushes, s.pushes.Load())
			assert.EqualValues(t, 1, s.row(t).RemediationAttempts)
			got, err := s.storage.GetBacklogItem(context.Background(), s.itemID)
			require.NoError(t, err)
			assert.Equal(t, string(domain.BacklogStatusReview), got.Status)
		})
	}
}

func TestReconcileUnprocessedReviewVerdicts_ResolvedRowDoesNotHold(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, math.MaxInt32)
	s.openPushFailedRow(t)
	_, err := s.storage.ResolveStuck(context.Background(), s.itemID, domain.StuckReasonPushFailed)
	require.NoError(t, err)

	s.listener.reconcileUnprocessedReviewVerdicts(context.Background(), s.storage.Repo)

	assert.Len(t, s.runner.calls, 1)
}

func TestMarkStuck_ReopenedPushFailedRowStartsAFreshBudget(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, 0)
	ctx := context.Background()
	s.openPushFailedRow(t)
	s.parkRow(t)
	_, err := s.storage.ResolveStuck(ctx, s.itemID, domain.StuckReasonPushFailed)
	require.NoError(t, err)

	s.openPushFailedRow(t)

	assert.Zero(t, s.row(t).RemediationAttempts)
	due, _, err := s.storage.RemediationDue(ctx, s.itemID, domain.StuckReasonPushFailed)
	require.NoError(t, err)
	assert.True(t, due)
}

// Drift recovery clears only the hold for the transition it completes: a failed
// push stays on record, since the tracked PR may lack that work.
func TestReconcileDriftedPRItems_PushFailedRow(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		context  string
		resolved bool
	}{
		"failed rework push survives":    {context: "push failed: connection reset"},
		"failed pr_pending write clears": {context: "pr_pending transition failed: disk I/O error", resolved: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSameRepoShip(t, 0)
			ctx := context.Background()
			applied, err := s.storage.MarkStuck(ctx, s.itemID, domain.StuckReasonPushFailed, domain.BacklogStatusReview, tc.context)
			require.NoError(t, err)
			require.True(t, applied)
			require.NoError(t, s.storage.SetItemPRFieldsWithLink(ctx, s.itemID, sameRepoPRURL, 7, domain.AttachSourcePRCreationService))
			require.NoError(t, s.storage.UpdateItemSessionEnded(ctx, s.session(t, instance.SessionRoleWork).ID, time.Now()))

			s.listener.reconcileDriftedPRItems(ctx, s.storage.Repo)

			got, err := s.storage.GetBacklogItem(ctx, s.itemID)
			require.NoError(t, err)
			require.Equal(t, string(domain.BacklogStatusPRPending), got.Status)
			assert.Equal(t, tc.resolved, s.row(t).ResolvedAt != nil)
		})
	}
}

// A repeated exit event for a verdict whose ship already failed keeps the spent
// retry budget.
func TestHandleReviewSessionExited_RepeatedEventKeepsRetryBudget(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, math.MaxInt32)
	s.tenTicks(t, 1, 2)
	s.parkRow(t)

	s.listener.handleReviewSessionExited(context.Background(), s.session(t, instance.SessionRoleReview), true)

	require.Len(t, s.runner.calls, 2)
	assert.EqualValues(t, session.MaxRemediationAttempts, s.row(t).RemediationAttempts)
}

func TestPushAndCreatePR_FailedDoneFallbackOffReviewNotifies(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, 0)
	s.nothingToShip = true
	ctx := context.Background()
	_, err := s.storage.RawTransitionBacklogItemStatus(ctx, s.itemID, domain.BacklogStatusReady, nil, instance.TriggeredBySystem)
	require.NoError(t, err)
	item, err := s.storage.GetBacklogItem(ctx, s.itemID)
	require.NoError(t, err)
	s.failStatusWrites(domain.BacklogStatusDone)

	s.listener.pushAndCreatePR(ctx, item, s.session(t, instance.SessionRoleWork))

	assert.Equal(t, 1, s.count("Status update failed after work completed"))
}

func TestReconcilePushFailedItems_RetriesFailedDoneWithoutWorktree(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "no worktree", AcceptanceCriteria: `[]`, Status: string(domain.BacklogStatusReview)})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: uuid.NewString(), SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	saveEndedPassVerdict(t, storage, item.ID)
	s := &sameRepoShip{storage: storage, itemID: item.ID, listener: NewBacklogLifecycleListener(storage)}
	heal := s.failStatusWrites(domain.BacklogStatusDone)
	s.listener.reconcileUnprocessedReviewVerdicts(ctx, storage.Repo)
	require.Nil(t, s.row(t).ResolvedAt)
	heal()

	s.listener.reconcilePushFailedItems(ctx, storage.Repo)

	wait.RequireEventually(t, func() bool {
		got, err := storage.GetBacklogItem(ctx, item.ID)
		return err == nil && got.Status == string(domain.BacklogStatusDone)
	}, 5*time.Second, 5*time.Millisecond)
}

// Repeated ticks do not repeat a failed ship: retries follow the push_failed
// backoff, park with one notice, and a newer verdict (Re-review) ships once with
// a fresh retry budget.
func TestReconcileUnprocessedReviewVerdicts_FailedShipRetriesAreBounded(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, math.MaxInt32)
	s.tenTicks(t, 1, 2)
	s.tick(20)
	require.Len(t, s.runner.calls, 1)
	require.EqualValues(t, 2, s.pushes.Load())

	for attempt := int32(2); attempt <= session.MaxRemediationAttempts; attempt++ {
		s.makeRetryDue(t)
		since := time.Now()
		s.tick(1)
		s.awaitRetry(t, attempt+1, since)
	}
	s.tick(20)
	assert.Len(t, s.runner.calls, 1)
	assert.EqualValues(t, session.MaxRemediationAttempts+1, s.pushes.Load())
	assert.Equal(t, 1, s.count("Auto-rework paused"))
	assert.Equal(t, 1, s.count("PR creation failed"))

	saveEndedPassVerdict(t, s.storage, s.itemID)
	s.tenTicks(t, 2, session.MaxRemediationAttempts+3)
	assert.EqualValues(t, session.MaxRemediationAttempts+3, s.pushes.Load())
	assert.EqualValues(t, 1, s.row(t).RemediationAttempts)
}

func TestReconcileUnprocessedReviewVerdicts_SnoozeStopsFailedShip(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, math.MaxInt32)
	s.tenTicks(t, 1, 2)
	s.makeRetryDue(t)
	snoozed, err := s.storage.SnoozeStuckState(context.Background(), s.itemID, domain.StuckReasonPushFailed, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.True(t, snoozed)

	s.tick(20)

	assert.Len(t, s.runner.calls, 1)
	assert.EqualValues(t, 2, s.pushes.Load())
}

func TestReconcileUnprocessedReviewVerdicts_TransientShipFailureRecovers(t *testing.T) {
	t.Parallel()
	s := newSameRepoShip(t, 2)
	s.tenTicks(t, 1, 2)
	s.makeRetryDue(t)

	s.tick(1)

	wait.RequireEventually(t, func() bool {
		got, err := s.storage.GetBacklogItem(context.Background(), s.itemID)
		return err == nil && got.Status == string(domain.BacklogStatusPRPending) && s.row(t).ResolvedAt != nil
	}, 5*time.Second, 5*time.Millisecond)
	assert.EqualValues(t, 3, s.pushes.Load())
	assert.Len(t, s.runner.calls, 1)
}

// A branch whose first push never reached origin has nothing to merge and is
// pushed; any other fetch or merge failure still waits for the next window.
func TestAttemptPushRemediation_BranchMissingOnOrigin(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		reconciler func(string, string) (*git.MergeMainResult, error)
		pushes     bool
	}{
		"never pushed": {reconciler: git.MergeMainIntoWorktree, pushes: true},
		"other failure": {reconciler: func(string, string) (*git.MergeMainResult, error) {
			return nil, errors.New("could not resolve host")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			origin, repoPath := t.TempDir(), t.TempDir()
			runGitTestCmd(t, origin, "init", "-q", "--bare")
			runGitTestCmd(t, repoPath, "init", "-q", "-b", "feat/gutter")
			runGitTestCmd(t, repoPath, "-c", "user.email=t@example.com", "-c", "user.name=T", "commit", "-q", "--allow-empty", "-m", "work")
			runGitTestCmd(t, repoPath, "remote", "add", "origin", origin)
			item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
				Title: "never pushed", AcceptanceCriteria: `[]`, Priority: 1, Status: string(domain.BacklogStatusReview), RepoPath: repoPath,
			})
			require.NoError(t, err)
			head := strings.TrimSpace(runGitTestCmd(t, repoPath, "rev-parse", "HEAD"))
			newTrackedWorkSessionOn(t, storage, item.ID, git.NewGitWorktreeFromStorage(repoPath, repoPath, "tracked-work-session", "feat/gutter", head), "")

			listener := NewBacklogLifecycleListener(storage)
			listener.SetBranchReconciler(tc.reconciler)
			creator := &fakePRCreator{pushErr: errors.New("still down")}
			listener.SetPRCreatorFactory(func(_, _, _, _, _ string) prCreator { return creator })

			listener.attemptPushRemediation(ctx, item.ID, item.Title, "push failed: connection reset")

			assert.Equal(t, tc.pushes, creator.pushCalled)
		})
	}
}

func TestPushCrossRepoRework_ReportsWorktreeReadFailure(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	item, is, _ := newCrossRepoReviewItem(t, storage, workAhead)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewBacklogLifecycleListener(storage).pushCrossRepoRework(ctx, item, is)
	assert.ErrorContains(t, err, "read the session's worktree")
}

func TestAcceptsItemOutputPR_RejectsNonPRURL(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	item, _ := newCrossRepoItem(t, storage, crossRepoPRURL)
	ok, err := NewBacklogLifecycleListener(storage).acceptsItemOutputPR(context.Background(), item, "https://github.com/git@localhost:o/r/pull/1", 1)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestUnverifiedPRDisclaimer(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")
	for author, want := range map[string]string{"me": "", "stranger": unverifiedPRAssociationDisclaimer} {
		listener := NewBacklogLifecycleListener(storage)
		stubPR(listener, github.PRInfo{HeadRef: "feat/gutter", Author: author})
		assert.Equal(t, want, listener.UnverifiedPRDisclaimer(ctx, item), author)
	}
}

func TestVerifyPRBelongsToItem_CrossRepoNeedsOwnAuthor(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	_, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
	const sameRepoURL = "https://github.com/tstapler/stelekit/pull/1785"
	for name, tc := range map[string]struct {
		url, author, login string
		loginErr           error
		want               bool
	}{
		"own PR":                    {url: crossRepoPRURL, author: "me", login: "me", want: true},
		"someone else's PR":         {url: crossRepoPRURL, author: "stranger", login: "me"},
		"not logged in":             {url: crossRepoPRURL, author: "me"},
		"login lookup fails":        {url: crossRepoPRURL, author: "me", login: "me", loginErr: errors.New("boom")},
		"workspace repo, any login": {url: sameRepoURL, author: "stranger", loginErr: errors.New("boom"), want: true},
	} {
		listener := NewBacklogLifecycleListener(storage)
		listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
			return &github.PRInfo{HeadRef: "feat/gutter", Author: tc.author}, nil
		})
		listener.selfLogin = func(context.Context, string) (string, error) { return tc.login, tc.loginErr }
		got, err := listener.verifyPRBelongsToItem(context.Background(), repoPath, tc.url, prOwnership{branches: []string{"feat/gutter"}}, 1785)
		assert.Equal(t, tc.want, got, name)
		assert.Equal(t, tc.url == crossRepoPRURL && (tc.loginErr != nil || tc.login == ""), err != nil, name)
	}
}

// A cross-repo PR that is not verified as the item's neither starts a fix
// session nor completes the item; a rate-limited lookup is simply retried.
func TestReconcilePRPending_CrossRepoNotOwned(t *testing.T) {
	t.Parallel()
	rateLimited := errors.New("github: admission control rejected request")
	failing := &fakePRPendingChecker{status: &git.PRStatus{CIFailing: true, FeedbackText: "text"}}
	for name, tc := range map[string]struct {
		checker fakePRPendingChecker
		findErr error
		stuck   domain.StuckReason
	}{
		"failing":                 {checker: *failing, stuck: domain.StuckReasonPRNeedsFix},
		"closed":                  {checker: fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}}, stuck: domain.StuckReasonPRNeedsFix},
		"merged":                  {checker: fakePRPendingChecker{merged: true, status: &git.PRStatus{}}, stuck: domain.StuckReasonMergedPRUnverified},
		"failing, lookup limited": {checker: *failing, findErr: rateLimited},
		"closed, lookup limited":  {checker: fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}}, findErr: rateLimited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
			newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")

			listener := NewBacklogLifecycleListener(storage)
			stubSelfLogin(listener, "me")
			listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
				return &github.PRInfo{HeadRef: "feat/gutter", Author: "stranger"}, tc.findErr
			})
			checker := tc.checker
			overridePRPendingChecker(t, listener, &checker)
			spawner := &fakePRFixSpawner{}
			listener.SetPRFixSpawner(spawner)
			notifier := &sessiontest.FakeNotifier{}
			listener.SetNotifier(notifier)

			listener.ReconcilePRPending(ctx, storage.Repo)

			assert.False(t, spawner.spawnCalled)
			got, err := storage.GetBacklogItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, string(domain.BacklogStatusPRPending), got.Status)
			rows, err := storage.Repo.FindOpenStuckStates(ctx)
			require.NoError(t, err)
			if tc.stuck == "" {
				assert.Empty(t, rows)
				assert.Empty(t, notifier.Titles())
				return
			}
			_, found := backlogdto.FindOpenStuckStateFor(rows, item.ID, tc.stuck)
			assert.True(t, found)
		})
	}
}

func TestReconcileBouncingItems_CrossRepo(t *testing.T) {
	t.Parallel()
	for author, want := range map[string]domain.BacklogStatus{
		"me":       domain.BacklogStatusDone,
		"stranger": domain.BacklogStatusInProgress,
	} {
		t.Run(author, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			item, repoPath := newCrossRepoItem(t, storage, crossRepoPRURL)
			newTrackedWorkSession(t, storage, item.ID, repoPath, "feat/gutter", "")
			for range 3 {
				for _, to := range []domain.BacklogStatus{domain.BacklogStatusInProgress, domain.BacklogStatusReview} {
					_, err := storage.RawTransitionBacklogItemStatus(ctx, item.ID, to, nil, instance.TriggeredBySystem)
					require.NoError(t, err)
				}
			}
			_, err := storage.RawTransitionBacklogItemStatus(ctx, item.ID, domain.BacklogStatusInProgress, nil, instance.TriggeredBySystem)
			require.NoError(t, err)

			listener := NewBacklogLifecycleListener(storage)
			var checkedURL string
			listener.SetPRPendingCheckerFactory(func(_, prURL string) prPendingChecker {
				checkedURL = prURL
				return &fakePRPendingChecker{merged: true}
			})
			stubPR(listener, github.PRInfo{State: "merged", HeadRef: "feat/gutter", Author: author})

			listener.reconcileBouncingItems(ctx, storage.Repo)

			assert.Equal(t, crossRepoPRURL, checkedURL)
			got, err := storage.GetBacklogItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, string(want), got.Status)
		})
	}
}

// A PR URL read from agent output is recorded for another repo only when it is
// verified as the item's, on both writers.
func TestScrapedPRURL_CrossRepoNeedsOwnership(t *testing.T) {
	t.Parallel()
	writers := map[string]func(*BacklogLifecycleListener, *backlogdto.BacklogItemData, backlogdto.ItemSessionSummary){
		"agent ship": func(l *BacklogLifecycleListener, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) {
			l.SetOneShotShipRunner(&fakeOneShotShipRunner{prURL: crossRepoPRURL})
			l.shipViaAgentOrFallback(context.Background(), item, is)
		},
		"out of band": func(l *BacklogLifecycleListener, _ *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) {
			l.SetEnabled(true)
			l.RecordPRCreatedOutOfBand(context.Background(), is.SessionUUID, crossRepoPRURL, 1785)
		},
		"agent ship with RunOneShot side effect": func(l *BacklogLifecycleListener, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) {
			l.SetEnabled(true)
			l.SetOneShotShipRunner(sideEffectShipRunner{l})
			l.shipViaAgentOrFallback(context.Background(), item, is)
		},
	}
	for writer, write := range writers {
		for name, tc := range map[string]struct {
			author, want, notice string
			findErr              error
		}{
			"own":           {author: "me", want: crossRepoPRURL},
			"stranger":      {author: "stranger", notice: "report_pr_created with override_reason"},
			"lookup failed": {author: "me", findErr: errors.New("boom"), notice: "boom); retry"},
		} {
			t.Run(writer+" "+name, func(t *testing.T) {
				t.Parallel()
				storage, cleanup := createTestStorage(t)
				defer cleanup()
				ctx := context.Background()
				item, is, _ := newCrossRepoReviewItem(t, storage, workAhead)
				empty, zero := "", 0
				item, err := storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrURL: &empty, PrNumber: &zero}, nil)
				require.NoError(t, err)

				listener := NewBacklogLifecycleListener(storage)
				stubSelfLogin(listener, "me")
				listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
					return &github.PRInfo{State: "open", HeadRef: "feat/gutter", Author: tc.author}, tc.findErr
				})
				notifier := &sessiontest.FakeNotifier{}
				listener.SetNotifier(notifier)
				write(listener, item, is)

				got, err := storage.GetBacklogItem(ctx, item.ID)
				require.NoError(t, err)
				assert.Equal(t, tc.want, got.PrURL)
				assert.Equal(t, tc.want != "", got.Status == string(domain.BacklogStatusPRPending))
				if tc.notice == "" {
					return
				}
				require.Equal(t, []string{"PR not recorded"}, notifier.Titles())
				assert.Contains(t, notifier.Calls[0].Message, tc.notice)
				rows, err := storage.Repo.FindOpenStuckStates(ctx)
				require.NoError(t, err)
				if row, held := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonPushFailed); held && tc.findErr == nil {
					assert.False(t, isNonFastForwardRecoverable(row.Context), row.Context)
				}
			})
		}
	}
}

// sideEffectShipRunner records the PR out of band before returning it, as
// SessionService.RunOneShot does.
type sideEffectShipRunner struct{ l *BacklogLifecycleListener }

func (r sideEffectShipRunner) RunOneShotForSession(ctx context.Context, sessionID, _ string, _ int32) (string, error) {
	r.l.RecordPRCreatedOutOfBand(ctx, sessionID, crossRepoPRURL, 1785)
	return crossRepoPRURL, nil
}

func TestAcceptsOutputPR_NilListener(t *testing.T) {
	t.Parallel()
	repoPath := newTestRepoWithRemote(t, "https://github.com/tstapler/stelekit.git")
	var l *BacklogLifecycleListener
	for url, want := range map[string]bool{
		"https://github.com/tstapler/stelekit/pull/1": true,
		crossRepoPRURL: false,
		"https://github.com/git@localhost:o/r/pull/1": false,
		"not-a-url": false,
	} {
		assert.Equal(t, want, l.AcceptsOutputPR(context.Background(), repoPath, "feat/gutter", url), url)
	}
}

// Not parallel: points HOME away from the developer's ssh config.
func TestCrossRepoPR_Origins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for origin, want := range map[string]bool{
		"https://github-work/tstapler/stapler-squad":          true, // aliases are SSH only
		"https://github.com/tstapler/stapler-squad.git":       false,
		"git@github-work:tstapler/stelekit.git":               true,
		"git@github-work:tstapler/stapler-squad.git":          false,
		"git@github.com-work:tstapler/stapler-squad.git":      false,
		"https://x:tok@github.com/tstapler/Stapler-Squad":     false,
		"ssh://git@ssh.github.com:443/tstapler/stapler-squad": false,
		"ssh://git@ssh.github.com:443/tstapler/stelekit":      true,
		"https://gitlab.com/tstapler/stapler-squad.git":       true,
		"git@gitlab.com:tstapler/stapler-squad.git":           true,
		"git@github.com.example.com:tstapler/stapler-squad":   true,
		"https://mirror/tstapler/stapler-squad":               true,
		"/srv/git/tstapler/stapler-squad":                     true,
		"":                                                    true, // no origin remote at all
	} {
		repoPath := t.TempDir()
		runGitTestCmd(t, repoPath, "init", "-q")
		if origin != "" {
			runGitTestCmd(t, repoPath, "remote", "add", "origin", origin)
		}
		_, cross := repopath.CrossRepoPR(crossRepoPRURL, repoPath)
		assert.Equal(t, want, cross, "origin %q", origin)
	}
	_, ok := repopath.PRURLRepo("https://github.com/git@localhost:o/r/pull/1")
	assert.False(t, ok)
}
