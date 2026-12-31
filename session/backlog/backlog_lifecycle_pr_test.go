package backlog

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/markerstore"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// TestBacklogItemLink locks in the deep-link shape pushAndCreatePR and
// buildFallbackPRBody rely on to point a reviewer at the backlog item's
// detail view (web-app's `/backlog?item=` route).
func TestBacklogItemLink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		baseURL string
		itemID  string
		want    string
	}{
		{
			name:    "plain base URL and UUID",
			baseURL: "http://localhost:8543",
			itemID:  "b608ab1e-b86e-4130-8879-7328cd363063",
			want:    "http://localhost:8543/backlog?item=b608ab1e-b86e-4130-8879-7328cd363063",
		},
		{
			name:    "empty base URL",
			baseURL: "",
			itemID:  "b608ab1e-b86e-4130-8879-7328cd363063",
			want:    "/backlog?item=b608ab1e-b86e-4130-8879-7328cd363063",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, backlogItemLink(tt.baseURL, tt.itemID))
		})
	}
}

// TestBuildFallbackPRBody covers buildFallbackPRBody's pure composition of a
// PR body from the backlog item's own data: the item's description, a
// clickable deep link back to the backlog item, and an optional "## Test
// plan" checklist derived from acceptance criteria.
func TestBuildFallbackPRBody(t *testing.T) {
	t.Parallel()

	origin := PRFooterOrigin{BaseURL: "https://ssq.example.com", HostID: testHostID, Hostname: "onyx.lan"}
	const itemID = "b608ab1e-b86e-4130-8879-7328cd363063"
	wantLink := "Backlog item: https://ssq.example.com/backlog?item=b608ab1e-b86e-4130-8879-7328cd363063"

	tests := []struct {
		name           string
		item           *backlogdto.BacklogItemData
		wantContains   []string
		wantNotContain []string
	}{
		{
			name: "no acceptance criteria — no test plan section",
			item: &backlogdto.BacklogItemData{
				ID:          itemID,
				Description: "Fixes the flaky retry loop in the push remediation path.",
			},
			wantContains: []string{
				"## Summary",
				"Fixes the flaky retry loop in the push remediation path.",
				wantLink,
			},
			wantNotContain: []string{"## Test plan"},
		},
		{
			name: "acceptance criteria present — test plan checklist with mixed statuses",
			item: &backlogdto.BacklogItemData{
				ID:          itemID,
				Description: "Adds a deep link to the fallback PR body.",
				AcceptanceCriteria: mustSerializeAcCriteria(t, []domain.AcCriterion{
					{Index: 0, Text: "Body contains the backlog item link", Status: domain.AcStatusDone},
					{Index: 1, Text: "Body contains the description", Status: domain.AcStatusPending},
				}),
			},
			wantContains: []string{
				"## Summary",
				"Adds a deep link to the fallback PR body.",
				wantLink,
				"## Test plan",
				"- [x] Body contains the backlog item link",
				"- [ ] Body contains the description",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := buildFallbackPRBody(tt.item, origin, "")
			for _, want := range tt.wantContains {
				require.Contains(t, got, want)
			}
			for _, notWant := range tt.wantNotContain {
				require.NotContains(t, got, notWant)
			}
		})
	}
}

// TestBuildFallbackPRBody_SanitizesDescription confirms the description is
// routed through sanitizeField (HTML stripped, long text truncated) rather
// than dropped into the body verbatim.
func TestBuildFallbackPRBody_SanitizesDescription(t *testing.T) {
	t.Parallel()

	item := &backlogdto.BacklogItemData{
		ID:          "b608ab1e-b86e-4130-8879-7328cd363063",
		Description: "<script>alert(1)</script>" + strings.Repeat("a", 2000),
	}

	got := buildFallbackPRBody(item, PRFooterOrigin{BaseURL: "https://ssq.example.com"}, "")

	require.NotContains(t, got, "<script>")
	require.Contains(t, got, "[truncated]")
}

