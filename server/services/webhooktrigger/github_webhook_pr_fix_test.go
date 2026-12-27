package webhooktrigger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/triggerfireevent"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// requirePersistedOutcome fetches the (assumed single) TriggerFireEvent row for
// deliveryID directly via the ent client — infra.FireEvents.ListByWorkflow can't see
// these rows, since PR-fix outcomes always persist with WorkflowID: nil — and asserts
// its Outcome and that WorkflowID is nil, per the Migration Plan.
func requirePersistedOutcome(t *testing.T, infra *svctest.WebhookTestInfra, deliveryID, wantOutcome string) {
	t.Helper()
	row, err := infra.EntRepo.GetEntClient().TriggerFireEvent.Query().
		Where(triggerfireevent.DeliveryID(deliveryID)).Only(context.Background())
	require.NoError(t, err, "expected exactly one TriggerFireEvent row for delivery_id=%q", deliveryID)
	assert.Equal(t, wantOutcome, row.Outcome)
	assert.Nil(t, row.WorkflowID, "PR-fix rows must carry WorkflowID: nil per the Migration Plan")
}

// requireNoRowPersisted asserts zero TriggerFireEvent rows exist for deliveryID.
func requireNoRowPersisted(t *testing.T, infra *svctest.WebhookTestInfra, deliveryID string) {
	t.Helper()
	exists, err := infra.EntRepo.GetEntClient().TriggerFireEvent.Query().
		Where(triggerfireevent.DeliveryID(deliveryID)).Exist(context.Background())
	require.NoError(t, err)
	assert.False(t, exists, "expected no TriggerFireEvent row for delivery_id=%q", deliveryID)
}

// erroringWorkflowRepo wraps a real WorkflowRepository but fails ListByTriggerType —
// used to distinguish "infra failure listing candidates" (500) from "no candidate's
// secret verified" (401) in verifySignatureForRepo.
type erroringWorkflowRepo struct {
	stagecfg.WorkflowRepository
}

func (e *erroringWorkflowRepo) ListByTriggerType(context.Context, string) ([]*ent.Workflow, error) {
	return nil, errors.New("simulated DB failure")
}

// --- CI-budget-exceeded marker detection (Epic 4.2 Story 4.2.1) ------------

// fakeCheckRunAnnotationsFetcher is the fake test double for checkRunAnnotationsFetcher
// (Task 4.2.1i-a) — this file has no existing fake HTTP client to reuse for the
// check-runs/annotations endpoint, so tests substitute this instead of a real call.
func fakeCheckRunAnnotationsFetcher(annotations []checkRunAnnotation, err error) checkRunAnnotationsFetcher {
	return func(context.Context, string, int64) ([]checkRunAnnotation, error) {
		return annotations, err
	}
}

