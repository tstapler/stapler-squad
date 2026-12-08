package backlogsvc

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tokens"
)

func agentCtx() context.Context {
	return domain.WithTransitionActor(context.Background(), instance.TriggeredByAgent)
}

func TestAgentTransition_should_RefuseEveryMoveOfAnEpic(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	for _, to := range []string{"in_progress", "idea", "archived"} {
		_, err := f.svc.TransitionBacklogItemStatus(agentCtx(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: f.epic.ID, TargetStatus: to}))
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "agent move to %s: %v", to, err)
		assert.Equal(t, "ready", f.status(t, f.epic.ID))
	}
}

// engineLockProbe records whether the epic's spawn lock is held each time the engine is asked
// about a transition, which brackets the status write on the attach and transition paths.
type engineLockProbe struct {
	domain.WorkflowEngine
	held func() bool
	seen []bool
}

func (p *engineLockProbe) CanTransition(from, to domain.BacklogStatus, fb *domain.StageConfigSnapshot) bool {
	p.seen = append(p.seen, p.held())
	return p.WorkflowEngine.CanTransition(from, to, fb)
}

func (p *engineLockProbe) AllowedTransitions(from domain.BacklogStatus, fb *domain.StageConfigSnapshot) []domain.BacklogStatus {
	p.seen = append(p.seen, p.held())
	return p.WorkflowEngine.AllowedTransitions(from, fb)
}

func TestAgentStart_should_HoldTheEpicSpawnLock_Across_CheckAndStatusWrite(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(f *epicDecompFixture, id string) error{
		"attach session": func(f *epicDecompFixture, id string) error {
			_, err := f.svc.AttachSessionToItem(context.Background(), connect.NewRequest(&sessionv1.AttachSessionToItemRequest{ItemId: id, SessionUuid: uuid.NewString()}))
			return err
		},
		"agent transition": func(f *epicDecompFixture, id string) error {
			_, err := f.svc.TransitionBacklogItemStatus(agentCtx(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: id, TargetStatus: "in_progress"}))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEpicDecompFixture(t)
			child := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
			probe := &engineLockProbe{WorkflowEngine: f.svc.engine, held: f.epicSpawnLockHeld}
			f.svc.engine = probe

			require.NoError(t, start(f, child.ID))

			require.NotEmpty(t, probe.seen)
			assert.NotContains(t, probe.seen, false)
			assert.False(t, f.epicSpawnLockHeld(), "the lock is released")
		})
	}
}

// failedCheck leaves the epic's integration check in review after a finished work and review round.
func (f *epicDecompFixture) failedCheck(t *testing.T) (checkID string) {
	t.Helper()
	ctx := context.Background()
	contract, tracer, slice := f.validPlan(t)
	require.NoError(t, f.svc.storage.Repo.InvalidateEpicPlan(ctx, f.epic.ID))
	f.svc.afterEpicPlannerRan(ctx, f.epic.ID, 1)
	checkID = f.reload(t, f.epic.ID).IntegrationChildID
	require.NotEmpty(t, checkID)
	for _, id := range []string{contract.ID, tracer.ID, slice.ID} {
		f.force(t, id, "in_progress", "review", "done")
	}
	f.force(t, checkID, "in_progress")
	for _, role := range []string{instance.SessionRoleWork, instance.SessionRoleReview} {
		is, err := f.svc.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: checkID, SessionUUID: uuid.NewString(), SessionRole: role})
		require.NoError(t, err)
		require.NoError(t, f.svc.storage.UpdateItemSessionEnded(ctx, is.ID, time.Now()))
	}
	f.force(t, checkID, "review")
	return checkID
}

func (f *epicDecompFixture) force(t *testing.T, id string, path ...string) {
	t.Helper()
	for _, to := range path {
		_, err := f.svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: id, TargetStatus: to, OverrideReason: "test setup"}))
		require.NoError(t, err)
	}
}