var testHostID = func() hostclaim.HostID {
	id, err := hostclaim.ParseHostID("host_01ARZ3NDEKTSV4RRFFQ69G5FAV")
	if err != nil {
		panic(err)
	}
	return id
}()

// TestPRFooter_AlwaysIdentifiesItemAndHost covers the footer's purpose: from
// any machine the owner can tell which instance and item a PR came from, with
// a clickable https link only when a non-loopback address is known.
func TestPRFooter_AlwaysIdentifiesItemAndHost(t *testing.T) {
	t.Parallel()

	item := &backlogdto.BacklogItemData{ID: "b608ab1e-b86e-4130-8879-7328cd363063"}
	tests := []struct {
		name         string
		origin       PRFooterOrigin
		wantContains []string
		wantLink     bool
	}{
		{
			name:   "link, hostname and host ID",
			origin: PRFooterOrigin{BaseURL: "https://onyx.lan:8444", HostID: testHostID, Hostname: "onyx.lan"},
			wantContains: []string{
				"Backlog item: https://onyx.lan:8444/backlog?item=" + item.ID,
				"ssq://onyx.lan/backlog/v1/" + item.ID,
				testHostID.String(),
			},
			wantLink: true,
		},
		{
			name:   "no base URL falls back to text-only with host ID in the ssq link",
			origin: PRFooterOrigin{HostID: testHostID},
			wantContains: []string{
				"Backlog item: " + item.ID,
				"ssq://" + testHostID.String() + "/backlog/v1/" + item.ID,
				testHostID.String(),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := prFooter(tt.origin, item)
			for _, want := range tt.wantContains {
				require.Contains(t, got, want)
			}
			require.Equal(t, tt.wantLink, strings.Contains(got, "https://"))
			require.NotContains(t, got, "127.0.0.1")
			require.NotContains(t, got, "localhost")

			prov, ok := session.ParsePRProvenanceComment(got)
			require.True(t, ok, "footer must be readable by ParsePRProvenanceComment")
			require.Equal(t, testHostID, prov.HostID)
			require.Equal(t, item.ID, prov.ItemID)
		})
	}
}

func TestPRFooter_WithoutHostStillNamesItem(t *testing.T) {
	t.Parallel()

	got := prFooter(PRFooterOrigin{}, &backlogdto.BacklogItemData{ID: "abc"})
	require.Equal(t, "Backlog item: abc\n", got)
}

func TestBuildFallbackPRBody_TextOnlyFooter_WhenNoBaseURL(t *testing.T) {
	t.Parallel()

	item := &backlogdto.BacklogItemData{ID: "b608ab1e-b86e-4130-8879-7328cd363063", Description: "Fixes the thing."}
	got := buildFallbackPRBody(item, PRFooterOrigin{HostID: testHostID}, "")

	require.Contains(t, got, "Backlog item: "+item.ID)
	require.Contains(t, got, testHostID.String())
	require.NotContains(t, got, "/backlog?item=")
	require.NotContains(t, got, "http")
}

func TestAppendBacklogFooter(t *testing.T) {
	t.Parallel()

	item := &backlogdto.BacklogItemData{ID: "b608ab1e-b86e-4130-8879-7328cd363063"}
	origin := PRFooterOrigin{BaseURL: "https://ssq.example.com", HostID: testHostID, Hostname: "onyx.lan"}
	got := appendBacklogFooter("## Summary\n\nBody text.\n\n", origin, item, "")

	require.True(t, strings.HasPrefix(got, "## Summary\n\nBody text.\n\nBacklog item: https://ssq.example.com/backlog?item="+item.ID))
	require.Contains(t, got, testHostID.String())
}

func TestNonLoopbackBaseURL(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, in, want string }{
		{"public https", "https://ssq.example.com", "https://ssq.example.com"},
		{"trailing slash trimmed", "https://ssq.example.com/", "https://ssq.example.com"},
		{"lan hostname with port", "https://onyx.lan:8444", "https://onyx.lan:8444"},
		{"lan IP", "http://192.168.1.5:8543", "http://192.168.1.5:8543"},
		{"empty", "", ""},
		{"localhost", "http://localhost:8543", ""},
		{"loopback v4", "http://127.0.0.1:8543", ""},
		{"loopback v6", "http://[::1]:8543", ""},
		{"unspecified", "http://0.0.0.0:8543", ""},
		{"no scheme", "ssq.example.com", ""},
		{"custom scheme", "ssq://host/backlog", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, NonLoopbackBaseURL(tt.in))
		})
	}
}

