package backlogsvc

// End-to-end epic lifecycle: the real BacklogService, headless triage path and MCP tool
// handlers. Only the model is scripted (it calls the tools as the planner session) and only the
// session creator is a mock.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/backlogmisc"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
)

const (
	e2eWait       = 30 * time.Second
	e2eTick       = 10 * time.Millisecond
	plannerResult = `{"summary":"decomposed","suggestions":[],"acceptance_criteria":[{"index":0,"text":"e2e: make e2e","status":"pending"}]}`
)

// scriptedPlanner stands in for the model of a headless planner run.
type scriptedPlanner struct {
	mu      sync.Mutex
	prompts []string
	script  func(run int, planner context.Context) error
	h       *epicE2E
}

func (p *scriptedPlanner) CallBlocking(_ context.Context, _ headless.FeatureKey, _, prompt string, _ headless.CallOptions, _ headless.CostSink) (string, error) {
	p.mu.Lock()
	p.prompts = append(p.prompts, prompt)
	run := len(p.prompts)
	p.mu.Unlock()
	ctx, err := p.h.openSessionCtx(p.h.epicID(), instance.SessionRoleTriage)
	if err != nil {
		return "", err
	}
	if err := p.script(run, ctx); err != nil {
		return "", err
	}
	return plannerResult, nil
}

func (p *scriptedPlanner) runs() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.prompts)
}

func (p *scriptedPlanner) prompt(run int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.prompts[run-1]
}

type epicE2E struct {
	t        *testing.T
	svc      *BacklogService
	creator  *mockSessionCreator
	planner  *scriptedPlanner
	tools    *mcpserver.MCPServer
	bus      *events.EventBus
	repo     string
	finished chan string
	enabled  *atomic.Bool // the running service's epic_items_enabled

	mu sync.Mutex
	id string
}

func newEpicE2E(t *testing.T) *epicE2E {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(1024)
	storage.SetItemChangePublisher(&backlogmisc.BacklogItemEventPublisher{Bus: bus})
	repo := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repo)
	h := &epicE2E{t: t, creator: &mockSessionCreator{}, bus: bus, repo: repo, finished: make(chan string, 64)}
	h.planner = &scriptedPlanner{h: h, script: func(int, context.Context) error { return nil }}
	h.boot(storage)
	return h
}

// boot builds a service over storage, as a server start does.
func (h *epicE2E) boot(storage *session.Storage) {
	svc := NewBacklogService(storage, h.creator, &config.Config{MaxConcurrentBacklogWorkItems: 20}, nil, nil, nil)
	enabled := new(atomic.Bool)
	enabled.Store(true)
	h.enabled = enabled
	svc.epicItemsFlag = enabled.Load
	svc.SetHeadlessPool(h.planner)
	svc.SetEventBus(h.bus)
	svc.SetTriageCompleteHook(func(id string) { h.finished <- id })
	ctx, cancel := context.WithCancel(context.Background())
	exited := svc.StartEpicSubscriber(ctx, h.bus)
	h.t.Cleanup(func() {
		cancel()
		<-exited
		svc.Shutdown()
	})
	h.svc = svc
	h.tools = mcpserver.NewMCPServer("epic-e2e", "1")
	set := backlogtools.New(backlogtools.Deps{Storage: storage, BacklogSvc: svc, EventBus: h.bus, EnabledCheck: func() bool { return true }})
	set.RegisterBacklog(h.tools)
	set.RegisterGuidance(h.tools)
}

func (h *epicE2E) epicID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.id
}

// openSessionCtx is the MCP context of the item's open session of role, with a verified identity.
func (h *epicE2E) openSessionCtx(itemID, role string) (context.Context, error) {
	sessions, err := h.svc.storage.ListItemSessions(context.Background(), itemID)
	if err != nil {
		return nil, err
	}
	for _, s := range sessions {
		if s.Role == role && s.EndedAt == nil {
			return mcpkit.WithVerifiedSessionUUID(mcpkit.WithSessionUUID(context.Background(), s.SessionUUID), s.SessionUUID), nil
		}
	}
	return nil, errors.New("no open " + role + " session on " + itemID)
}

