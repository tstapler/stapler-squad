package backlogsvc

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
)

type epicDecompFixture struct {
	svc     *BacklogService
	creator *mockSessionCreator
	repo    string
	epic    *backlogdto.BacklogItemData
}

func newEpicDecompFixture(t *testing.T) *epicDecompFixture {
	t.Helper()
	return newEpicDecompFixtureWith(t, 9, 0)
}

func newEpicDecompFixtureWith(t *testing.T, cap int32, budget int64) *epicDecompFixture {
	t.Helper()
	creator := &mockSessionCreator{}
	svc := NewBacklogService(svctest.CreateTestStorage(t), creator, nil, nil, nil, nil)
	svc.epicItemsFlag = func() bool { return true }
	repo := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repo)
	t.Cleanup(svc.Shutdown) // runs before repo is removed
	resp, err := svc.CreateBacklogItem(context.Background(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "big feature", RepoPath: repo, ItemType: epicplan.ItemTypeEpic, SkipTriage: true, EpicConcurrencyCap: cap, EpicBudgetTokens: budget,
		AcceptanceCriteria: []*sessionv1.AcCriterion{{Index: 0, Text: "e2e: make e2e", Status: "pending"}},
	}))
	require.NoError(t, err)
	epic, err := svc.storage.GetBacklogItem(context.Background(), resp.Msg.Item.Id)
	require.NoError(t, err)
	f := &epicDecompFixture{svc: svc, creator: creator, repo: repo, epic: epic}
	f.activate(t)
	return f
}

const childAC = domain.AcCriteriaJSON(`[{"index":0,"text":"works","status":"pending"}]`)

// activate puts the epic in the state a successful planner run and the owner's approval leave it
// in, for the dispatch-rule tests; the end-to-end tests reach it through the real path.
func (f *epicDecompFixture) activate(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, err := f.svc.TransitionBacklogItemStatus(ctx, connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: f.epic.ID, TargetStatus: "ready"}))
	require.NoError(t, err)
	approved, artifacts := true, t.TempDir()
	_, err = f.svc.storage.UpdateBacklogItem(ctx, f.epic.ID, backlogdto.BacklogItemUpdate{PlanApproved: &approved, PlanArtifactsPath: &artifacts}, nil)
	require.NoError(t, err)
	ok, err := f.svc.storage.Repo.SetEpicPlanValidated(ctx, f.epic.ID, 1)
	require.NoError(t, err)
	require.True(t, ok)
	f.epic = f.reload(t, f.epic.ID)
}

// child creates an epic child the way the create_backlog_item tool does, then moves it to ready.
func (f *epicDecompFixture) child(t *testing.T, title, subtype string, boundaries []string, dependsOn ...string) *backlogdto.BacklogItemData {
	t.Helper()
	ctx := context.Background()
	data := backlogdto.BacklogItemData{
		Title: title, ParentID: f.epic.ID, ItemSubtype: subtype, FileBoundaries: boundaries,
		AcceptanceCriteria: `[{"index":0,"text":"works","status":"pending"}]`, Status: string(domain.BacklogStatusIdea),
	}
	require.NoError(t, f.svc.NormalizeEpicItem(ctx, &data))
	created, err := f.svc.storage.CreateBacklogItem(ctx, data)
	require.NoError(t, err)
	for _, blocker := range dependsOn {
		require.NoError(t, f.svc.storage.AddBacklogItemDependency(ctx, backlogdto.BacklogItemDependencyEdge{BlockerID: blocker, BlockedID: created.ID}))
	}
	_, err = f.svc.TransitionBacklogItemStatus(ctx, connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: created.ID, TargetStatus: "ready"}))
	require.NoError(t, err)
	return created
}

func (f *epicDecompFixture) validPlan(t *testing.T) (contract, tracer, slice *backlogdto.BacklogItemData) {
	t.Helper()
	contract = f.child(t, "contract", epicplan.SubtypeContract, []string{"api/types"})
	tracer = f.child(t, "tracer", epicplan.SubtypeTracerBullet, []string{"cmd/e2e"})
	slice = f.child(t, "slice", epicplan.SubtypeSlice, []string{"feature/a"}, contract.ID)
	return contract, tracer, slice
}