func TestListenerPRFooterOrigin(t *testing.T) {
	t.Parallel()

	l := &BacklogLifecycleListener{}
	require.Equal(t, PRFooterOrigin{}, l.getPRFooterOrigin(), "unset fns must yield an empty origin")

	l.SetDashboardBaseURLFn(func() string { return "http://127.0.0.1:8543" })
	require.Equal(t, "", l.getPRFooterOrigin().BaseURL, "loopback must be dropped")

	l.SetDashboardBaseURLFn(func() string { return "https://ssq.example.com" })
	l.SetHostRefFn(func() (hostclaim.HostID, string) { return testHostID, "onyx.lan" })
	require.Equal(t, PRFooterOrigin{BaseURL: "https://ssq.example.com", HostID: testHostID, Hostname: "onyx.lan"}, l.getPRFooterOrigin())
}

func mustSerializeAcCriteria(t *testing.T, criteria []domain.AcCriterion) domain.AcCriteriaJSON {
	t.Helper()
	serialized, err := domain.SerializeAcCriteria(criteria)
	require.NoError(t, err)
	return serialized
}

// failingCIListener wires a listener over a still-CI-failing PR and returns it
// with its stamped-capable notifier and fix spawner.
func failingCIListener(t *testing.T, storage *session.Storage, prNumber int) (*BacklogLifecycleListener, *autoRemediatingNotifier, *backlogdto.BacklogItemData) {
	t.Helper()
	item := newPRPendingTestItem(t, storage, prNumber)
	listener := NewBacklogLifecycleListener(storage)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{
		status: &git.PRStatus{CIFailing: true, FeedbackText: "## Failing CI checks\n- build FAILED\n"},
	})
	listener.SetPRFixSpawner(&fakePRFixSpawner{})
	n := &autoRemediatingNotifier{}
	listener.SetNotifier(n)
	return listener, n, item
}

// T-AR-01: the first sighting of a PR that needs a fix publishes the WARNING
// through the auto-remediating (stamped) path, exactly once.
func TestPRNeedsAttention_ShouldStampAutoRemediating_WhenWarningPublishedAtBackoffGate(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	listener, n, _ := failingCIListener(t, storage, 9301)

	listener.ReconcilePRPending(context.Background(), storage.Repo)
	listener.ReconcilePRPending(context.Background(), storage.Repo)

	assert.Equal(t, []string{"PR needs attention"}, n.stamped, "one stamped WARNING on first sighting, none on the next tick")
	assert.Empty(t, n.Titles(), "the automation-is-acting WARNING must not also go out unstamped")
}

// T-AR-02: when the automation gives up (the fifth attempt parks the row), the
// escalation is a plain, UNSTAMPED notification, so it counts as a pending
// decision and the stamped WARNING never masks it.
func TestPRNeedsAttention_ShouldHaveUnstampedEscalation_WhenAutomationFails(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	listener, n, item := failingCIListener(t, storage, 9302)
	er := storage.Repo

	for attempt := 1; attempt <= 5; attempt++ {
		listener.ReconcilePRPending(context.Background(), er)
		backdateNextRemediationAt(t, er, item.ID, domain.StuckReasonPRNeedsFix, time.Now().Add(-time.Second))
	}

	assert.Equal(t, []string{"PR needs attention"}, n.stamped)
	require.Equal(t, []string{"Auto-rework paused"}, n.Titles(), "the dead-end escalation goes through plain Notify")
	assert.True(t, n.Calls[0].Urgent, "the escalation is urgent")
	assert.EqualValues(t, 8, n.Calls[0].NotificationType)
}

