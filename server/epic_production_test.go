package server

// Epic rules through the production engines (buildBacklogEngines), the real BacklogService,
// TriggerTriage, MCP tool handlers and review gate. Only the model and session creation are fakes.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

const (
	epicProdWait = 30 * time.Second
	epicProdTick = 10 * time.Millisecond
)

// epicProdSessions stands in for session creation: it records review spawns and hands every
// spawn an unstarted instance.
type epicProdSessions struct {
	mu      sync.Mutex
	reviews []backlogdto.BacklogItemData
}

func fakeSessionInstance(title, path string) *instance.Instance {
	return instance.NewWithData(fields.Data{Title: title, Path: path, Program: "claude", UUID: uuid.NewString()})
}

func (s *epicProdSessions) CreateDirectorySession(_ context.Context, path string, opts domain.SessionSpawnOptions) (*instance.Instance, error) {
	return fakeSessionInstance(opts.Title, path), nil
}

func (s *epicProdSessions) CreateWorktreeSession(_ context.Context, _, path string, opts domain.SessionSpawnOptions) (*instance.Instance, error) {
	return fakeSessionInstance(opts.Title, path), nil
}

func (s *epicProdSessions) SpawnReviewSession(_ context.Context, item *backlogdto.BacklogItemData, _, _ string) (*instance.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviews = append(s.reviews, *item)
	return fakeSessionInstance("review", item.RepoPath), nil
}

func (s *epicProdSessions) reviewed() []backlogdto.BacklogItemData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]backlogdto.BacklogItemData(nil), s.reviews...)
}

type epicProd struct {
	t        *testing.T
	storage  *session.Storage
	engines  backlogEngines
	svc      *backlogsvc.BacklogService
	listener *backlog.BacklogLifecycleListener
	sessions *epicProdSessions
	tools    *mcpserver.MCPServer
	repo     string
	finished chan string

	mu      sync.Mutex
	epic    string
	prompts []string
	script  func(run int, planner context.Context) error
}

// newEpicProd wires the service as BuildRuntimeDeps does. It sets the process-global config dir.
func newEpicProd(t *testing.T, flagOn bool) *epicProd {
	t.Helper()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	if flagOn {
		require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.EpicItemsFlagName, true))
	}
	h := &epicProd{t: t, storage: newPeersWiringStorage(t), sessions: &epicProdSessions{}, repo: initEpicProdRepo(t), finished: make(chan string, 16)}
	h.script = func(int, context.Context) error { return nil }
	h.engines = buildBacklogEngines(h.storage)
	wiring := newWorkflowEngineWiring(workflowengine.NewDefaultWorkflowEngine(), h.engines.stageConfigEngine, h.storage.GetEntClient(), config.LoadConfig)
	h.svc = backlogsvc.NewBacklogService(h.storage, h.sessions, &config.Config{MaxConcurrentBacklogWorkItems: 20}, wiring.Engine, h.engines.pipelineEngine, h.engines.pipelineModeRepo)
	require.NoError(t, wiring.InjectTransitionGate(h.storage, h.svc.TransitionDeniedReporter()))
	h.svc.SetHeadlessPool(h)
	h.svc.SetTriageCompleteHook(func(id string) { h.finished <- id })
	h.listener = backlog.NewBacklogLifecycleListenerWithPool(h.storage, nil, h.engines.pipelineEngine, h.engines.livenessEngine)
	h.listener.SetEnabled(true)
	h.listener.SetSessionCreator(h.sessions)
	h.listener.SetAutoReopener(h.svc)
	h.svc.SetReviewSpawnGuard(h.listener.ReviewSpawnGuard())
	t.Cleanup(h.svc.Shutdown)

	h.tools = mcpserver.NewMCPServer("epic-prod", "1")
	set := backlogtools.New(backlogtools.Deps{Storage: h.storage, BacklogSvc: h.svc, EnabledCheck: func() bool { return true }})
	set.RegisterBacklog(h.tools)
	set.RegisterGuidance(h.tools)
	return h
}

func initEpicProdRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o600))
	wt, err := repo.Worktree()
	require.NoError(t, err)
	_, err = wt.Add("README.md")
	require.NoError(t, err)
	_, err = wt.Commit("initial", &gogit.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}})
	require.NoError(t, err)
	return dir
}