func (f *epicDecompFixture) stuckReasons(t *testing.T, itemID string) []sessionv1.StuckReason {
	t.Helper()
	resp, err := f.svc.ListStuckBacklogItems(context.Background(), connect.NewRequest(&sessionv1.ListStuckBacklogItemsRequest{}))
	require.NoError(t, err)
	var out []sessionv1.StuckReason
	for _, it := range resp.Msg.Items {
		if it.ItemId == itemID {
			out = append(out, it.Reason)
		}
	}
	return out
}

func (f *epicDecompFixture) status(t *testing.T, id string) string { return itemStatus(t, f.svc, id) }

func (f *epicDecompFixture) reload(t *testing.T, id string) *backlogdto.BacklogItemData {
	t.Helper()
	item, err := f.svc.storage.GetBacklogItem(context.Background(), id)
	require.NoError(t, err)
	return item
}

func (f *epicDecompFixture) pendingEscalations(t *testing.T) []*domain.GuidanceRequestData {
	t.Helper()
	pending, _, _, err := f.svc.storage.ListPendingGuidanceRequests(context.Background(), domain.RequestScopeBacklogItem, f.epic.ID, 0)
	require.NoError(t, err)
	var out []*domain.GuidanceRequestData
	for _, p := range pending {
		if strings.HasPrefix(p.QuestionText, epicEscalationPrefix) {
			out = append(out, p)
		}
	}
	return out
}

// --- AC0 / AC1: creation routing and child normalization ---

func TestCreateBacklogItem_should_RouteEpicToPlannerStage_When_ItemTypeEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	assert.Equal(t, epicplan.ItemTypeEpic, f.epic.ItemType)
	assert.Empty(t, f.epic.PipelineMode, "the planner prompt is chosen by item type, not a stored mode")
	assert.Equal(t, 1, f.epic.PlanVersion)
	assert.Equal(t, epicplan.MaxConcurrencyCap, f.epic.EpicConcurrencyCap, "an oversized cap is clamped")
}

func TestNormalizeEpicItem_should_RejectBadInput(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	plain, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "plain"})
	require.NoError(t, err)
	cases := map[string]backlogdto.BacklogItemData{
		"unknown item type":        {Title: "x", ItemType: "saga"},
		"parent missing":           {Title: "x", ParentID: "11111111-1111-1111-1111-111111111111"},
		"parent not an epic":       {Title: "x", ParentID: plain.ID},
		"unknown subtype":          {Title: "x", ParentID: f.epic.ID, ItemSubtype: "bogus"},
		"integration by hand":      {Title: "x", ParentID: f.epic.ID, ItemSubtype: epicplan.SubtypeIntegration},
		"subtype without parent":   {Title: "x", ItemSubtype: epicplan.SubtypeSlice},
		"epic under an epic":       {Title: "x", ItemType: epicplan.ItemTypeEpic, ParentID: f.epic.ID},
		"discovered from non-kid":  {Title: "x", DiscoveredFromItemID: plain.ID},
		"discovered from missing":  {Title: "x", DiscoveredFromItemID: "11111111-1111-1111-1111-111111111111"},
		"parent id not a uuid":     {Title: "x", ParentID: "nope"},
		"discovered id not a uuid": {Title: "x", DiscoveredFromItemID: "nope"},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, f.svc.NormalizeEpicItem(context.Background(), &data))
		})
	}
}

func TestNormalizeEpicItem_should_MakeChildAutoDispatchable_And_InheritFromEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	data := backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID, AcceptanceCriteria: childAC, ItemSubtype: epicplan.SubtypeSlice, FileBoundaries: []string{"./a//b/", "../evil", "a/b"}}
	require.NoError(t, f.svc.NormalizeEpicItem(context.Background(), &data))
	assert.True(t, data.SkipPlanning)
	assert.True(t, data.AutoSpawnSession)
	assert.Equal(t, f.repo, data.RepoPath)
	assert.Equal(t, []string{"a/b"}, data.FileBoundaries, "boundaries are cleaned, deduped and traversal entries dropped")
}