func (h *epicE2E) tool(ctx context.Context, name string, args map[string]any) string {
	req := mcpgo.CallToolRequest{}
	req.Params.Name, req.Params.Arguments = name, args
	res, err := h.tools.GetTool(name).Handler(ctx, req)
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(mcpgo.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

// addChild calls create_backlog_item as the planner and returns the new child's ID.
func (h *epicE2E) addChild(planner context.Context, title, subtype string, boundary string, dependsOn ...string) (string, error) {
	deps := make([]any, len(dependsOn))
	for i, d := range dependsOn {
		deps[i] = d
	}
	out := h.tool(planner, "create_backlog_item", map[string]any{
		"title": title, "parent_id": h.epicID(), "item_subtype": subtype, "file_boundaries": []any{boundary},
		"acceptance_criteria": []any{title + " works"}, "depends_on": deps,
	})
	id := h.childID(title)
	if id == "" || !strings.Contains(out, "Created backlog item") {
		return "", errors.New("create_backlog_item: " + out)
	}
	return id, nil
}

func (h *epicE2E) childID(title string) string {
	children, err := h.svc.storage.Repo.ListEpicChildren(context.Background(), h.epicID())
	if err != nil {
		return ""
	}
	for _, c := range children {
		if c.Title == title {
			return c.ID
		}
	}
	return ""
}

// standardPlan is a valid first decomposition: contract, tracer bullet and one slice.
func (h *epicE2E) standardPlan(planner context.Context) error {
	contract, err := h.addChild(planner, "contract", epicplan.SubtypeContract, "api")
	if err != nil {
		return err
	}
	if _, err := h.addChild(planner, "tracer", epicplan.SubtypeTracerBullet, "cmd"); err != nil {
		return err
	}
	_, err = h.addChild(planner, "slice", epicplan.SubtypeSlice, "feature", contract)
	return err
}

// createEpic creates the epic through the owner's RPC, which starts the planner.
func (h *epicE2E) createEpic() string {
	h.t.Helper()
	// The planner may start before the RPC returns, so it waits on the ID.
	h.mu.Lock()
	resp, err := h.svc.CreateBacklogItem(context.Background(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "big feature", Description: "do it all", RepoPath: h.repo, ItemType: epicplan.ItemTypeEpic,
	}))
	if err == nil {
		h.id = resp.Msg.Item.Id
	}
	h.mu.Unlock()
	require.NoError(h.t, err)
	require.True(h.t, resp.Msg.TriageTriggered, "creating an epic starts its planner")
	return h.id
}

func (h *epicE2E) waitPlannerFinished() {
	h.t.Helper()
	select {
	case <-h.finished:
	case <-time.After(e2eWait):
		h.t.Fatal("planner run did not finish")
	}
}

func (h *epicE2E) item(id string) *backlogdto.BacklogItemData {
	h.t.Helper()
	item, err := h.svc.storage.GetBacklogItem(context.Background(), id)
	require.NoError(h.t, err)
	return item
}

func (h *epicE2E) child(title string) *backlogdto.BacklogItemData {
	h.t.Helper()
	id := h.childID(title)
	require.NotEmpty(h.t, id, "child %q", title)
	return h.item(id)
}

func (h *epicE2E) integration() *backlogdto.BacklogItemData {
	h.t.Helper()
	id := h.item(h.epicID()).IntegrationChildID
	require.NotEmpty(h.t, id)
	return h.item(id)
}

func (h *epicE2E) waitStatus(id string, status domain.BacklogStatus, why string) {
	h.t.Helper()
	require.Eventually(h.t, func() bool { return h.item(id).Status == string(status) }, e2eWait, e2eTick, "%s (is %s)", why, h.item(id).Status)
}

func (h *epicE2E) waitValidated(version int) {
	h.t.Helper()
	require.Eventually(h.t, func() bool {
		epic := h.item(h.epicID())
		return epic.PlanValidatedVersion == version && epic.Status == string(domain.BacklogStatusReady) && !h.svc.epicFlow.Busy(epic.ID)
	}, e2eWait, e2eTick, "plan_version %d is validated after the planner run", version)
}

// approve is the owner approving the epic's plan in the UI.
func (h *epicE2E) approve() error {
	_, err := h.svc.ApprovePlan(middleware.ContextWithOwnerSession(context.Background()), connect.NewRequest(&sessionv1.ApprovePlanRequest{ItemId: h.epicID()}))
	return err
}

func (h *epicE2E) sweep() {
	h.t.Helper()
	require.NoError(h.t, h.svc.DequeueNextQueuedItems(context.Background()))
}

func (h *epicE2E) toReview(id string) {
	h.t.Helper()
	h.waitStatus(id, domain.BacklogStatusInProgress, "the item was dispatched")
	_, err := h.svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: id, TargetStatus: "review"}))
	require.NoError(h.t, err)
}