func TestCheckRunHasBudgetMarker_should_DetectMarkerPrefixOrFailOpenOnFetchError(t *testing.T) {
	tests := []struct {
		name        string
		annotations []checkRunAnnotation
		fetchErr    error
		wantHas     bool
		wantErr     bool
	}{
		{
			name:        "marker-present annotation is detected",
			annotations: []checkRunAnnotation{{Message: "CI-BUDGET-EXCEEDED: test exceeded its 44m soft budget"}},
			wantHas:     true,
		},
		{
			name:        "marker-absent annotation is a genuine failure",
			annotations: []checkRunAnnotation{{Message: "go test failed: TestFoo"}},
			wantHas:     false,
		},
		{
			name:    "no annotations at all is a genuine failure",
			wantHas: false,
		},
		{
			name:     "fetch error propagates so the caller can fail open",
			fetchErr: errors.New("simulated GitHub API failure"),
			wantHas:  false,
			wantErr:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasMarker, err := checkRunHasBudgetMarker(context.Background(), "tstapler/stapler-squad", 42,
				fakeCheckRunAnnotationsFetcher(tt.annotations, tt.fetchErr))
			assert.Equal(t, tt.wantHas, hasMarker)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// fakeWorkflowRunJobsFetcher is the fake test double for workflowRunJobsFetcher
// (Task 4.2.1i-b).
func fakeWorkflowRunJobsFetcher(jobs []workflowRunJob, err error) workflowRunJobsFetcher {
	return func(context.Context, string, int64) ([]workflowRunJob, error) {
		return jobs, err
	}
}

// fakeAnnotationsFetcherPerCheckRun answers checkRunAnnotationsFetcher calls
// per-check-run-id, so workflowRunHasOnlyBudgetFailures's per-job marker check (which
// reuses Task 4.2.1i-a's fake, per Task 4.2.1i-b) can be primed with a mixed
// marked/unmarked set of jobs in a single table-driven case.
func fakeAnnotationsFetcherPerCheckRun(marked map[int64]bool) checkRunAnnotationsFetcher {
	return func(_ context.Context, _ string, checkRunID int64) ([]checkRunAnnotation, error) {
		if marked[checkRunID] {
			return []checkRunAnnotation{{Message: ciBudgetExceededMarker + " test exceeded its budget"}}, nil
		}
		return nil, nil
	}
}

func TestWorkflowRunHasOnlyBudgetFailures_should_RequireEveryFailingJobMarked(t *testing.T) {
	tests := []struct {
		name    string
		jobs    []workflowRunJob
		jobsErr error
		marked  map[int64]bool
		wantHas bool
		wantErr bool
	}{
		{
			name:    "all failing jobs marked -> downgrade to no_match",
			jobs:    []workflowRunJob{{conclusion: "failure", checkRunID: 1}, {conclusion: "timed_out", checkRunID: 2}},
			marked:  map[int64]bool{1: true, 2: true},
			wantHas: true,
		},
		{
			name:    "one unmarked among several failing -> stays actionable",
			jobs:    []workflowRunJob{{conclusion: "failure", checkRunID: 1}, {conclusion: "failure", checkRunID: 2}},
			marked:  map[int64]bool{1: true, 2: false},
			wantHas: false,
		},
		{
			name: "a passing job alongside all-marked failing jobs is ignored -> downgrade",
			jobs: []workflowRunJob{
				{conclusion: "success", checkRunID: 3},
				{conclusion: "failure", checkRunID: 1},
				{conclusion: "cancelled", checkRunID: 2},
			},
			marked:  map[int64]bool{1: true, 2: true},
			wantHas: true,
		},
		{
			name:    "jobs-list fetch error propagates so the caller can fail open",
			jobsErr: errors.New("simulated GitHub API failure"),
			wantHas: false,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasOnlyBudgetFailures, err := workflowRunHasOnlyBudgetFailures(
				context.Background(), "tstapler/stapler-squad", 99,
				fakeWorkflowRunJobsFetcher(tt.jobs, tt.jobsErr),
				fakeAnnotationsFetcherPerCheckRun(tt.marked),
			)
			assert.Equal(t, tt.wantHas, hasOnlyBudgetFailures)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// --- extractPRFixEvent table-driven tests (Story 2.1.2) ---------------------

func TestExtractCheckRunEvent_should_HandleAllActionabilityCases(t *testing.T) {
	repoOnly := map[string]interface{}{"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"}}
	withCheckRun := func(action, conclusion string, prs ...int) map[string]interface{} {
		prList := make([]interface{}, 0, len(prs))
		for _, n := range prs {
			prList = append(prList, map[string]interface{}{"number": float64(n)})
		}
		return map[string]interface{}{
			"action": action,
			"check_run": map[string]interface{}{
				"conclusion":    conclusion,
				"pull_requests": prList,
			},
			"repository": repoOnly["repository"],
		}
	}

	tests := []struct {
		name           string
		payload        map[string]interface{}
		wantActionable bool
		wantPRNumbers  []int
		wantOK         bool
	}{
		{"completed+failure is actionable", withCheckRun("completed", "failure", 189), true, []int{189}, true},
		{"completed+success is not actionable", withCheckRun("completed", "success", 189), false, []int{189}, true},
		{"in_progress (no conclusion) is not actionable", withCheckRun("in_progress", "", 189), false, []int{189}, true},
		{"completed+cancelled IS actionable (CIFailing parity)", withCheckRun("completed", "cancelled", 189), true, []int{189}, true},
		{"completed+neutral is not actionable", withCheckRun("completed", "neutral", 189), false, []int{189}, true},
		{"completed+skipped is not actionable", withCheckRun("completed", "skipped", 189), false, []int{189}, true},
		{"completed+stale is not actionable", withCheckRun("completed", "stale", 189), false, []int{189}, true},
		{"no associated PRs (fork PR) — empty, not an error", withCheckRun("completed", "failure"), true, []int{}, true},
		{"missing repository.full_name -> ok=false", map[string]interface{}{"action": "completed", "check_run": map[string]interface{}{"conclusion": "failure"}}, false, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoFullName, prNumbers, actionable, ok := extractPRFixEvent("check_run", tt.payload)
			assert.Equal(t, tt.wantOK, ok)
			if !tt.wantOK {
				return
			}
			assert.Equal(t, "tstapler/stapler-squad", repoFullName)
			assert.Equal(t, tt.wantActionable, actionable)
			assert.Equal(t, tt.wantPRNumbers, prNumbers)
		})
	}
}

func TestExtractWorkflowRunEvent_should_MirrorCheckRunShape(t *testing.T) {
	payload := map[string]interface{}{
		"action": "completed",
		"workflow_run": map[string]interface{}{
			"conclusion":    "failure",
			"pull_requests": []interface{}{map[string]interface{}{"number": float64(42)}},
		},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	}
	repoFullName, prNumbers, actionable, ok := extractPRFixEvent("workflow_run", payload)
	require.True(t, ok)
	assert.Equal(t, "tstapler/stapler-squad", repoFullName)
	assert.True(t, actionable)
	assert.Equal(t, []int{42}, prNumbers)
}

func TestExtractPullRequestReviewEvent_should_HandleAllStates(t *testing.T) {
	build := func(action, state string) map[string]interface{} {
		return map[string]interface{}{
			"action":       action,
			"review":       map[string]interface{}{"state": state, "user": map[string]interface{}{"login": "some-reviewer"}},
			"pull_request": map[string]interface{}{"number": float64(189)},
			"repository":   map[string]interface{}{"full_name": "tstapler/stapler-squad"},
		}
	}
	tests := []struct {
		name           string
		payload        map[string]interface{}
		wantActionable bool
	}{
		{"submitted+changes_requested is actionable", build("submitted", "changes_requested"), true},
		{"submitted+commented is actionable", build("submitted", "commented"), true},
		{"submitted+approved is not actionable", build("submitted", "approved"), false},
		{"dismissed is not actionable", build("dismissed", "changes_requested"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoFullName, prNumbers, actionable, ok := extractPRFixEvent("pull_request_review", tt.payload)
			require.True(t, ok)
			assert.Equal(t, "tstapler/stapler-squad", repoFullName)
			assert.Equal(t, tt.wantActionable, actionable)
			assert.Equal(t, []int{189}, prNumbers)
		})
	}
	assert.Equal(t, "some-reviewer", extractActorLogin("pull_request_review", build("submitted", "commented")))
}

func TestExtractIssueCommentEvent_should_HandleNonPRIssues(t *testing.T) {
	prComment := map[string]interface{}{
		"action":     "created",
		"issue":      map[string]interface{}{"number": float64(189), "pull_request": map[string]interface{}{"url": "..."}},
		"comment":    map[string]interface{}{"user": map[string]interface{}{"login": "some-human"}},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	}
	repoFullName, prNumbers, actionable, ok := extractPRFixEvent("issue_comment", prComment)
	require.True(t, ok)
	assert.Equal(t, "tstapler/stapler-squad", repoFullName)
	assert.True(t, actionable)
	assert.Equal(t, []int{189}, prNumbers)
	assert.Equal(t, "some-human", extractActorLogin("issue_comment", prComment))

	plainIssueComment := map[string]interface{}{
		"action":     "created",
		"issue":      map[string]interface{}{"number": float64(5)},
		"comment":    map[string]interface{}{"user": map[string]interface{}{"login": "some-human"}},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	}
	_, _, actionable, ok = extractPRFixEvent("issue_comment", plainIssueComment)
	require.True(t, ok)
	assert.False(t, actionable, "a plain-issue comment (no issue.pull_request) must not be actionable")
}

// --- selfLoginCache tests (Story 2.2.1, ADR-001) ----------------------------

func TestSelfLoginCache_should_ReturnCachedLogin_When_CacheIsFresh(t *testing.T) {
	cache := newSelfLoginCache()
	cache.mu.Lock()
	cache.entries[""] = selfLoginCacheEntry{login: "stapler-squad-bot", fetchedAt: time.Now()}
	cache.mu.Unlock()

	assert.Equal(t, "stapler-squad-bot", cache.Get(context.Background(), ""))
}

func TestSelfLoginCache_should_NotSuppressAnything_When_CacheEmpty(t *testing.T) {
	cache := newSelfLoginCache()
	cache.mu.Lock()
	// fresh cached empty result — fails open, no live lookup needed
	cache.entries[""] = selfLoginCacheEntry{login: "", fetchedAt: time.Now()}
	cache.mu.Unlock()

	got := cache.Get(context.Background(), "")
	assert.Equal(t, "", got, "empty cached login must never equal a real actor login, so the self-filter never suppresses")
}

// --- handlePRFixEvent tests (Story 2.1.3, 2.3.2, 3.3.1) ---------------------

// fakePRFixEventRouter is a test double for PRFixEventRouter.
type fakePRFixEventRouter struct {
	mu    sync.Mutex
	calls []struct {
		repoFullName string
		host         string
		prNumber     int
	}
	matched bool
	err     error
}

func (f *fakePRFixEventRouter) TriggerPRFixForEvent(_ context.Context, repo github.RepoRef, prNumber int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, struct {
		repoFullName string
		host         string
		prNumber     int
	}{repo.String(), repo.Host(), prNumber})
	return f.matched, f.err
}

// The router must be told which host a delivery came from.
func TestEventRepoRef(t *testing.T) {
	t.Parallel()
	for htmlURL, want := range map[string]string{
		"":                            "github.com/o/r#1",
		"https://github.com/o/r":      "github.com/o/r#1",
		"https://ghe.example.com/o/r": "ghe.example.com/o/r#1",
	} {
		payload := map[string]interface{}{"repository": map[string]interface{}{"html_url": htmlURL}}
		assert.Equal(t, github.LinkKey(want), eventRepoRef(payload, "O/R").PRKey(1), htmlURL)
	}
	assert.False(t, eventRepoRef(nil, "not-a-full-name").IsValid())
}

func (f *fakePRFixEventRouter) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// spyPollerInvalidator is a test double for GitHubPollerInvalidator (Task
// 5.3.1f), recording each (repoFullName, prNumber) it was invalidated for so
// tests can assert its per-PR-number call shape matches TriggerPRFixForEvent's
// own loop.
type spyPollerInvalidator struct {
	mu    sync.Mutex
	calls []struct {
		repoFullName string
		prNumber     int
	}
	reopened []struct {
		repoFullName string
		prNumber     int
	}
}

func (s *spyPollerInvalidator) InvalidateForEvent(_ context.Context, repoFullName string, prNumber int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, struct {
		repoFullName string
		prNumber     int
	}{repoFullName, prNumber})
}

func (s *spyPollerInvalidator) InvalidateForReopened(_ context.Context, repoFullName string, prNumber int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reopened = append(s.reopened, struct {
		repoFullName string
		prNumber     int
	}{repoFullName, prNumber})
}

func (s *spyPollerInvalidator) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func doPRFixEventRequest(t *testing.T, h *GitHubWebhookHandler, eventType string, body []byte, deliveryID, sigHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/github", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", eventType)
	if deliveryID != "" {
		req.Header.Set("X-GitHub-Delivery", deliveryID)
	}
	if sigHeader != "" {
		req.Header.Set("X-Hub-Signature-256", sigHeader)
	}
	rec := httptest.NewRecorder()
	h.Handle(rec, req)
	return rec
}

func checkRunFailureBody(t *testing.T) []byte {
	t.Helper()
	return jsonBody(t, map[string]interface{}{
		"action": "completed",
		"check_run": map[string]interface{}{
			"conclusion":    "failure",
			"pull_requests": []interface{}{map[string]interface{}{"number": float64(189)}},
		},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	})
}

func TestHandlePRFixEvent_should_Return200WithNoAuditRow_When_FeatureFlagDisabled(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	// pr_event_webhooks left unset (default false); webhook_triggers is on so Handle
	// reaches the event-type branch.
	newGitHubPushWorkflow(t, infra, "gh-1", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-flag-off", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, router.callCount(), "router must never be called while the flag is off")
	requireNoRowPersisted(t, infra, "delivery-flag-off")
}

// TestHandlePRFixEvent_should_LogPrEventWebhooksOffWarningOnce_When_MultipleDeliveriesReceived
// is Task 5.3.1h's unit test for the pre-mortem P2 #4 warning (Task 5.3.1g):
// pr_event_webhooks being off must log exactly once across many deliveries,
// not spam one line per delivery.
func TestHandlePRFixEvent_should_LogPrEventWebhooksOffWarningOnce_When_MultipleDeliveriesReceived(t *testing.T) {
	// captureLogs holds slogDefaultMu for the test's duration (see the comment on
	// slogDefaultMu in autonomous_orchestration_service_test.go) — not t.Parallel().
	buf := svctest.CaptureLogs(t)
	infra := svctest.NewWebhookTestInfra(t)
	// pr_event_webhooks left unset (default false); webhook_triggers is on so Handle
	// reaches handlePRFixEvent's early return.
	newGitHubPushWorkflow(t, infra, "gh-warn-once", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, nil, nil)

	body := checkRunFailureBody(t)
	rec1 := doPRFixEventRequest(t, h, "check_run", body, "delivery-warn-1", sign("s3cr3t", body))
	rec2 := doPRFixEventRequest(t, h, "check_run", body, "delivery-warn-2", sign("s3cr3t", body))
	rec3 := doPRFixEventRequest(t, h, "check_run", body, "delivery-warn-3", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec1.Code)
	assert.Equal(t, http.StatusOK, rec2.Code)
	assert.Equal(t, http.StatusOK, rec3.Code)
	assert.Equal(t, 1, strings.Count(buf.String(), "pr_event_webhooks is disabled"),
		"the warning must log exactly once across multiple deliveries, not per-delivery")
}

func TestHandlePRFixEvent_should_CallRouterAndPersistFiredSuccess_When_DeliveryActionableAndMatched(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-2", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-fired", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, router.callCount())
	assert.Equal(t, "tstapler/stapler-squad", router.calls[0].repoFullName)
	assert.Equal(t, 189, router.calls[0].prNumber)
	requirePersistedOutcome(t, infra, bodyDeliveryKey(body), "fired_success")
}

func TestHandlePRFixEvent_should_RouteTheDeliveryHost_When_PayloadNamesOne(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-host", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := jsonBody(t, map[string]interface{}{
		"action": "completed",
		"check_run": map[string]interface{}{
			"conclusion":    "failure",
			"pull_requests": []interface{}{map[string]interface{}{"number": float64(189)}},
		},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad", "html_url": "https://ghe.example.com/tstapler/stapler-squad"},
	})
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-host", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, router.callCount())
	assert.Equal(t, "ghe.example.com", router.calls[0].host)
}