func TestNormalizeEpicItem_should_InheritEpic_When_DiscoveredFromChild(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, _, _ := f.validPlan(t)
	data := backlogdto.BacklogItemData{Title: "found", AcceptanceCriteria: childAC, DiscoveredFromItemID: contract.ID, ItemSubtype: epicplan.SubtypeSlice}
	require.NoError(t, f.svc.NormalizeEpicItem(context.Background(), &data))
	assert.Equal(t, f.epic.ID, data.ParentID)
}

func TestListBacklogItems_should_FilterByParent(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, tracer, slice := f.validPlan(t)
	_, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "unrelated"})
	require.NoError(t, err)
	resp, err := f.svc.ListBacklogItems(context.Background(), connect.NewRequest(&sessionv1.ListBacklogItemsRequest{ParentId: f.epic.ID}))
	require.NoError(t, err)
	ids := make([]string, 0, len(resp.Msg.Items))
	for _, it := range resp.Msg.Items {
		ids = append(ids, it.Id)
		assert.Equal(t, f.epic.ID, it.ParentId)
	}
	assert.ElementsMatch(t, []string{contract.ID, tracer.ID, slice.ID}, ids)
}

// --- AC2 / AC8: plan validation and the integration child ---

func TestCompleteEpicPlanning_should_CreateIntegrationChild_When_PlanValid(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, tracer, slice := f.validPlan(t)

	out, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, out.ChildCount)

	integration := f.reload(t, out.IntegrationChildID)
	assert.True(t, integration.IsIntegrationChild)
	assert.Equal(t, f.epic.ID, integration.ParentID)
	assert.Equal(t, epicplan.SubtypeIntegration, integration.ItemSubtype)
	assert.Contains(t, integration.Description, "make e2e", "the epic's e2e: criterion is the integration check")
	assert.Equal(t, integration.ID, f.reload(t, f.epic.ID).IntegrationChildID)
	blockedBy, _, err := f.svc.storage.ListBacklogItemDependencies(context.Background(), integration.ID)
	require.NoError(t, err)
	blockers := make([]string, 0, len(blockedBy))
	for _, b := range blockedBy {
		blockers = append(blockers, b.ItemID)
	}
	assert.ElementsMatch(t, []string{contract.ID, tracer.ID, slice.ID}, blockers)

	again, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	assert.Equal(t, out.IntegrationChildID, again.IntegrationChildID, "planning twice must not create a second integration child")
}

func TestCompleteEpicPlanning_should_UseDefaultCheck_When_EpicHasNoE2ECriterion(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	plainAC := domain.AcCriteriaJSON(`[{"index":0,"text":"it works","status":"pending"}]`)
	_, err := f.svc.storage.UpdateBacklogItem(context.Background(), f.epic.ID, backlogdto.BacklogItemUpdate{AcceptanceCriteria: &plainAC}, nil)
	require.NoError(t, err)
	f.validPlan(t)

	out, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	assert.Contains(t, f.reload(t, out.IntegrationChildID).Description, defaultEpicE2ECommand)
}

func TestCompleteEpicPlanning_should_LinkLateChildren_When_ReplanAddsSiblings(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, _, _ := f.validPlan(t)
	out, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	late := f.child(t, "late slice", epicplan.SubtypeSlice, []string{"feature/late"}, contract.ID)

	_, err = f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	blockedBy, _, err := f.svc.storage.ListBacklogItemDependencies(context.Background(), out.IntegrationChildID)
	require.NoError(t, err)
	blockers := make([]string, 0, len(blockedBy))
	for _, b := range blockedBy {
		blockers = append(blockers, b.ItemID)
	}
	assert.Contains(t, blockers, late.ID, "the integration check must also wait on a child added by a re-plan")
}