// finish stands in for a child's work and review: the owner accepts it.
func (h *epicE2E) finish(id string) {
	h.t.Helper()
	h.toReview(id)
	reason := "verified by the test owner"
	_, err := h.svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: id, TargetStatus: "done", OverrideReason: reason}))
	require.NoError(h.t, err)
}

func (h *epicE2E) escalations() []*domain.GuidanceRequestData {
	h.t.Helper()
	pending, _, _, err := h.svc.storage.ListPendingGuidanceRequests(context.Background(), domain.RequestScopeBacklogItem, h.epicID(), 0)
	require.NoError(h.t, err)
	var out []*domain.GuidanceRequestData
	for _, p := range pending {
		if strings.HasPrefix(p.QuestionText, epicplan.EscalationPrefix) {
			out = append(out, p)
		}
	}
	return out
}

func (h *epicE2E) answer(id, text string) {
	h.t.Helper()
	ok, err := h.svc.storage.AnswerGuidanceRequest(context.Background(), uuid.MustParse(id), text)
	require.NoError(h.t, err)
	require.True(h.t, ok)
}

// plannedAndApproved runs the first planner to a validated, owner-approved epic.
func (h *epicE2E) plannedAndApproved() {
	h.t.Helper()
	h.createEpic()
	h.waitPlannerFinished()
	h.waitValidated(1)
	require.NoError(h.t, h.approve())
	h.waitStatus(h.child("contract").ID, domain.BacklogStatusInProgress, "approval dispatches the first wave")
	h.waitStatus(h.child("tracer").ID, domain.BacklogStatusInProgress, "approval dispatches the first wave")
}

func TestEpicE2E_should_PlanDispatchInOrderAndClose(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.createEpic()
	h.waitPlannerFinished()

	// No sweep has run: the planner's own completion validates the plan and promotes every child.
	h.waitValidated(1)
	for _, id := range []string{h.child("contract").ID, h.child("tracer").ID, h.child("slice").ID, h.integration().ID} {
		assert.Equal(t, "ready", h.item(id).Status, "%s must leave idea or nothing can ever dispatch it", h.item(id).Title)
	}
	h.sweep()
	assert.Empty(t, h.creator.calls, "nothing dispatches before the owner approves the epic plan")

	require.NoError(t, h.approve())
	contract, tracer, slice := h.child("contract").ID, h.child("tracer").ID, h.child("slice").ID
	h.waitStatus(contract, domain.BacklogStatusInProgress, "first wave")
	h.waitStatus(tracer, domain.BacklogStatusInProgress, "first wave")
	assert.Equal(t, "ready", h.item(slice).Status)

	h.finish(contract)
	h.waitStatus(slice, domain.BacklogStatusInProgress, "the slice starts when its contract is done")
	check := h.integration().ID
	h.finish(tracer)
	h.finish(slice)
	assert.Equal(t, "ready", h.item(h.epicID()).Status, "the epic waits for its integration check")

	h.finish(check)
	h.waitStatus(h.epicID(), domain.BacklogStatusDone, "a passed integration check closes the epic")
}

func TestEpicE2E_should_NeverDispatchAPartialPlan_When_PlannerFails(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(run int, planner context.Context) error {
		if run == 1 {
			if _, err := h.addChild(planner, "contract", epicplan.SubtypeContract, "api"); err != nil {
				return err
			}
		}
		return errors.New("model crashed")
	}
	h.createEpic()
	h.waitPlannerFinished()
	contract := h.child("contract").ID

	require.Error(t, h.approve(), "an unvalidated plan cannot be approved")
	for run := 2; run <= 3; run++ {
		h.sweep()
		h.waitPlannerFinished()
		assert.Equal(t, run, h.planner.runs(), "the sweep retries a failed planner")
	}
	require.Eventually(t, func() bool { return !h.svc.epicFlow.Busy(h.epicID()) }, e2eWait, e2eTick)
	h.sweep()
	require.Len(t, h.escalations(), 1, "repeated failures go to the owner")
	h.sweep()
	assert.Equal(t, 3, h.planner.runs())
	assert.Empty(t, h.creator.calls)
	assert.NotEqual(t, "in_progress", h.item(contract).Status)
}