func TestSweep_should_RerunTheFailedCheck_When_OwnerAnswerAddedNoChild(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	checkID := f.failedCheck(t)
	out, err := f.svc.OnIntegrationChildFailed(ctx, checkID, []string{"unattributed.go"})
	require.NoError(t, err)
	require.NotEmpty(t, out.GuidanceRequestID)
	f.svc.epicFlow.Sweep(ctx)
	require.Equal(t, "review", f.status(t, checkID), "an unanswered escalation reruns nothing")

	ok, err := f.svc.storage.AnswerGuidanceRequest(ctx, uuid.MustParse(out.GuidanceRequestID), "the environment was down; run it again")
	require.NoError(t, err)
	require.True(t, ok)
	f.svc.epicFlow.Sweep(ctx) // re-plans on the answer
	version := f.reload(t, f.epic.ID).PlanVersion
	require.Equal(t, 2, version)
	f.svc.afterEpicPlannerRan(ctx, f.epic.ID, version) // the planner adds nothing
	require.Equal(t, version, f.reload(t, f.epic.ID).PlanValidatedVersion)
	f.svc.epicFlow.Sweep(ctx)

	assert.Equal(t, checkID, f.reload(t, f.epic.ID).IntegrationChildID)
	// A sweep queued by finalization may be the one doing the rerun, so Sweep above can be a no-op.
	require.Eventually(t, func() bool { return f.status(t, checkID) == "ready" }, e2eWait, e2eTick)
	assert.Empty(t, f.pendingEscalations(t))

	// A later round that reaches review before its reviewer starts is not sent back again.
	_, err = f.svc.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: checkID, SessionUUID: uuid.NewString(), SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	f.force(t, checkID, "in_progress", "review")
	assert.False(t, f.svc.epicFlow.RerunIntegrationAfterFix(ctx, f.reload(t, f.epic.ID)))
}

func TestDeleteBacklogItem_should_RefuseAnEpicWithChildren(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	child := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
	del := func(id string) error {
		_, err := f.svc.DeleteBacklogItem(context.Background(), connect.NewRequest(&sessionv1.DeleteBacklogItemRequest{ItemId: id}))
		return err
	}
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(del(f.epic.ID)))
	f.reload(t, f.epic.ID)
	require.NoError(t, del(child.ID))
	require.NoError(t, del(f.epic.ID))
}

func TestHeldChild_should_SpendNoRemediationAttempt_And_KeepItsSession(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 1, 0)
	ctx := context.Background()
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})
	assert.False(t, f.svc.DispatchHeld(ctx, b.ID))
	f.move(t, a.ID, "in_progress")
	f.move(t, b.ID, "in_progress")
	require.True(t, f.svc.DispatchHeld(ctx, b.ID))

	_, err := f.svc.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: b.ID, SessionUUID: uuid.NewString(), SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	require.NoError(t, f.svc.RemediateStaleWorkSession(ctx, b.ID))
	sessions, err := f.svc.storage.ListItemSessions(ctx, b.ID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	assert.Nil(t, sessions[0].EndedAt, "a respawn that cannot happen must not end the session")

	_, err = f.svc.storage.MarkStuck(ctx, b.ID, domain.StuckReasonStaleWork, domain.BacklogStatusInProgress, "stale")
	require.NoError(t, err)
	_, err = f.svc.TriggerRemediationNow(ctx, connect.NewRequest(&sessionv1.TriggerRemediationNowRequest{ItemId: b.ID, Reason: sessionv1.StuckReason_STUCK_REASON_STALE_WORK}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
	open, err := f.svc.storage.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	row, ok := backlogdto.FindOpenStuckStateFor(open, b.ID, domain.StuckReasonStaleWork)
	require.True(t, ok)
	assert.Zero(t, row.RemediationAttempts)
}

func TestFlagOff_should_StopIntegrationFixesAndPromotion(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	checkID := f.failedCheck(t)
	idea, err := f.svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "idea", ParentID: f.epic.ID, Status: string(domain.BacklogStatusIdea), AcceptanceCriteria: childAC})
	require.NoError(t, err)
	f.svc.epicItemsFlag = func() bool { return false }

	out, err := f.svc.OnIntegrationChildFailed(ctx, checkID, []string{"api/x.go"})
	require.NoError(t, err)
	assert.Empty(t, out.FixChildID)
	assert.Empty(t, out.GuidanceRequestID)
	assert.False(t, out.Deferred)
	assert.Empty(t, f.pendingEscalations(t))

	require.NoError(t, f.svc.epicFlow.Promote(ctx, idea.ID))
	assert.Equal(t, "idea", f.status(t, idea.ID))
}