// newPreflightFixture is newPushAndCreatePRTestFixture with a real git repo
// whose origin remote resolves to tstapler/stapler-squad.
func newPreflightFixture(t *testing.T, storage *session.Storage) (*backlogdto.BacklogItemData, backlogdto.ItemSessionSummary) {
	t.Helper()
	ctx := context.Background()
	repoDir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "https://github.com/tstapler/stapler-squad.git"},
	} {
		cmd := safeexec.CommandContext(ctx, "git", args...)
		cmd.Dir = repoDir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "Preflight item", AcceptanceCriteria: `[]`, Priority: 1,
		Status: string(domain.BacklogStatusReview), RepoPath: repoDir,
	})
	require.NoError(t, err)
	sessionUUID := uuid.New().String()
	is, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: sessionUUID, SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	inst := newTestInstance("preflight-" + sessionUUID[:8])
	inst.UUID = sessionUUID
	inst.GitManager().Worktree = git.NewGitWorktreeFromStorage(repoDir, repoDir+"/../wt", "preflight-test", "backlog/preflight-test", "abc123")
	require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
	return item, backlogdto.ItemSessionSummary{ID: is.ID, SessionUUID: sessionUUID, BacklogItemID: item.ID}
}

type preflightHarness struct {
	listener *BacklogLifecycleListener
	notifier *sessiontest.FakeNotifier
	creator  *fakePRCreator
	now      time.Time
	fetches  int32
}