func TestEpicE2E_should_HoldApprovedChildren_When_OwnerRetriagesAndPlannerFails(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(run int, planner context.Context) error {
		if run == 1 {
			return h.standardPlan(planner)
		}
		if _, err := h.addChild(planner, "half-planned", epicplan.SubtypeSlice, "x"); err != nil {
			return err
		}
		return errors.New("model crashed")
	}
	h.plannedAndApproved()
	contract, slice := h.child("contract").ID, h.child("slice").ID

	_, err := h.svc.TriggerTriage(context.Background(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: h.epicID()}))
	require.NoError(t, err)
	h.waitPlannerFinished()
	epic := h.item(h.epicID())
	assert.False(t, epic.PlanApproved, "a new planner run withdraws the earlier approval")
	assert.NotEqual(t, epic.PlanVersion, epic.PlanValidatedVersion)

	h.finish(contract)
	require.Eventually(t, func() bool { return !h.svc.epicFlow.Busy(h.epicID()) }, e2eWait, e2eTick)
	assert.NotEqual(t, "in_progress", h.item(slice).Status, "an unblocked slice waits for the plan")
}

func TestEpicE2E_should_ReplanOnceForAmbiguity_And_RetryAFailedReplan(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(run int, planner context.Context) error {
		switch run {
		case 1:
			return h.standardPlan(planner)
		case 2:
			return errors.New("model crashed")
		}
		return nil
	}
	h.plannedAndApproved()
	contract, slice := h.child("contract").ID, h.child("slice").ID
	var worker context.Context
	require.Eventually(t, func() bool {
		ctx, err := h.openSessionCtx(contract, instance.SessionRoleWork)
		worker = ctx
		return err == nil
	}, e2eWait, e2eTick, "the dispatched child has a work session")
	ask := func(text string, ambiguous bool) {
		out := h.tool(worker, "create_guidance_request", map[string]any{
			"scope": "backlog-item", "item_id": contract, "question_type": "short-answer",
			"question_text": text, "criteria_ambiguity": ambiguous,
		})
		require.NotContains(t, out, "ERR_", out)
	}

	ask("which port should the server use?", false)
	assert.Equal(t, 1, h.item(h.epicID()).PlanVersion, "an ordinary question does not re-plan the epic")

	ask("what does done mean?", true)
	h.waitPlannerFinished()
	ask("what does done mean?", true)
	assert.Equal(t, 2, h.item(h.epicID()).PlanVersion)
	assert.Empty(t, h.escalations(), "a retried identical question is not a second ambiguity")
	require.Eventually(t, func() bool { return !h.svc.epicFlow.Busy(h.epicID()) }, e2eWait, e2eTick)
	assert.False(t, h.svc.IsRetriagePointless(context.Background(), h.epicID()),
		"the orphan reconciler must not write off a failed re-plan because the epic's text is unchanged")

	h.sweep()
	h.waitPlannerFinished()
	assert.Equal(t, 3, h.planner.runs(), "the failed re-plan is retried")
	h.waitValidated(2)
	h.finish(contract)
	assert.Equal(t, "ready", h.item(slice).Status, "a revised plan needs the owner's approval again")
	require.NoError(t, h.approve())
	h.waitStatus(slice, domain.BacklogStatusInProgress, "approved revision dispatches")
}

func TestEpicE2E_should_ValidateAfterRestart_And_NotCloseUnvalidated(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	first := h.enabled
	h.planner.script = func(_ int, planner context.Context) error {
		if err := h.standardPlan(planner); err != nil {
			return err
		}
		first.Store(false) // the process "dies" before validating: this service stops acting on epics
		return nil
	}
	h.createEpic()
	h.waitPlannerFinished()
	h.waitStatus(h.epicID(), domain.BacklogStatusReady, "the planner result was persisted")
	require.Zero(t, h.item(h.epicID()).PlanValidatedVersion)

	require.ErrorIs(t, h.svc.storage.Repo.CheckEpicDoneGate(context.Background(), h.epicID()), backlogdto.ErrIntegrationCheckPending,
		"an epic without a validated plan and check cannot be done")

	h.boot(h.svc.storage)
	h.sweep()
	h.waitValidated(1)
	assert.Equal(t, 1, h.planner.runs(), "a finished planner run is validated, not repeated")
	assert.Equal(t, "ready", h.child("slice").Status)
	assert.NotEmpty(t, h.integration().ID)
}