func TestEnsureEpicIntegrationChild_should_ReturnError_When_SiblingLinkFails(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	contract, tracer, slice := f.validPlan(t)
	siblings := []string{contract.ID, tracer.ID, slice.ID}
	_, err := f.svc.ensureEpicIntegrationChild(context.Background(), f.epic, siblings)
	require.NoError(t, err)

	// The integration child now exists, so a sibling that does not exist fails only at the edge.
	_, err = f.svc.ensureEpicIntegrationChild(context.Background(), f.epic, append(siblings, uuid.NewString()))
	require.Error(t, err, "a failed dependency edge must not be swallowed")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestNormalizeEpicItem_should_RejectChild_When_EpicAtChildLimit(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	for i := 0; i < epicplan.MaxChildren; i++ {
		_, err := f.svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID, Status: string(domain.BacklogStatusIdea)})
		require.NoError(t, err)
	}
	data := backlogdto.BacklogItemData{Title: "one too many", ParentID: f.epic.ID, AcceptanceCriteria: childAC, ItemSubtype: epicplan.SubtypeSlice}
	err := f.svc.NormalizeEpicItem(ctx, &data)
	require.ErrorIs(t, err, epicplan.ErrTooManyChildren)
}

func TestNormalizeEpicItem_should_NotCountIntegrationChild_When_CheckingChildLimit(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	for i := 0; i < epicplan.MaxChildren-1; i++ {
		_, err := f.svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID, Status: string(domain.BacklogStatusIdea)})
		require.NoError(t, err)
	}
	first := f.reload(t, mustListChildren(t, f, 0))
	_, _, err := f.svc.storage.Repo.CreateIntegrationChild(ctx, f.epic.ID, []string{first.ID}, "make e2e")
	require.NoError(t, err)

	data := backlogdto.BacklogItemData{Title: "last allowed", ParentID: f.epic.ID, AcceptanceCriteria: childAC, ItemSubtype: epicplan.SubtypeSlice}
	require.NoError(t, f.svc.NormalizeEpicItem(ctx, &data), "the integration child is not part of the planner's budget")
}

func mustListChildren(t *testing.T, f *epicDecompFixture, i int) string {
	t.Helper()
	children, err := f.svc.storage.Repo.ListEpicChildren(context.Background(), f.epic.ID)
	require.NoError(t, err)
	return children[i].ID
}

func TestEscalateEpic_should_OpenOneEscalation_When_CalledConcurrently(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	const callers = 8
	ids := make([]string, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i] = f.svc.escalateEpic(context.Background(), f.epic, "race", "why?")
		}()
	}
	wg.Wait()
	assert.Len(t, f.pendingEscalations(t), 1, "check-then-create must be atomic")
	for _, id := range ids {
		assert.Equal(t, ids[0], id)
	}
}

func TestEpicDispatchHold_should_CheckBudgetOncePerEpic_When_SweepHasManyChildren(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 5, 1000)
	for i := 0; i < 3; i++ {
		f.child(t, "c", epicplan.SubtypeContract, []string{string(rune('a' + i))})
	}
	var calls atomic.Int32
	f.svc.epicTokensFn = func(context.Context, string) int64 { calls.Add(1); return 10 }

	require.NoError(t, f.svc.DequeueNextQueuedItems(context.Background()))
	assert.Equal(t, int32(1), calls.Load(), "epic-wide checks are cached for the sweep")
}

func TestTriggerReplan_should_DropEpicLock_When_EpicIsFinished(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	_, err := f.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: f.epic.ID}))
	require.NoError(t, err)
	f.svc.epicLock(f.epic.ID)
	_, present := f.svc.epicLocks.Load(f.epic.ID)
	require.True(t, present)

	require.NoError(t, f.svc.TriggerReplan(context.Background(), f.epic.ID, "late", nil))
	_, present = f.svc.epicLocks.Load(f.epic.ID)
	assert.False(t, present, "a finished epic's lock must not leak")
}

// fakeTokenStore serves canned parse results by conversation UUID.
type fakeTokenStore struct {
	tokens.TokenStoreReader
	byUUID map[string]*tokens.ParseResult
}

func (f fakeTokenStore) GetByUUID(id string) *tokens.ParseResult { return f.byUUID[id] }