func TestCompleteEpicPlanning_should_RejectPlan_When_RuleBroken(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, f *epicDecompFixture){
		"no children": func(*testing.T, *epicDecompFixture) {},
		"no contract": func(t *testing.T, f *epicDecompFixture) {
			f.child(t, "tracer", epicplan.SubtypeTracerBullet, nil)
		},
		"no tracer bullet": func(t *testing.T, f *epicDecompFixture) {
			f.child(t, "contract", epicplan.SubtypeContract, nil)
		},
		"slice not depending on contract": func(t *testing.T, f *epicDecompFixture) {
			f.child(t, "contract", epicplan.SubtypeContract, nil)
			f.child(t, "tracer", epicplan.SubtypeTracerBullet, nil)
			f.child(t, "slice", epicplan.SubtypeSlice, nil)
		},
		"contract blocked by a sibling": func(t *testing.T, f *epicDecompFixture) {
			tracer := f.child(t, "tracer", epicplan.SubtypeTracerBullet, nil)
			f.child(t, "contract", epicplan.SubtypeContract, nil, tracer.ID)
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEpicDecompFixture(t)
			build(t, f)
			_, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
			require.ErrorIs(t, err, ErrEpicPlanInvalid)
			assert.Empty(t, f.reload(t, f.epic.ID).IntegrationChildID, "an invalid plan must not get an integration child")
		})
	}
}

func TestCompleteEpicPlanning_should_RejectNonEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	plain, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "plain"})
	require.NoError(t, err)
	_, err = f.svc.CompleteEpicPlanning(context.Background(), plain.ID)
	require.ErrorIs(t, err, ErrNotEpic)
}

func TestAfterEpicPlannerRan_should_ReplanOnce_Then_Escalate_When_PlanStaysInvalid(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()

	f.svc.afterEpicPlannerRan(ctx, f.epic.ID, 1)
	epic := f.reload(t, f.epic.ID)
	assert.Equal(t, 2, epic.PlanVersion, "first violation sends the plan back through a re-plan")
	assert.Empty(t, f.pendingEscalations(t))
	assert.True(t, lastReplanWasInvalid(epic.PlanLog))

	f.svc.afterEpicPlannerRan(ctx, f.epic.ID, 1)
	assert.Equal(t, 2, f.reload(t, f.epic.ID).PlanVersion, "second violation escalates instead of looping")
	require.Len(t, f.pendingEscalations(t), 1)
}

// --- AC3: concurrency cap and file overlap ---

func TestDequeue_should_NeverDispatchTheEpicItself(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, "ready", f.status(t, f.epic.ID))
	assert.Empty(t, f.creator.calls)

	_, err := f.svc.SpawnSessionFromItem(context.Background(), connect.NewRequest(&sessionv1.SpawnSessionFromItemRequest{ItemId: f.epic.ID}))
	require.Error(t, err, "a manual spawn on an epic is refused too")
}

func TestDequeue_should_HoldChild_When_EpicConcurrencyCapReached(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 1, 0)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))

	statuses := []string{f.status(t, a.ID), f.status(t, b.ID)}
	assert.ElementsMatch(t, []string{"in_progress", "ready"}, statuses, "cap 1 admits exactly one child")
	held := a.ID
	if f.status(t, a.ID) == "in_progress" {
		held = b.ID
	}
	assert.Contains(t, f.stuckReasons(t, held), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP)
	assert.Len(t, f.creator.calls, 1)
}

func TestDequeue_should_HoldChild_When_FileBoundariesOverlapInFlightSibling(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"server/api"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"server/api/handler.go"})

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))

	assert.ElementsMatch(t, []string{"in_progress", "ready"}, []string{f.status(t, a.ID), f.status(t, b.ID)})
	held := a.ID
	if f.status(t, a.ID) == "in_progress" {
		held = b.ID
	}
	assert.Contains(t, f.stuckReasons(t, held), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_FILE_OVERLAP)
}