// TestHandlePRFixEvent_should_CallInvalidateForEventOncePerPRNumber_When_CheckRunEventReceived
// is Task 5.3.1f's integration test: a verified check_run delivery for a
// tracked PR must also invoke GitHubPollerInvalidator, as a second consumer of
// the same event alongside PRFixEventRouter — same per-PR-number loop shape.
func TestHandlePRFixEvent_should_CallInvalidateForEventOncePerPRNumber_When_CheckRunEventReceived(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-invalidate-1", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	invalidator := &spyPollerInvalidator{}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, invalidator)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-invalidate", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, invalidator.callCount())
	assert.Equal(t, "tstapler/stapler-squad", invalidator.calls[0].repoFullName)
	assert.Equal(t, 189, invalidator.calls[0].prNumber)
}

// TestHandlePRFixEvent_should_SkipInvalidatorCall_When_NotConfigured verifies a
// nil GitHubPollerInvalidator (the default in most other tests, and a real
// possibility in production per NewGitHubWebhookHandler's doc comment) is
// skipped rather than panicking.
func TestHandlePRFixEvent_should_SkipInvalidatorCall_When_NotConfigured(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-invalidate-2", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-no-invalidator", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code, "a nil invalidator must never surface as a 5xx")
	requirePersistedOutcome(t, infra, bodyDeliveryKey(body), "fired_success")
}