func TestSumSessionTokens_should_CountInputOutputAndCacheCreation_But_NotCacheReads(t *testing.T) {
	t.Parallel()
	store := fakeTokenStore{byUUID: map[string]*tokens.ParseResult{
		"conv-a": {TotalInput: 100, TotalOutput: 20, CacheCreation: 3, CacheRead: 100000},
		"conv-b": {TotalInput: 1, TotalOutput: 2, CacheCreation: 4, CacheRead: 5},
	}}
	convByTmux := map[string]string{"tmux-a": "conv-a", "tmux-b": "conv-b", "tmux-c": "conv-missing"}
	sessions := []backlogdto.ItemSessionSummary{{SessionUUID: "tmux-a"}, {SessionUUID: "tmux-b"}, {SessionUUID: "tmux-c"}, {SessionUUID: "unknown"}}

	assert.Equal(t, int64(100+20+3+1+2+4), sumSessionTokens(store, convByTmux, sessions))
}

func TestEpicSubscriber_should_DispatchDependentSibling_When_ChildReachesDone(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	bus := events.NewEventBus(8)
	exited := f.svc.StartEpicSubscriber(ctx, bus)
	t.Cleanup(func() {
		cancel()
		<-exited
	})
	contract := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
	slice := f.child(t, "slice", epicplan.SubtypeSlice, []string{"feature"}, contract.ID)
	require.NoError(t, f.svc.DequeueNextQueuedItems(ctx))
	require.Equal(t, "ready", f.status(t, slice.ID))
	_, err := f.svc.ArchiveBacklogItem(ctx, connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: contract.ID}))
	require.NoError(t, err)

	bus.Publish(doneEvent(contract, events.BacklogChangeStatusTransition, string(domain.BacklogStatusDone)))

	require.Eventually(t, func() bool { return f.status(t, slice.ID) == "in_progress" }, 10*time.Second, 5*time.Millisecond)
}

func TestHandleEpicEvent_should_Ignore_When_NotAnEpicChildDone(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	child := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
	parentless := &backlogdto.BacklogItemData{ID: uuid.NewString(), Title: "plain"}
	cases := []struct {
		name string
		ev   *events.Event
	}{
		{"nil event", nil},
		{"wrong event type", &events.Event{Type: events.EventSessionCreated}},
		{"no payload", &events.Event{Type: events.EventBacklogItemChanged}},
		{"not done", doneEvent(child, events.BacklogChangeStatusTransition, string(domain.BacklogStatusReview))},
		{"not a transition", doneEvent(child, events.BacklogChangeItemUpdated, string(domain.BacklogStatusDone))},
		{"parentless item", doneEvent(parentless, events.BacklogChangeStatusTransition, string(domain.BacklogStatusDone))},
	}
	for _, tc := range cases {
		f.svc.handleEpicEvent(ctx, tc.ev)
		assert.False(t, f.svc.epicSweepQueued.Load(), "%s must not queue a sweep", tc.name)
	}
	assert.Equal(t, "ready", f.status(t, child.ID), "nothing was dispatched")
}

// An epic dispatch creates git worktrees after its caller has returned, so Shutdown must wait for it.
func TestShutdown_should_WaitForBackgroundWork_And_RefuseMore(t *testing.T) {
	t.Parallel()
	svc := NewBacklogService(nil, nil, nil, nil, nil, nil)
	started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	open := sync.OnceFunc(func() { close(release) })
	t.Cleanup(open)
	svc.goBackground(func() {
		close(started)
		<-release
	})
	<-started
	go func() {
		svc.Shutdown()
		close(stopped)
	}()

	select {
	case <-stopped:
		t.Fatal("Shutdown returned while background work was running")
	case <-time.After(50 * time.Millisecond):
	}
	open()
	select {
	case <-stopped:
	case <-time.After(e2eWait):
		t.Fatal("Shutdown did not return")
	}

	svc.goBackground(func() { t.Error("background work started after Shutdown") })
	svc.background.Wait()
}

func doneEvent(item *backlogdto.BacklogItemData, kind events.BacklogChangeKind, newStatus string) *events.Event {
	return &events.Event{
		Type:               events.EventBacklogItemChanged,
		BacklogItemPayload: &events.BacklogItemEventPayload{Kind: kind, Item: item, NewStatus: newStatus},
	}
}