func newPreflightHarness(storage *session.Storage, cached func() (github.RepoSettingsResult, bool)) *preflightHarness {
	h := &preflightHarness{
		listener: NewBacklogLifecycleListener(storage),
		notifier: &sessiontest.FakeNotifier{},
		creator:  &fakePRCreator{createURL: "https://github.com/tstapler/stapler-squad/pull/1", createNumber: 1},
		now:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	h.listener.SetNotifier(h.notifier)
	h.listener.SetPRCreatorFactory(func(_, _, _, _, _ string) prCreator { return h.creator })
	h.listener.preflightNowFn = func() time.Time { return h.now }
	h.listener.SetRepoSettingsSeam(RepoSettingsSeam{
		Cached: func(github.RepoRef) (github.RepoSettingsResult, bool) { return cached() },
		Fetch: func(ctx context.Context, _ github.RepoRef) github.RepoSettingsResult {
			if github.GitHubCallOriginFrom(ctx) == github.OriginBacklogSync {
				atomic.AddInt32(&h.fetches, 1)
			}
			return github.RepoSettingsResult{}
		},
	})
	return h
}

func (h *preflightHarness) infoCalls() []sessiontest.FakeNotifierCall {
	var out []sessiontest.FakeNotifierCall
	for _, c := range h.notifier.Calls {
		if c.NotificationType == autoMergePreflightType {
			out = append(out, c)
		}
	}
	return out
}

// autoMergeOff is a cached OK result whose allow_auto_merge is false.
var autoMergeOff = github.RepoSettingsResult{Status: github.RepoSettingsOK}

func TestPushAndCreatePR_Preflight_OncePerRepoPer24h(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	h := newPreflightHarness(storage, func() (github.RepoSettingsResult, bool) { return autoMergeOff, true })

	var firstItemID string
	for i := 0; i < 5; i++ {
		item, is := newPreflightFixture(t, storage)
		if i == 0 {
			firstItemID = item.ID
		}
		h.creator.createCalled = false
		h.listener.pushAndCreatePR(context.Background(), item, is)
		require.True(t, h.creator.createCalled, "PR creation is never blocked")
	}
	info := h.infoCalls()
	require.Len(t, info, 1, "exactly one preflight in 24h")
	c := info[0]
	assert.False(t, c.Urgent)
	assert.False(t, c.Important)
	assert.Equal(t, firstItemID, c.RecipientID)
	assert.Contains(t, c.Message, "tstapler/stapler-squad")
	assert.Contains(t, c.Message, "PR will still be created")
	assert.NotContains(t, strings.ToLower(c.Message), "unknown")
	assert.NotContains(t, c.Message, "allow_auto_merge")

	key := "automerge-off:github.com/tstapler/stapler-squad"
	assert.False(t, h.listener.claimPreflight(key), "still inside the window")
	h.now = h.now.Add(25 * time.Hour)
	assert.True(t, h.listener.claimPreflight(key), "claim reopens after 24h")
}

func TestPushAndCreatePR_Preflight_SuppressesAutoMergeFailureNoticeForThatPR(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	h := newPreflightHarness(storage, func() (github.RepoSettingsResult, bool) { return autoMergeOff, true })
	h.creator.autoMergeErr = errors.New("auto-merge is not enabled")

	item, is := newPreflightFixture(t, storage)
	h.listener.pushAndCreatePR(context.Background(), item, is)
	assert.Len(t, h.infoCalls(), 1)
	assert.NotContains(t, h.notifier.Titles(), "Auto-merge not enabled", "one message for this PR")

	item2, is2 := newPreflightFixture(t, storage)
	h.listener.pushAndCreatePR(context.Background(), item2, is2)
	assert.Len(t, h.infoCalls(), 1, "preflight deduped for the repo")
	assert.Contains(t, h.notifier.Titles(), "Auto-merge not enabled", "existing notice is the single message for the second PR")
}

func TestPushAndCreatePR_Preflight_ColdCacheWarmsInBackgroundAndSendsNothing(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	h := newPreflightHarness(storage, func() (github.RepoSettingsResult, bool) { return github.RepoSettingsResult{}, false })

	item, is := newPreflightFixture(t, storage)
	h.listener.pushAndCreatePR(context.Background(), item, is)
	h.listener.preflightWarmWG.Wait()
	assert.EqualValues(t, 1, atomic.LoadInt32(&h.fetches), "one warm-up carrying the background call origin")
	assert.True(t, h.creator.createCalled)
	assert.Empty(t, h.infoCalls())
}

func TestPushAndCreatePR_Preflight_SilentWhenUndetermined(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	h := newPreflightHarness(storage, func() (github.RepoSettingsResult, bool) {
		return github.RepoSettingsResult{Status: github.RepoSettingsError, Reason: "timeout"}, true
	})
	item, is := newPreflightFixture(t, storage)
	h.listener.pushAndCreatePR(context.Background(), item, is)
	assert.Empty(t, h.infoCalls(), "failure to determine the setting sends nothing")
}

// Story 1.5.7b: under Enforce an operator human_approval gate on pr_pending->done
// holds a merged PR's item at pr_pending, the gate reports the denial for the
// registered caller, the reconcile raises no "status update failed" notification,
// and the first tick after the gate is satisfied moves the item to done.
func TestReconcilePRPending_Enforce_OperatorGateHoldsMergedPRThenMovesToDoneWhenSatisfied(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	addGateToSeededEdge(t, h.repo.Client, h.cfg, domain.BacklogStatusPRPending, domain.BacklogStatusDone, domain.GateKindHumanApproval, nil)
	item := newPRPendingTestItem(t, h.storage, 9701)
	newTrackedWorkSession(t, h.storage, item.ID, item.RepoPath, "backlog/sess-gate-merge", "")

	notifier := &sessiontest.FakeNotifier{}
	listener := NewBacklogLifecycleListener(h.storage)
	listener.SetNotifier(notifier)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{merged: true})
	stubMatchingPRByNumberFinder(listener, "backlog/sess-gate-merge")

	for tick := 1; tick <= 2; tick++ {
		listener.ReconcilePRPending(ctx, h.repo)
		require.Equal(t, string(domain.BacklogStatusPRPending), h.status(t, item.ID), "tick %d", tick)
	}
	reports := h.rep.snapshot()
	require.Len(t, reports, 2)
	for _, r := range reports {
		assert.Equal(t, domain.CallerReconcilePRPendingMerge, r.caller)
		assert.Equal(t, backlogdto.DeniedOperatorGate, r.reason)
	}
	for _, c := range notifier.Calls {
		assert.NotEqual(t, "Status update failed after work completed", c.Title, "the gate's report is the only notification")
	}

	sessDisableGates(t, h)
	listener.ReconcilePRPending(ctx, h.repo)
	assert.Equal(t, string(domain.BacklogStatusDone), h.status(t, item.ID))
}