func TestDequeue_should_RunDisjointChildrenTogether_And_ClearHoldWhenDispatched(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"server/api"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"web-app"})

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, "in_progress", f.status(t, a.ID))
	assert.Equal(t, "in_progress", f.status(t, b.ID))
	assert.Empty(t, f.stuckReasons(t, a.ID))
}

func TestEpicDispatchHold_should_ReleaseOverlapHold_When_SiblingFinishes(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"x"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"x/y"})
	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	held, runner := b, a
	if f.status(t, a.ID) == "ready" {
		held, runner = a, b
	}
	require.Contains(t, f.stuckReasons(t, held.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_FILE_OVERLAP)

	_, err := f.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: runner.ID}))
	require.NoError(t, err)
	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))

	assert.Equal(t, "in_progress", f.status(t, held.ID))
	assert.Empty(t, f.stuckReasons(t, held.ID), "the overlap hold clears once the child dispatches")
}

// --- AC4: auto-advance on child done ---

func TestOnEpicChildDone_should_DispatchDependentSiblingsImmediately(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
	slice := f.child(t, "slice", epicplan.SubtypeSlice, []string{"feature"}, contract.ID)
	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	require.Equal(t, "in_progress", f.status(t, contract.ID))
	require.Equal(t, "ready", f.status(t, slice.ID), "a slice waits for its contract")

	// The contract finishing resolves the blocker; archiving stands in for the done transition.
	_, err := f.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: contract.ID}))
	require.NoError(t, err)
	f.svc.OnEpicChildDone(context.Background(), contract)

	assert.Equal(t, "in_progress", f.status(t, slice.ID), "the dependent slice must start without waiting for the next sweep")
}

// --- AC5 / AC6: needs_split, discovered_from, plan versioning ---

func TestMaybeFlagNeedsSplit_should_ReplanOnce_When_ChildFailsTwoReviewRounds(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	child := f.child(t, "hard", epicplan.SubtypeSlice, nil)
	ctx := context.Background()

	f.svc.maybeFlagNeedsSplit(ctx, child, 1)
	assert.False(t, f.reload(t, child.ID).NeedsSplit, "one failed round is below the threshold")
	assert.Equal(t, 1, f.reload(t, f.epic.ID).PlanVersion)

	f.svc.maybeFlagNeedsSplit(ctx, child, 2)
	assert.True(t, f.reload(t, child.ID).NeedsSplit)
	epic := f.reload(t, f.epic.ID)
	assert.Equal(t, 2, epic.PlanVersion)
	entries := epicplan.ParseLog(epic.PlanLog)
	require.Len(t, entries, 1)
	assert.Equal(t, 2, entries[0].Version)
	assert.Equal(t, []string{child.ID}, entries[0].ChangedChildren)
	assert.Contains(t, entries[0].Reason, "needs to be split")
	assert.False(t, entries[0].Timestamp.IsZero())

	f.svc.maybeFlagNeedsSplit(ctx, child, 3)
	assert.Equal(t, 2, f.reload(t, f.epic.ID).PlanVersion, "an already-flagged child must not re-plan again")
}

func TestMaybeFlagNeedsSplit_should_IgnoreIntegrationChildAndPlainItems(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	f.validPlan(t)
	out, err := f.svc.CompleteEpicPlanning(context.Background(), f.epic.ID)
	require.NoError(t, err)
	integration := f.reload(t, out.IntegrationChildID)
	f.svc.maybeFlagNeedsSplit(context.Background(), integration, 5)
	assert.False(t, f.reload(t, integration.ID).NeedsSplit)
	assert.Equal(t, 1, f.reload(t, f.epic.ID).PlanVersion)
}