// TestHandlePRFixEvent_should_NotReprocess_When_SameDeliveryIDRedelivered is the
// regression test for the review-verdict gap: since PR-fix TriggerFireEvent rows
// carry WorkflowID: nil, the (workflow_id, delivery_id) unique index the push path's
// dedup relies on cannot distinguish two nil-workflow rows sharing a delivery_id
// (NULL != NULL) — a GitHub redelivery must still be recognized as a duplicate via
// ExistsByDeliveryID before ever reaching the router a second time.
func TestHandlePRFixEvent_should_NotReprocess_When_SameDeliveryIDRedelivered(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-9", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec1 := doPRFixEventRequest(t, h, "check_run", body, "delivery-redelivered", sign("s3cr3t", body))
	require.Equal(t, http.StatusOK, rec1.Code)
	require.Equal(t, 1, router.callCount())

	rec2 := doPRFixEventRequest(t, h, "check_run", body, "delivery-redelivered", sign("s3cr3t", body))
	assert.Equal(t, http.StatusOK, rec2.Code)
	assert.Equal(t, 1, router.callCount(), "a redelivery of the same X-GitHub-Delivery ID must not call the router a second time")
}

func TestHandlePRFixEvent_should_PersistFiredFailed_When_PRFixRouterIsNilConfigured(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-3", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, nil, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-no-router", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code, "a router-wiring gap must never surface as a 5xx")
	requirePersistedOutcome(t, infra, bodyDeliveryKey(body), "fired_failed")
}