func TestRecordOrphanedAgentPR_GatedReviewToPRPending_DeniedByGateWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	addGateToSeededEdge(t, h.repo.Client, h.cfg, domain.BacklogStatusReview, domain.BacklogStatusPRPending, domain.GateKindHumanApproval, nil)
	item := h.newItem(t, domain.BacklogStatusReview)
	listener := NewBacklogLifecycleListener(h.storage)
	pr := &github.PRInfo{HTMLURL: "https://github.com/o/r/pull/77", Number: 77}

	err := listener.recordOrphanedAgentPR(ctx, item.ID, pr, "found")
	require.ErrorIs(t, err, domain.ErrGateNotSatisfied)
	require.True(t, domain.IsGateDenial(err))
	got, err := h.storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReview), got.Status)
	assert.Zero(t, got.PrNumber)
	require.Len(t, h.rep.snapshot(), 1)
	assert.Equal(t, domain.CallerOrphanedAgentPR, h.rep.snapshot()[0].caller)

	sessDisableGates(t, h)
	require.NoError(t, listener.recordOrphanedAgentPR(ctx, item.ID, pr, "found"))
	got, err = h.storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusPRPending), got.Status)
	assert.Equal(t, 77, got.PrNumber)
}

func TestRecordOrphanedAgentPR_ItemNoLongerInReview_IsAPreconditionSkipNotAReassignment(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeOff)
	item := h.newItem(t, domain.BacklogStatusInProgress)
	listener := NewBacklogLifecycleListener(h.storage)

	err := listener.recordOrphanedAgentPR(context.Background(), item.ID, &github.PRInfo{HTMLURL: "https://github.com/o/r/pull/78", Number: 78}, "found")

	require.ErrorIs(t, err, domain.ErrPreconditionFailed)
	assert.Equal(t, string(domain.BacklogStatusInProgress), h.status(t, item.ID))
}

func TestPRBodies_ClosingKeyword(t *testing.T) {
	t.Parallel()
	const issue = "https://github.com/acme/widget/issues/42"
	tests := []struct {
		name, externalURL, remote string
		wantCloses                bool
	}{
		{"same repo", issue, "https://github.com/acme/widget.git", true},
		{"cross repo", issue, "https://github.com/other/project.git", false},
		{"no external URL", "", "https://github.com/acme/widget.git", false},
		{"remote unknown", issue, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			item := &backlogdto.BacklogItemData{ID: "item-1", Description: "Fix it.", ExternalURL: tt.externalURL}
			bodies := map[string]string{
				"fallback": buildFallbackPRBody(item, PRFooterOrigin{}, tt.remote),
				"drafted":  appendBacklogFooter("## Summary\n\nBody.\n", PRFooterOrigin{}, item, tt.remote),
			}
			for path, body := range bodies {
				if tt.wantCloses {
					require.Contains(t, body, "Closes #42", path)
					require.NotContains(t, body, "Closes "+issue, path+": must be the bare #N form")
				} else {
					require.NotContains(t, body, "Closes", path)
					require.NotContains(t, body, "Related:", path)
				}
			}
		})
	}
}

// triggerValuesFor returns the pr_fix_trigger marker values stored for itemID, oldest first.
func triggerValuesFor(t *testing.T, er *session.EntRepository, itemID string) []string {
	t.Helper()
	got, err := er.ListFlowMarkersForItem(context.Background(), itemID, markerstore.FlowMarkerPRFixTrigger,
		time.Unix(0, 0), time.Now().Add(100*365*24*time.Hour))
	require.NoError(t, err)
	vals := make([]string, 0, len(got))
	for _, m := range got {
		vals = append(vals, m.Value)
	}
	return vals
}