func TestProposeDiscoveredWork_should_RecordOutsideTheEpic_And_Replan(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, _, _ := f.validPlan(t)
	created, err := f.svc.ProposeDiscoveredWork(context.Background(), backlogdto.BacklogItemData{
		Title: "found along the way", DiscoveredFromItemID: contract.ID, ParentID: f.epic.ID,
	})
	require.NoError(t, err)
	assert.Equal(t, contract.ID, created.DiscoveredFromItemID)
	assert.Empty(t, created.ParentID, "only the planner adds children")

	epic := f.reload(t, f.epic.ID)
	assert.Equal(t, 2, epic.PlanVersion)
	entries := epicplan.ParseLog(epic.PlanLog)
	require.Len(t, entries, 1)
	assert.Contains(t, entries[0].Reason, "discovered new work")
	assert.Equal(t, []string{created.ID}, entries[0].ChangedChildren)
}

func TestTriggerReplan_should_VersionMonotonically_And_CapPlanLog(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	for v := 2; v <= epicplan.MaxPlanVersion; v++ {
		require.NoError(t, f.svc.TriggerReplan(ctx, f.epic.ID, "again", nil))
		assert.Equal(t, v, f.reload(t, f.epic.ID).PlanVersion)
	}
	entries := epicplan.ParseLog(f.reload(t, f.epic.ID).PlanLog)
	require.Len(t, entries, epicplan.MaxPlanVersion-1)
	for i, e := range entries {
		assert.Equal(t, i+2, e.Version)
	}

	// Past the version cap the epic escalates instead of re-planning.
	require.NoError(t, f.svc.TriggerReplan(ctx, f.epic.ID, "one more", nil))
	assert.Equal(t, epicplan.MaxPlanVersion, f.reload(t, f.epic.ID).PlanVersion)
	require.Len(t, f.pendingEscalations(t), 1)
}

func TestTriggerReplan_should_RejectNonEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	plain, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "plain"})
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.TriggerReplan(context.Background(), plain.ID, "x", nil), ErrNotEpic)
}

func TestTriggerReplan_should_SerializeConcurrentReplans(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	done := make(chan struct{}, 4)
	for i := 0; i < 4; i++ {
		go func() {
			_ = f.svc.TriggerReplan(context.Background(), f.epic.ID, "race", nil)
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("concurrent re-plans did not finish: lock or CAS deadlock")
		}
	}
	epic := f.reload(t, f.epic.ID)
	entries := epicplan.ParseLog(epic.PlanLog)
	assert.Equal(t, 5, epic.PlanVersion, "four re-plans, four increments")
	assert.Len(t, entries, 4)
}

func TestEpicPromptSuffix_should_ListChildrenAndLastReplanReason(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, _, _ := f.validPlan(t)
	require.NoError(t, f.svc.TriggerReplan(context.Background(), f.epic.ID, "child exploded", []string{contract.ID}))

	suffix := f.svc.epicPromptSuffix(f.reload(t, f.epic.ID))
	assert.Contains(t, suffix, "plan_version: 2")
	assert.Contains(t, suffix, "child exploded")
	assert.Contains(t, suffix, contract.ID)
	assert.Contains(t, suffix, `subtype="contract"`)
	assert.Empty(t, f.svc.epicPromptSuffix(&backlogdto.BacklogItemData{Title: "plain"}), "a plain item's triage prompt is unchanged")
}

// --- AC7: escalations ---

func TestEscalation_should_PauseDispatch_Until_Answered(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	id := f.svc.escalateEpic(context.Background(), f.epic, "test", "why?")
	require.NotEmpty(t, id)
	assert.Equal(t, id, f.svc.escalateEpic(context.Background(), f.epic, "test", "why again?"), "an open escalation coalesces")

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, "ready", f.status(t, a.ID), "dispatch is paused while an escalation is open")
	assert.Contains(t, f.stuckReasons(t, a.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_ESCALATION)
	assert.Empty(t, f.creator.calls)
}