// CallBlocking is the scripted planner model.
func (h *epicProd) CallBlocking(_ context.Context, _ headless.FeatureKey, _, prompt string, _ headless.CallOptions, _ headless.CostSink) (string, error) {
	h.mu.Lock()
	h.prompts = append(h.prompts, prompt)
	run, epicID, script := len(h.prompts), h.epic, h.script
	h.mu.Unlock()
	sessions, err := h.storage.ListItemSessions(context.Background(), epicID)
	if err != nil {
		return "", err
	}
	for _, s := range sessions {
		if s.Role == instance.SessionRoleTriage && s.EndedAt == nil {
			if err := script(run, verifiedCtx(s.SessionUUID)); err != nil {
				return "", err
			}
			return `{"summary":"decomposed","suggestions":[],"acceptance_criteria":[{"index":0,"text":"e2e: make e2e","status":"pending"}]}`, nil
		}
	}
	return "", errors.New("no open planner session")
}

func verifiedCtx(sessionUUID string) context.Context {
	return mcpkit.WithVerifiedSessionUUID(mcpkit.WithSessionUUID(context.Background(), sessionUUID), sessionUUID)
}

func (h *epicProd) tool(ctx context.Context, name string, args map[string]any) string {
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

func (h *epicProd) item(id string) *backlogdto.BacklogItemData {
	h.t.Helper()
	item, err := h.storage.GetBacklogItem(context.Background(), id)
	require.NoError(h.t, err)
	return item
}

func (h *epicProd) create(data backlogdto.BacklogItemData) *backlogdto.BacklogItemData {
	h.t.Helper()
	if data.Title == "" {
		data.Title = "item"
	}
	if data.Status == "" {
		data.Status = string(domain.BacklogStatusReady)
	}
	data.RepoPath = h.repo
	created, err := h.storage.CreateBacklogItem(context.Background(), data)
	require.NoError(h.t, err)
	return created
}

// link opens a session of role on itemID and returns its MCP context.
func (h *epicProd) link(itemID, role string) context.Context {
	h.t.Helper()
	id := uuid.NewString()
	_, err := h.storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: id, SessionRole: role})
	require.NoError(h.t, err)
	return verifiedCtx(id)
}

func (h *epicProd) child(title string) string {
	children, err := h.storage.Repo.ListEpicChildren(context.Background(), h.epic)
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

func (h *epicProd) addChild(planner context.Context, title, subtype string, dependsOn ...string) error {
	deps := make([]any, len(dependsOn))
	for i, d := range dependsOn {
		deps[i] = d
	}
	out := h.tool(planner, "create_backlog_item", map[string]any{
		"title": title, "parent_id": h.epic, "item_subtype": subtype, "file_boundaries": []any{title},
		"acceptance_criteria": []any{title + " works"}, "depends_on": deps,
	})
	if h.child(title) == "" {
		return fmt.Errorf("create_backlog_item: %s", out)
	}
	return nil
}

func (h *epicProd) standardPlan(planner context.Context) error {
	if err := h.addChild(planner, "contract", epicplan.SubtypeContract); err != nil {
		return err
	}
	if err := h.addChild(planner, "tracer", epicplan.SubtypeTracerBullet); err != nil {
		return err
	}
	return h.addChild(planner, "slice", epicplan.SubtypeSlice, h.child("contract"))
}

// createEpic creates the epic through the owner's RPC, which starts the planner through TriggerTriage.
func (h *epicProd) createEpic() string {
	h.t.Helper()
	h.mu.Lock()
	resp, err := h.svc.CreateBacklogItem(context.Background(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "big feature", Description: "do it all", RepoPath: h.repo, ItemType: epicplan.ItemTypeEpic,
	}))
	if err == nil {
		h.epic = resp.Msg.Item.Id
	}
	h.mu.Unlock()
	require.NoError(h.t, err)
	h.waitPlanner()
	return h.epic
}

// waitNoOpenPlanner waits out re-plan runs: an invalid plan starts another planner from the
// first one's finish, and that run is not joined by Shutdown, so it would outlive TempDir cleanup.
func (h *epicProd) waitNoOpenPlanner() {
	h.t.Helper()
	for {
		sessions, err := h.storage.ListItemSessions(context.Background(), h.epic)
		require.NoError(h.t, err)
		open := false
		for _, s := range sessions {
			open = open || (s.Role == instance.SessionRoleTriage && s.EndedAt == nil)
		}
		if !open {
			return
		}
		h.waitPlanner()
	}
}

func (h *epicProd) waitPlanner() {
	h.t.Helper()
	select {
	case <-h.finished:
	case <-time.After(epicProdWait):
		h.t.Fatal("planner run did not finish")
	}
}