func TestHandlePRFixEvent_should_PersistNoMatchWithoutCallingRouter_When_DeliveryNotActionable(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-4", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := jsonBody(t, map[string]interface{}{
		"action": "completed",
		"check_run": map[string]interface{}{
			"conclusion":    "success",
			"pull_requests": []interface{}{map[string]interface{}{"number": float64(189)}},
		},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	})
	// Deliberately no/garbage signature — a non-actionable delivery must short-circuit
	// BEFORE signature verification (Story 2.3.2's cost-ordering note).
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-healthy", "")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, router.callCount())
	requirePersistedOutcome(t, infra, "delivery-healthy", "no_match")
}

func TestHandlePRFixEvent_should_Return401AndRecordRejected_When_WorkflowSecretEmpty(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	_, err := infra.WorkflowRepo.Create(context.Background(), stagecfg.WorkflowCreateInput{
		Slug:                   "gh-5",
		Name:                   "GH Push Trigger",
		Command:                "base instructions",
		TriggerType:            "github_push",
		GitHubRepo:             "tstapler/stapler-squad",
		GitHubBranch:           "main",
		WebhookSecretEncrypted: "", // empty — decryptWorkflowSecret must early-return
		PromptTemplate:         "x",
		Enabled:                svctest.BoolPtr(true),
	})
	require.NoError(t, err)
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-empty-secret", "sha256=whatever")

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, 0, router.callCount())
}