func TestEpicE2E_should_KeepRejectedPlanHeld_And_SendTheAnswerToThePlanner(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(run int, planner context.Context) error {
		switch run {
		case 1:
			_, err := h.addChild(planner, "lonely", epicplan.SubtypeSlice, "x")
			return err
		case 4:
			contract, err := h.addChild(planner, "contract", epicplan.SubtypeContract, "api")
			if err != nil {
				return err
			}
			if _, err := h.addChild(planner, "tracer", epicplan.SubtypeTracerBullet, "cmd"); err != nil {
				return err
			}
			out := h.tool(planner, "add_backlog_item_dependency", map[string]any{"blocker_item_id": contract, "blocked_item_id": h.childID("lonely")})
			if !strings.Contains(out, "Added") {
				return errors.New(out)
			}
		}
		return nil
	}
	h.createEpic()
	h.waitPlannerFinished() // run 1: invalid
	h.waitPlannerFinished() // run 2: still invalid, escalates
	require.Eventually(t, func() bool { return len(h.escalations()) == 1 && !h.svc.epicFlow.Busy(h.epicID()) }, e2eWait, e2eTick)

	_, err := h.svc.storage.CancelGuidanceRequest(context.Background(), uuid.MustParse(h.escalations()[0].ID), "dismissed")
	require.NoError(t, err)
	require.Error(t, h.approve(), "dismissing the question does not accept the plan")
	h.sweep()
	require.Len(t, h.escalations(), 1, "the rejected plan is asked about again")
	assert.Empty(t, h.creator.calls)

	h.answer(h.escalations()[0].ID, "add a contract child first")
	h.sweep()
	h.waitPlannerFinished() // run 3: the answer's re-plan, still invalid
	assert.Contains(t, h.planner.prompt(3), "add a contract child first", "the owner's answer reaches the planner")
	h.waitPlannerFinished() // run 4: valid
	h.waitValidated(h.item(h.epicID()).PlanVersion)
}

func TestEpicE2E_should_VerifyAgain_When_ReplannedAfterTheCheckPassed(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(run int, planner context.Context) error {
		if run == 1 {
			return h.standardPlan(planner)
		}
		_, err := h.addChild(planner, "late", epicplan.SubtypeSlice, "late", h.childID("contract"))
		return err
	}
	h.plannedAndApproved()
	contract, tracer, slice, check := h.child("contract").ID, h.child("tracer").ID, h.child("slice").ID, h.integration().ID
	h.finish(contract)
	h.finish(tracer)
	h.finish(slice)
	h.waitStatus(check, domain.BacklogStatusInProgress, "the check starts")
	// A rejected cycle opens an escalation, which keeps the epic from closing when the check passes.
	_, err := h.svc.AddBacklogItemDependency(context.Background(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{BlockerItemId: check, BlockedItemId: contract}))
	require.Error(t, err)
	require.Len(t, h.escalations(), 1)
	h.finish(check)
	h.sweep()
	require.Equal(t, "ready", h.item(h.epicID()).Status, "an open escalation holds the epic open")

	h.answer(h.escalations()[0].ID, "add the missing late slice")
	h.sweep()
	h.waitPlannerFinished()
	h.waitValidated(2)
	assert.NotEqual(t, check, h.integration().ID, "a check that passed before the re-plan is replaced")
	assert.Equal(t, "ready", h.item(h.epicID()).Status)

	require.NoError(t, h.approve())
	h.finish(h.child("late").ID)
	assert.Equal(t, "ready", h.item(h.epicID()).Status, "the new check has not passed yet")
	h.finish(h.integration().ID)
	h.waitStatus(h.epicID(), domain.BacklogStatusDone, "the revised epic closes on its new check")
}

func TestEpicE2E_should_FixAndRerun_When_IntegrationCheckFails(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.plannedAndApproved()
	contract, tracer, slice, check := h.child("contract").ID, h.child("tracer").ID, h.child("slice").ID, h.integration().ID
	for id, files := range map[string]string{contract: `[{"path":"api/a.go"}]`, tracer: `[{"path":"cmd/b.go"}]`, check: `[{"path":"api/a.go"}]`} {
		_, err := h.svc.storage.UpdateBacklogItem(context.Background(), id, backlogdto.BacklogItemUpdate{ShippedFileStats: &files}, nil)
		require.NoError(t, err)
	}
	h.finish(contract)
	h.finish(tracer)
	h.finish(slice)
	h.toReview(check)

	require.NoError(t, h.svc.AutoReopenAfterFailedReview(context.Background(), check))
	fix := h.child("Fix integration failure from: contract")
	assert.Equal(t, h.epicID(), fix.ParentID, "the fix item is held to the epic's rules")
	assert.Empty(t, fix.PipelineMode, "a fix item is not planned")
	h.sweep()
	h.finish(fix.ID)

	h.waitStatus(check, domain.BacklogStatusInProgress, "the check runs again after the fix")
	h.finish(check)
	h.waitStatus(h.epicID(), domain.BacklogStatusDone, "the epic closes after the re-run passes")
}