func (h *epicProd) waitValidated() {
	h.t.Helper()
	require.Eventually(h.t, func() bool {
		epic := h.item(h.epic)
		return epic.PlanValidatedVersion == epic.PlanVersion && epic.Status == string(domain.BacklogStatusReady) && epic.IntegrationChildID != ""
	}, epicProdWait, epicProdTick, "the plan is validated")
}

func (h *epicProd) waitStatus(id string, status domain.BacklogStatus) {
	h.t.Helper()
	require.Eventually(h.t, func() bool { return h.item(id).Status == string(status) }, epicProdWait, epicProdTick, "%s should reach %s, is %s", id, status, h.item(id).Status)
}

// runningCheck plans and approves an epic, finishes its three children and waits for the
// integration check to be dispatched.
func (h *epicProd) runningCheck() string {
	h.t.Helper()
	h.createEpic()
	h.waitValidated()
	_, err := h.svc.ApprovePlan(middleware.ContextWithOwnerSession(context.Background()), connect.NewRequest(&sessionv1.ApprovePlanRequest{ItemId: h.epic}))
	require.NoError(h.t, err)
	h.waitStatus(h.child("contract"), domain.BacklogStatusInProgress)
	h.waitStatus(h.child("tracer"), domain.BacklogStatusInProgress)
	for _, title := range []string{"contract", "tracer", "slice"} {
		_, err := h.storage.DebugForce(context.Background(), h.child(title), domain.BacklogStatusDone, instance.TriggeredByUser)
		require.NoError(h.t, err)
	}
	require.NoError(h.t, h.svc.DequeueNextQueuedItems(context.Background()))
	check := h.item(h.epic).IntegrationChildID
	h.waitStatus(check, domain.BacklogStatusInProgress)
	return check
}

// Process-global: the default slog handler.
func TestBuildBacklogEngines_should_BootWithoutEpicWarnings_When_FlagOff(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	storage := newPeersWiringStorage(t)
	buf := &log.SyncBuffer{}
	previous := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { log.SetSlogDefaultForTest(previous) })

	buildBacklogEngines(storage)

	assert.NotContains(t, buf.String(), "epic_planner")
}

func TestEpicPlanner_should_ReceiveTheDecompositionPrompt_Through_ProductionEngines(t *testing.T) {
	h := newEpicProd(t, true)

	epicID := h.createEpic()
	h.waitNoOpenPlanner()

	h.mu.Lock()
	defer h.mu.Unlock()
	require.NotEmpty(t, h.prompts)
	assert.Contains(t, h.prompts[0], "You are the planner for this epic")
	assert.Contains(t, h.prompts[0], "item_id: "+epicID)
	assert.Contains(t, h.prompts[0], "do it all")
	assert.Contains(t, h.prompts[0], "## Epic state")
	assert.NotContains(t, h.prompts[0], "{{")
	assert.Empty(t, h.item(epicID).PipelineMode, "the planner prompt is chosen by item type, not a stored mode")
}

func TestIntegrationCheck_should_ReachARealReviewer_When_ItCommitsNothing(t *testing.T) {
	h := newEpicProd(t, true)
	h.script = func(_ int, planner context.Context) error { return h.standardPlan(planner) }
	check := h.runningCheck()
	_, err := h.svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: check, TargetStatus: "review"}))
	require.NoError(t, err)
	sessions, err := h.storage.ListItemSessions(context.Background(), check)
	require.NoError(t, err)
	require.Len(t, sessions, 1)

	h.listener.TriggerReviewForSession(sessions[0].SessionUUID)

	require.Eventually(t, func() bool {
		all, listErr := h.storage.ListItemSessions(context.Background(), check)
		return listErr == nil && len(all) > 1
	}, epicProdWait, epicProdTick, "the gate records a review round")
	reviews := h.sessions.reviewed()
	require.Len(t, reviews, 1, "a check with no commits is verified by a reviewer")
	assert.True(t, reviews[0].IsIntegrationChild)
	assert.Equal(t, h.epic, reviews[0].ParentID)
	assert.Equal(t, "review", h.item(check).Status)
}