func TestHandlePRFixEvent_should_Return500NotUnauthorized_When_CandidateLookupErrors(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-8", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(&erroringWorkflowRepo{WorkflowRepository: infra.WorkflowRepo}, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-lookup-error", sign("s3cr3t", body))

	assert.Equal(t, http.StatusInternalServerError, rec.Code, "an infra failure listing candidates must surface as 500, not be misreported as an invalid signature")
	assert.Equal(t, 0, router.callCount())
}

func TestHandlePRFixEvent_should_NeverApplySelfFilter_When_EventTypeIsCheckRunOrWorkflowRun(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-6", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
	// Prime the self-login cache to something that would match if extractActorLogin
	// were (incorrectly) consulted for check_run — it never has an actor field, so this
	// only proves the filter path isn't reached, not that it's bypassed.
	h.selfLogin.mu.Lock()
	h.selfLogin.entries[""] = selfLoginCacheEntry{login: "irrelevant", fetchedAt: time.Now()}
	h.selfLogin.mu.Unlock()

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-checkrun-selffilter", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, router.callCount(), "check_run must never be suppressed by the self-actor filter")
}

func TestHandlePRFixEvent_should_SuppressActionable_When_CommentAuthorIsSelf(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-7", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
	h.selfLogin.mu.Lock()
	h.selfLogin.entries[""] = selfLoginCacheEntry{login: "stapler-squad-bot", fetchedAt: time.Now()}
	h.selfLogin.mu.Unlock()

	body := jsonBody(t, map[string]interface{}{
		"action":     "created",
		"issue":      map[string]interface{}{"number": float64(189), "pull_request": map[string]interface{}{"url": "..."}},
		"comment":    map[string]interface{}{"user": map[string]interface{}{"login": "stapler-squad-bot"}},
		"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	})
	rec := doPRFixEventRequest(t, h, "issue_comment", body, "delivery-self-comment", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, router.callCount(), "a comment from this instance's own GitHub identity must be suppressed")
}

// TestHandle_should_DispatchWorkflowRunAndPullRequestReviewToHandlePRFixEvent closes a
// coverage gap: every other handlePRFixEvent test drives it via check_run/issue_comment,
// leaving Handle's dispatch switch untested for its other two case labels.
func TestHandle_should_DispatchWorkflowRunAndPullRequestReviewToHandlePRFixEvent(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-10", "s3cr3t", "tstapler/stapler-squad", "main", "x")

	t.Run("workflow_run", func(t *testing.T) {
		router := &fakePRFixEventRouter{matched: true}
		h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
		body := jsonBody(t, map[string]interface{}{
			"action": "completed",
			"workflow_run": map[string]interface{}{
				"conclusion":    "failure",
				"pull_requests": []interface{}{map[string]interface{}{"number": float64(189)}},
			},
			"repository": map[string]interface{}{"full_name": "tstapler/stapler-squad"},
		})
		rec := doPRFixEventRequest(t, h, "workflow_run", body, "delivery-workflow-run", sign("s3cr3t", body))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, 1, router.callCount())
	})

	t.Run("pull_request_review", func(t *testing.T) {
		router := &fakePRFixEventRouter{matched: true}
		h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
		body := jsonBody(t, map[string]interface{}{
			"action":       "submitted",
			"review":       map[string]interface{}{"state": "changes_requested", "user": map[string]interface{}{"login": "some-reviewer"}},
			"pull_request": map[string]interface{}{"number": float64(189)},
			"repository":   map[string]interface{}{"full_name": "tstapler/stapler-squad"},
		})
		rec := doPRFixEventRequest(t, h, "pull_request_review", body, "delivery-pr-review", sign("s3cr3t", body))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, 1, router.callCount())
	})
}