func TestOnChildCriteriaAmbiguous_should_ReplanFirst_Then_EscalateOnRepeat(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	child := f.child(t, "vague", epicplan.SubtypeSlice, nil)
	ctx := context.Background()

	f.svc.OnChildCriteriaAmbiguous(ctx, child, "q1", "what does done mean?")
	assert.Equal(t, 2, f.reload(t, f.epic.ID).PlanVersion, "the first ambiguity is one clarification through the planner")
	assert.Empty(t, f.pendingEscalations(t))

	f.svc.OnChildCriteriaAmbiguous(ctx, child, "q1", "what does done mean?")
	assert.Empty(t, f.pendingEscalations(t), "a retried, deduplicated request is not a second ambiguity")

	f.svc.OnChildCriteriaAmbiguous(ctx, child, "q2", "still unclear")
	assert.Equal(t, 2, f.reload(t, f.epic.ID).PlanVersion)
	require.Len(t, f.pendingEscalations(t), 1, "a second ambiguity from the same child goes to the owner")
	assert.Contains(t, f.pendingEscalations(t)[0].QuestionText, "criteria ambiguity")
}

func TestOnChildCriteriaAmbiguous_should_IgnoreNonChildren(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	f.svc.OnChildCriteriaAmbiguous(context.Background(), f.epic, "q", "x")
	f.svc.OnChildCriteriaAmbiguous(context.Background(), nil, "q", "x")
	assert.Equal(t, 1, f.reload(t, f.epic.ID).PlanVersion)
}

func TestEpicBudget_should_EscalateAndHold_When_TokensExceedBudget(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 3, 1000)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	used := int64(900)
	f.svc.epicTokensFn = func(context.Context, string) int64 { return used }

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, "in_progress", f.status(t, a.ID), "within budget the child dispatches")
	assert.Equal(t, int64(900), f.reload(t, f.epic.ID).TokenBudgetUsed, "usage is persisted on the epic")

	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})
	used = 1500
	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, "ready", f.status(t, b.ID))
	require.Len(t, f.pendingEscalations(t), 1)
	assert.Contains(t, f.pendingEscalations(t)[0].QuestionText, "budget exceeded")
	assert.Equal(t, int64(1500), f.reload(t, f.epic.ID).EpicBudgetTokens, "the escalation raises the budget so answering it can resume the epic")
}

func TestEscalateEpicDependencyCycle_should_Escalate_When_SiblingEdgeWouldCycle(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, nil)
	b := f.child(t, "b", epicplan.SubtypeSlice, nil, a.ID)

	_, err := f.svc.AddBacklogItemDependency(context.Background(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{BlockerItemId: b.ID, BlockedItemId: a.ID}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Len(t, f.pendingEscalations(t), 1)
	assert.Contains(t, f.pendingEscalations(t)[0].QuestionText, "cycle")
}

func TestEscalateEpicDependencyCycle_should_StayQuiet_When_NotSiblings(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	a := f.child(t, "a", epicplan.SubtypeContract, nil)
	plain, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "plain"})
	require.NoError(t, err)
	f.svc.escalateEpicDependencyCycle(context.Background(), backlogdto.BacklogItemDependencyEdge{BlockerID: plain.ID, BlockedID: a.ID})
	assert.Empty(t, f.pendingEscalations(t))
}

// --- planner seed ---

func TestAfterEpicPlannerRan_should_StartFirstWave_When_PlanAccepted(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, tracer, slice := f.validPlan(t)

	f.svc.afterEpicPlannerRan(context.Background(), f.epic.ID, 1)

	require.Eventually(t, func() bool {
		return f.status(t, contract.ID) == "in_progress" && f.status(t, tracer.ID) == "in_progress"
	}, 30*time.Second, 10*time.Millisecond, "the first wave starts as soon as the plan is accepted")
	assert.Equal(t, "ready", f.status(t, slice.ID), "the slice waits for its contract")
	assert.NotEmpty(t, f.reload(t, f.epic.ID).IntegrationChildID)
}

func TestNormalizeEpicItem_should_ForceEpicRepoPath(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	data := backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID, AcceptanceCriteria: childAC, ItemSubtype: epicplan.SubtypeSlice, RepoPath: "/somewhere/else"}
	require.NoError(t, f.svc.NormalizeEpicItem(context.Background(), &data))
	assert.Equal(t, f.repo, data.RepoPath, "a child must not run in a different repository than its epic")
}