func TestEpicRetriage_should_ReplaceARunningCheck_When_ItAddsAChildAtTheSameVersion(t *testing.T) {
	h := newEpicProd(t, true)
	h.script = func(run int, planner context.Context) error {
		if run == 1 {
			return h.standardPlan(planner)
		}
		return h.addChild(planner, "late", epicplan.SubtypeSlice, h.child("contract"))
	}
	check := h.runningCheck()

	_, err := h.svc.TriggerTriage(context.Background(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: h.epic}))
	require.NoError(t, err)
	h.waitPlanner()
	h.waitValidated()

	require.Equal(t, 1, h.item(h.epic).PlanVersion, "a re-triage books no re-plan")
	assert.NotEqual(t, check, h.item(h.epic).IntegrationChildID, "the running check never covered the new child")
	assert.Equal(t, "archived", h.item(check).Status)
}

func TestAgentArchive_should_BeRefused_For_EpicsAndEpicChildren(t *testing.T) {
	h := newEpicProd(t, true)
	epic := h.create(backlogdto.BacklogItemData{ItemType: epicplan.ItemTypeEpic})
	child := h.create(backlogdto.BacklogItemData{ParentID: epic.ID, ItemSubtype: epicplan.SubtypeSlice})
	plain := h.create(backlogdto.BacklogItemData{})
	archive := func(id string) string {
		return h.tool(verifiedCtx(uuid.NewString()), "transition_backlog_item_status", map[string]any{"item_id": id, "target_status": "archived", "expected_status": "ready"})
	}

	for _, id := range []string{epic.ID, child.ID} {
		assert.Contains(t, archive(id), "an agent cannot archive")
		assert.Equal(t, "ready", h.item(id).Status)
	}
	assert.Contains(t, archive(plain.ID), "Transitioned")
}

func TestResumeWork_should_ApplyEpicHolds(t *testing.T) {
	h := newEpicProd(t, true)
	epic := h.create(backlogdto.BacklogItemData{ItemType: epicplan.ItemTypeEpic, PlanVersion: 1})
	child := h.create(backlogdto.BacklogItemData{ParentID: epic.ID, ItemSubtype: epicplan.SubtypeSlice})

	out := h.tool(h.link(child.ID, instance.SessionRoleWork), "resume_work", map[string]any{"item_id": child.ID})

	assert.Contains(t, out, "epic child cannot start")
	assert.Equal(t, "ready", h.item(child.ID).Status)
}

func TestMCPTriggerTriage_should_RefuseAnEpic(t *testing.T) {
	h := newEpicProd(t, true)
	epic := h.create(backlogdto.BacklogItemData{ItemType: epicplan.ItemTypeEpic, PlanVersion: 1})

	out := h.tool(verifiedCtx(uuid.NewString()), "trigger_triage", map[string]any{"item_id": epic.ID})

	assert.Contains(t, out, "agents cannot re-plan an epic")
	sessions, err := h.storage.ListItemSessions(context.Background(), epic.ID)
	require.NoError(t, err)
	assert.Empty(t, sessions)
}

func TestRemoveDependency_should_StayOpenToAgents_On_PlainIntegrationChild_When_FlagOff(t *testing.T) {
	h := newEpicProd(t, false)
	parent := h.create(backlogdto.BacklogItemData{})
	sibling := h.create(backlogdto.BacklogItemData{})
	check, _, err := h.storage.Repo.CreateIntegrationChild(context.Background(), parent.ID, []string{sibling.ID}, "make e2e")
	require.NoError(t, err)

	out := h.tool(verifiedCtx(uuid.NewString()), "remove_backlog_item_dependency", map[string]any{"blocker_item_id": sibling.ID, "blocked_item_id": check.ID})

	assert.Contains(t, out, "Removed")
}

func TestGuidanceEscalationPrefix_should_BeReservedOnlyOnEpics(t *testing.T) {
	h := newEpicProd(t, false)
	plain := h.create(backlogdto.BacklogItemData{})
	epic := h.create(backlogdto.BacklogItemData{ItemType: epicplan.ItemTypeEpic})
	ask := func(itemID string) string {
		return h.tool(h.link(itemID, instance.SessionRoleWork), "create_guidance_request", map[string]any{
			"scope": "backlog-item", "item_id": itemID, "question_type": "short-answer", "question_text": epicplan.EscalationPrefix + "which way?",
		})
	}

	assert.NotContains(t, ask(plain.ID), "reserved")
	pending, _, _, err := h.storage.ListPendingGuidanceRequests(context.Background(), domain.RequestScopeBacklogItem, plain.ID, 0)
	require.NoError(t, err)
	assert.Len(t, pending, 1)
	assert.Contains(t, ask(epic.ID), "reserved")
}