func TestPrFixReopen_should_RecordTriggerOnce_When_PollerDecidesFix(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item := newPRPendingTestItem(t, storage, 9301)
	er := storage.Repo
	clk := newFakeMarkerClock()
	er.SetMarkerClock(clk.Now)

	listener := NewBacklogLifecycleListener(storage)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{
		status: &git.PRStatus{CIFailing: true, FeedbackText: "CI failed"},
	})
	listener.SetPRFixSpawner(&fakePRFixSpawner{})

	for i := 0; i < 5; i++ {
		listener.ReconcilePRPending(ctx, er)
	}
	assert.Equal(t, []string{markerstore.PRFixTriggerCI}, triggerValuesFor(t, er, item.ID), "thrash ticks dedupe to one record")

	overridePRPendingChecker(t, listener, &fakePRPendingChecker{
		status: &git.PRStatus{HasConflicts: true, FeedbackText: "## Merge conflict\n"},
	})
	listener.ReconcilePRPending(ctx, er)
	assert.Equal(t, []string{markerstore.PRFixTriggerCI, markerstore.PRFixTriggerConflict}, triggerValuesFor(t, er, item.ID), "changed trigger value is written immediately")

	clk.Advance(markerstore.TriggerRecordMinInterval)
	listener.ReconcilePRPending(ctx, er)
	assert.Equal(t, []string{markerstore.PRFixTriggerCI, markerstore.PRFixTriggerConflict, markerstore.PRFixTriggerConflict}, triggerValuesFor(t, er, item.ID))
}

func TestPrFixReopen_should_RecordMixed_When_AllFlagsSet(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item := newPRPendingTestItem(t, storage, 9302)
	er := storage.Repo

	listener := NewBacklogLifecycleListener(storage)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{
		status: &git.PRStatus{CIFailing: true, HasConflicts: true, HasBlockingReviews: true, FeedbackText: "all"},
	})
	listener.SetPRFixSpawner(&fakePRFixSpawner{})

	listener.ReconcilePRPending(ctx, er)
	assert.Equal(t, []string{markerstore.PRFixTriggerMixed}, triggerValuesFor(t, er, item.ID))
}

func TestPrFixReopen_should_RecordClosedTriggerWithoutCountingUnknown_When_PRClosedWithoutMerge(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	item := newPRPendingTestItem(t, storage, 9303)
	er := storage.Repo

	listener := NewBacklogLifecycleListener(storage)
	overridePRPendingChecker(t, listener, &fakePRPendingChecker{status: &git.PRStatus{IsClosed: true}})
	listener.SetPRFixSpawner(&fakePRFixSpawner{})

	before := markerstore.PRFixTriggerUnknownCount()
	listener.ReconcilePRPending(ctx, er)
	assert.Equal(t, []string{markerstore.PRFixTriggerClosed}, triggerValuesFor(t, er, item.ID))
	assert.Equal(t, before, markerstore.PRFixTriggerUnknownCount(), "closed branch must not move the unknown counter")
}

type recordingMergeHold struct {
	held     bool
	deferred []int
	disarmed []int
	// comesOnAfter turns the hold on after that many Held calls; 0 never.
	comesOnAfter, asked int
}

func (h *recordingMergeHold) Held(github.RepoRef) bool {
	h.asked++
	return h.held || (h.comesOnAfter > 0 && h.asked > h.comesOnAfter)
}
func (h *recordingMergeHold) Disarm(_ context.Context, _ github.RepoRef, number int) {
	h.disarmed = append(h.disarmed, number)
}
func (h *recordingMergeHold) Defer(_ github.RepoRef, number int) {
	h.deferred = append(h.deferred, number)
}