// TestHandle_should_Return200NoAuditRow_When_EventTypeIsUnrecognized covers the
// dispatch switch's default branch (e.g. GitHub's own "ping" delivery on webhook
// setup) — no signature verification or persistence, just a trivial 200.
func TestHandle_should_Return200NoAuditRow_When_EventTypeIsUnrecognized(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-11", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	rec := doPRFixEventRequest(t, h, "ping", []byte(`{"zen":"hello"}`), "delivery-ping", "")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, router.callCount())
	requireNoRowPersisted(t, infra, "delivery-ping")
}

// --- Webhook-delivery-staleness metric (Epic 5.4 Task 5.4.1c) -------------

// TestWebhookLastDelivery_should_UpdateTimestamp_When_DeliveryVerified is Task
// 5.4.1c's positive case: a verified (signature-checked, actionable, non-self)
// check_run delivery must advance lastPRFixDeliveryUnixNano["check_run"].
func TestWebhookLastDelivery_should_UpdateTimestamp_When_DeliveryVerified(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-staleness-1", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	before := lastPRFixDeliveryUnixNano["check_run"].Load()

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-staleness-verified", sign("s3cr3t", body))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, router.callCount(), "sanity check: delivery must actually have been verified and routed")
	after := lastPRFixDeliveryUnixNano["check_run"].Load()
	assert.Greater(t, after, before, "a verified delivery must advance the last-seen timestamp")
	assert.WithinDuration(t, time.Now(), time.Unix(0, after), 5*time.Second)
}