func TestEpicE2E_should_EscalateUnattributedFailureAsEpicEscalation(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.plannedAndApproved()
	check := h.integration().ID
	h.finish(h.child("contract").ID)
	h.finish(h.child("tracer").ID)
	h.finish(h.child("slice").ID)
	h.toReview(check)

	require.NoError(t, h.svc.AutoReopenAfterFailedReview(context.Background(), check))
	require.Len(t, h.escalations(), 1, "the failure pauses the epic and its answer reaches the planner")
	assert.Contains(t, h.escalations()[0].QuestionText, "Integration check")
}

func TestEpicE2E_should_StopChildren_When_EpicArchived(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.plannedAndApproved()
	contract, slice := h.child("contract").ID, h.child("slice").ID

	_, err := h.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: h.epicID()}))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		sessions, listErr := h.svc.storage.ListItemSessions(context.Background(), contract)
		return listErr == nil && len(sessions) == 1 && sessions[0].EndedAt != nil
	}, e2eWait, e2eTick, "running children are stopped")
	h.finish(contract)
	h.sweep()
	assert.Equal(t, "ready", h.item(slice).Status, "an archived epic dispatches nothing")
}

func TestEpicE2E_should_RefuseAgents_And_EpicLinking(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.createEpic()
	h.waitPlannerFinished()
	h.waitValidated(1)
	agent := http.Header{"X-Stapler-Session-Uuid": []string{"11111111-1111-4111-8111-111111111111"}}

	approve := connect.NewRequest(&sessionv1.ApprovePlanRequest{ItemId: h.epicID()})
	create := connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "x", RepoPath: h.repo, ItemType: epicplan.ItemTypeEpic})
	for k, v := range agent {
		approve.Header()[k], create.Header()[k] = v, v
	}
	_, err := h.svc.ApprovePlan(middleware.ContextWithOwnerSession(context.Background()), approve)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = h.svc.CreateBacklogItem(context.Background(), create)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	caller := mcpkit.WithSessionUUID(context.Background(), "22222222-2222-4222-8222-222222222222")
	out := h.tool(caller, "link_session_to_item", map[string]any{"item_id": h.epicID()})
	assert.Contains(t, out, "is an epic")
	out = h.tool(caller, "remove_backlog_item_dependency", map[string]any{"blocker_item_id": h.child("slice").ID, "blocked_item_id": h.integration().ID})
	assert.Contains(t, out, "cannot unblock an integration check")

	// The plan is not approved, so an agent cannot start a child by attaching or transitioning.
	contract := h.child("contract").ID
	out = h.tool(caller, "link_session_to_item", map[string]any{"item_id": contract})
	assert.Contains(t, out, "epic child cannot start")
	out = h.tool(caller, "transition_backlog_item_status", map[string]any{"item_id": contract, "target_status": "in_progress", "expected_status": "ready"})
	assert.Contains(t, out, "epic child cannot start")
	assert.Equal(t, "ready", h.item(contract).Status)
}

func TestEpicE2E_should_DispatchNothingMore_When_FlagTurnedOffAfterApproval(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.plannedAndApproved()
	contract, slice := h.child("contract").ID, h.child("slice").ID

	h.enabled.Store(false)
	h.finish(contract)
	h.sweep()
	assert.Equal(t, "ready", h.item(slice).Status, "an approved, unblocked child is held while the flag is off")

	h.enabled.Store(true)
	h.sweep()
	h.waitStatus(slice, domain.BacklogStatusInProgress, "turning it back on resumes")
}

func TestEpicE2E_should_HoldEverything_When_FlagOff(t *testing.T) {
	t.Parallel()
	h := newEpicE2E(t)
	h.planner.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	h.createEpic()
	h.waitPlannerFinished()
	h.waitValidated(1)
	h.enabled.Store(false)

	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(h.approve()))
	h.sweep()
	_, err := h.svc.SpawnSessionFromItem(context.Background(), connect.NewRequest(&sessionv1.SpawnSessionFromItemRequest{ItemId: h.child("contract").ID, Autonomous: true}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = h.svc.TriggerTriage(context.Background(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: h.epicID()}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = h.svc.CreateBacklogItem(context.Background(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "x", RepoPath: h.repo, ItemType: epicplan.ItemTypeEpic}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Empty(t, h.creator.calls)
}