func TestDeferAutoMergeIfHeld_should_DeferOnlyWhileHeld(t *testing.T) {
	t.Parallel()
	const prURL = "https://github.com/o/r/pull/7"
	l := &BacklogLifecycleListener{}
	assert.False(t, l.deferAutoMergeIfHeld("", prURL, 7), "no hold wired")

	hold := &recordingMergeHold{}
	l.SetMergeHold(hold)
	assert.False(t, l.deferAutoMergeIfHeld("", prURL, 7))
	assert.Empty(t, hold.deferred)

	hold.held = true
	assert.True(t, l.deferAutoMergeIfHeld("", prURL, 7))
	assert.Equal(t, []int{7}, hold.deferred)

	noRemote := t.TempDir()
	assert.True(t, l.deferAutoMergeIfHeld(noRemote, "not a url", 8), "an unresolved repository is still held")
	l.disarmIfHeld(context.Background(), noRemote, "not a url", 8)
	assert.Equal(t, []int{7}, hold.deferred, "nothing to record without a repository")
	assert.Empty(t, hold.disarmed)
}

func TestMergeHoldTargets_should_CoverSecondaryPRs_Workspaces_And_SharedPRs(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	newItem := func(title string, status domain.BacklogStatus, repoPath string) string {
		item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: title, Status: string(status), RepoPath: repoPath})
		require.NoError(t, err)
		return item.ID
	}
	setPR := func(itemID, repo string, number int) {
		url := fmt.Sprintf("https://github.com/o/%s/pull/%d", repo, number)
		require.NoError(t, storage.SetItemPRFieldsWithLink(ctx, itemID, url, number, domain.AttachSourcePRCreationService))
	}

	multi := newItem("multi", domain.BacklogStatusPRPending, "")
	setPR(multi, "primary", 1)
	ref, err := domain.NewPRRef("github.com", "o", "secondary", 2)
	require.NoError(t, err)
	_, err = storage.Repo.UpsertSessionPR(ctx, domain.ItemPROwner(multi), ref,
		domain.PRLink{Role: domain.PRRoleFollowup, Source: domain.AttachSourceManual})
	require.NoError(t, err)

	workspace := t.TempDir()
	runGitTestCmd(t, workspace, "init")
	runGitTestCmd(t, workspace, "remote", "add", "origin", "https://github.com/o/workspace.git")
	newItem("unpushed", domain.BacklogStatusInProgress, workspace)

	setPR(newItem("finished", domain.BacklogStatusArchived, ""), "shared", 3)
	setPR(newItem("retry", domain.BacklogStatusPRPending, ""), "shared", 3)

	targets, err := NewBacklogLifecycleListener(storage).MergeHoldTargets(ctx)
	require.NoError(t, err)

	prs := map[string]bool{}
	for _, pr := range targets.PRs {
		prs[fmt.Sprintf("%s#%d", pr.Repo.Repo(), pr.Number)] = pr.Active
	}
	assert.Equal(t, map[string]bool{"primary#1": true, "secondary#2": true, "shared#3": true}, prs)
	assert.Len(t, targets.PRs, 3, "a shared PR is listed once")
	repos := make([]string, 0, len(targets.Repos))
	for _, r := range targets.Repos {
		repos = append(repos, r.Repo())
	}
	assert.ElementsMatch(t, []string{"primary", "secondary", "shared", "workspace"}, repos)
}

func TestMergeHoldTargets_should_MarkOnlyOpenItemsActive(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	for i, status := range []domain.BacklogStatus{domain.BacklogStatusPRPending, domain.BacklogStatusArchived} {
		number := i + 1
		repoName := fmt.Sprintf("r%d", number)
		item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: repoName, Status: string(status)})
		require.NoError(t, err)
		prURL := fmt.Sprintf("https://github.com/o/%s/pull/%d", repoName, number)
		require.NoError(t, storage.SetItemPRFieldsWithLink(ctx, item.ID, prURL, number, domain.AttachSourcePRCreationService))
	}

	targets, err := NewBacklogLifecycleListener(storage).MergeHoldTargets(ctx)
	require.NoError(t, err)

	active := map[string]bool{}
	for _, pr := range targets.PRs {
		active[pr.Repo.Repo()] = pr.Active
	}
	assert.Equal(t, map[string]bool{"r1": true, "r2": false}, active)
	require.Len(t, targets.Repos, 1, "only open work has its default branch watched")
	assert.Equal(t, "r1", targets.Repos[0].Repo())
}