// TestWebhookLastDelivery_should_NotUpdateTimestamp_When_SignatureInvalid is Task
// 5.4.1c's negative case: a rejected (bad-signature) delivery never reaches the
// verified-delivery boundary, so it must not move the timestamp.
func TestWebhookLastDelivery_should_NotUpdateTimestamp_When_SignatureInvalid(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-staleness-2", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	before := lastPRFixDeliveryUnixNano["check_run"].Load()

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-staleness-badsig", sign("wrong-secret", body))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Equal(t, 0, router.callCount())
	after := lastPRFixDeliveryUnixNano["check_run"].Load()
	assert.Equal(t, before, after, "a rejected (bad-signature) delivery must not advance the last-seen timestamp")
}

// TestWebhookLastDelivery_should_NotUpdateTimestamp_When_PREventWebhooksDisabled is
// Task 5.4.1c's other negative case: pr_event_webhooks off short-circuits before
// signature verification even runs, so this must not advance the timestamp either.
func TestWebhookLastDelivery_should_NotUpdateTimestamp_When_PREventWebhooksDisabled(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	// pr_event_webhooks left unset (default false).
	newGitHubPushWorkflow(t, infra, "gh-staleness-3", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)

	before := lastPRFixDeliveryUnixNano["check_run"].Load()

	body := checkRunFailureBody(t)
	rec := doPRFixEventRequest(t, h, "check_run", body, "delivery-staleness-flagoff", sign("s3cr3t", body))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 0, router.callCount())
	after := lastPRFixDeliveryUnixNano["check_run"].Load()
	assert.Equal(t, before, after, "a delivery accepted only because pr_event_webhooks is off must not advance the last-seen timestamp")
}

// --- helpers -----------------------------------------------------------

func jsonBody(t *testing.T, v map[string]interface{}) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func pullRequestEventBody(t *testing.T, action string) []byte {
	t.Helper()
	return jsonBody(t, map[string]interface{}{
		"action":       action,
		"pull_request": map[string]interface{}{"number": float64(189)},
		"repository":   map[string]interface{}{"full_name": "tstapler/stapler-squad"},
	})
}

func TestHandlePullRequestEvent_should_InvalidateForReopened_When_ReopenedDeliveryVerified(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	newGitHubPushWorkflow(t, infra, "gh-reopen-1", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	invalidator := &spyPollerInvalidator{}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, &fakePRFixEventRouter{}, invalidator)

	body := pullRequestEventBody(t, "reopened")
	rec := doPRFixEventRequest(t, h, "pull_request", body, "delivery-reopen", sign("s3cr3t", body))

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, invalidator.reopened, 1)
	assert.Equal(t, "tstapler/stapler-squad", invalidator.reopened[0].repoFullName)
	assert.Equal(t, 189, invalidator.reopened[0].prNumber)
	assert.Zero(t, invalidator.callCount(), "reopened must not go through the plain event path")
}

func TestHandlePullRequestEvent_should_NotInvalidate_When_BadSignatureOrOtherAction(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	newGitHubPushWorkflow(t, infra, "gh-reopen-2", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	invalidator := &spyPollerInvalidator{}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, &fakePRFixEventRouter{}, invalidator)

	body := pullRequestEventBody(t, "reopened")
	rec := doPRFixEventRequest(t, h, "pull_request", body, "d1", sign("wrong", body))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	other := pullRequestEventBody(t, "opened")
	rec = doPRFixEventRequest(t, h, "pull_request", other, "d2", sign("s3cr3t", other))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, invalidator.reopened)
}