func TestAfterEpicPlannerRan_should_NotLoseReplanRequestedMidRun(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	f.validPlan(t)
	require.NoError(t, f.svc.TriggerReplan(context.Background(), f.epic.ID, "child exploded mid-run", nil))
	require.Equal(t, 2, f.reload(t, f.epic.ID).PlanVersion)

	// The planner that was running started at version 1; the re-plan landed while it ran.
	f.svc.afterEpicPlannerRan(context.Background(), f.epic.ID, 1)
	assert.NotEmpty(t, f.reload(t, f.epic.ID).IntegrationChildID, "the plan itself is still accepted")
}

func TestTriggerReplan_should_IgnoreFinishedEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	_, err := f.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: f.epic.ID}))
	require.NoError(t, err)
	require.NoError(t, f.svc.TriggerReplan(context.Background(), f.epic.ID, "late", nil))
	assert.Equal(t, 1, f.reload(t, f.epic.ID).PlanVersion)
}

func TestNormalizeEpicItem_should_Reject_When_DiscoveredFromChildOfAnotherEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	other := newEpicDecompFixture(t)
	data := backlogdto.BacklogItemData{Title: "inject", ParentID: other.epic.ID, DiscoveredFromItemID: contract.ID, ItemSubtype: epicplan.SubtypeSlice}
	err := f.svc.NormalizeEpicItem(context.Background(), &data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "different epic")
}

// An agent writes an ask's title, so it must never read as an escalation.
func TestEscalation_should_IgnoreBatchedAsk_When_TitleUsesEscalationPrefix(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: f.epic.ID, Title: epicEscalationPrefix + "test: spoof",
		Questions: []domain.AskQuestion{{ID: "q1", Kind: domain.AskKindText, Prompt: "why?"}},
	})
	require.NoError(t, err)
	row, _, err := f.svc.storage.CreateAsk(ctx, domain.CreateAskInput{Spec: spec})
	require.NoError(t, err)

	pending, err := f.svc.pendingEscalation(ctx, f.epic.ID)
	require.NoError(t, err)
	assert.False(t, pending)
	id := f.svc.escalateEpic(ctx, f.epic, "test", "real question?")
	require.NotEmpty(t, id)
	assert.NotEqual(t, row.ID, id)
}

func (f *epicDecompFixture) spoofAsk(t *testing.T, title string) *domain.GuidanceRequestData {
	t.Helper()
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: f.epic.ID, Title: title,
		Questions: []domain.AskQuestion{{ID: "q1", Kind: domain.AskKindText, Prompt: "why?"}},
	})
	require.NoError(t, err)
	row, _, err := f.svc.storage.CreateAsk(context.Background(), domain.CreateAskInput{Spec: spec})
	require.NoError(t, err)
	return row
}

func TestEscalateIntegrationFailure_should_IgnoreBatchedAsk_When_TitleLooksLikeOne(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	row := f.spoofAsk(t, epicEscalationPrefix+"Integration check spoof")

	id, err := f.svc.escalateIntegrationFailure(context.Background(), f.epic, f.epic, []string{"a.go"}, "boom")
	require.NoError(t, err)
	require.NotEmpty(t, id)
	assert.NotEqual(t, row.ID, id)
}

func TestAnswersForPrompt_should_IgnoreBatchedAsk_When_TitleUsesEscalationPrefix(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	row := f.spoofAsk(t, epicEscalationPrefix+"test: spoof")
	ok, err := f.svc.storage.AnswerAsk(ctx, uuid.MustParse(row.ID),
		[]domain.AskAnswer{{QuestionID: "q1", Text: "because"}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}, "spoofed summary")
	require.NoError(t, err)
	require.True(t, ok)

	assert.Empty(t, f.svc.epicFlow.AnswersForPrompt(ctx, f.epic.ID))
}
