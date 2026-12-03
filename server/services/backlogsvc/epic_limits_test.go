package backlogsvc

import (
	"context"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

func (f *epicDecompFixture) spawn(id string) error {
	_, err := f.svc.SpawnSessionFromItem(context.Background(), connect.NewRequest(&sessionv1.SpawnSessionFromItemRequest{ItemId: id}))
	return err
}

func (f *epicDecompFixture) move(t *testing.T, id, to string) {
	t.Helper()
	_, err := f.svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: id, TargetStatus: to}))
	require.NoError(t, err)
}

func TestSpawnSessionFromItem_should_ApplyEpicCap_And_ClearHoldWhenItLaterSpawns(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 1, 0)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})
	require.NoError(t, f.spawn(a.ID))

	err := f.spawn(b.ID)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "a manual spawn cannot pass the cap: %v", err)
	require.Contains(t, f.stuckReasons(t, b.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP)

	f.move(t, a.ID, "review")
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(f.spawn(b.ID)), "a child in review still holds its slot")

	_, err = f.svc.ArchiveBacklogItem(context.Background(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: a.ID}))
	require.NoError(t, err)
	require.NoError(t, f.spawn(b.ID))
	assert.Empty(t, f.stuckReasons(t, b.ID), "the hold row goes once the child runs")
}

func TestAutoReopenAfterFailedReview_should_LeaveChildInReview_When_EpicIsAtCap(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 1, 0)
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})
	f.move(t, a.ID, "in_progress")
	f.move(t, a.ID, "review")
	f.move(t, b.ID, "in_progress")

	require.NoError(t, f.svc.AutoReopenAfterFailedReview(context.Background(), a.ID))
	assert.Equal(t, "review", f.status(t, a.ID), "reopening would put two children in progress under a cap of one")
	assert.Contains(t, f.stuckReasons(t, a.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP)
}

func TestEpicDispatchHold_should_Hold_When_EpicCannotBeLoaded(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	hold := f.svc.epicDispatchHold(context.Background(), &backlogdto.BacklogItemData{ID: uuid.NewString(), ParentID: uuid.NewString()}, epicSweepCache{})
	require.NotNil(t, hold, "what cannot be verified must not dispatch")
}

func TestEpicDispatchHold_should_Hold_When_PendingEscalationCannotBeRead(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pending, err := f.svc.pendingEscalation(ctx, f.epic.ID)
	require.Error(t, err, "pending=%v", pending)
	require.NotNil(t, f.svc.epicWideHold(ctx, f.epic))
}

func TestCreateEpicChild_should_NotPassTheChildLimit_When_CalledConcurrently(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	for i := 0; i < epicplan.MaxChildren-1; i++ {
		_, err := f.svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID})
		require.NoError(t, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = f.svc.CreateEpicChild(ctx, backlogdto.BacklogItemData{Title: "late", ParentID: f.epic.ID, ItemSubtype: epicplan.SubtypeSlice, AcceptanceCriteria: childAC, Status: string(domain.BacklogStatusIdea)})
		}()
	}
	wg.Wait()
	children, err := f.svc.storage.Repo.ListEpicChildren(ctx, f.epic.ID)
	require.NoError(t, err)
	assert.Len(t, children, epicplan.MaxChildren)
}

func TestEpicPlan_should_IgnoreAbandonedArchivedChildren(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	f.validPlan(t)
	bad := f.child(t, "slice without its contract", epicplan.SubtypeSlice, nil)
	_, err := f.svc.CompleteEpicPlanning(ctx, f.epic.ID)
	require.ErrorIs(t, err, ErrEpicPlanInvalid)
	_, err = f.svc.ArchiveBacklogItem(ctx, connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: bad.ID}))
	require.NoError(t, err)

	out, err := f.svc.CompleteEpicPlanning(ctx, f.epic.ID)
	require.NoError(t, err, "an abandoned child is no longer part of the plan")
	assert.Equal(t, 3, out.ChildCount)

	for i := 0; i < epicplan.MaxChildren-3; i++ {
		_, err = f.svc.CreateEpicChild(ctx, backlogdto.BacklogItemData{Title: "c", ParentID: f.epic.ID, ItemSubtype: epicplan.SubtypeSlice, AcceptanceCriteria: childAC})
		require.NoError(t, err, "child %d: an abandoned child does not use up the limit", i)
	}
}

func TestEpicDoneGate_should_FailClosed_When_PlanUnvalidatedOrChildUncovered(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	contract, tracer, slice := f.validPlan(t)
	out, err := f.svc.CompleteEpicPlanning(ctx, f.epic.ID)
	require.NoError(t, err)
	check := out.IntegrationChildID
	require.NoError(t, f.svc.epicFlow.Promote(ctx, check))
	for _, id := range []string{contract.ID, tracer.ID, slice.ID, check} {
		_, err := f.svc.storage.DebugForce(ctx, id, domain.BacklogStatusDone, instance.TriggeredByUser)
		require.NoError(t, err)
	}
	gate := func() error { return f.svc.storage.Repo.CheckEpicDoneGate(ctx, f.epic.ID) }
	require.NoError(t, gate(), "every child done and covered by a passed check")

	require.NoError(t, f.svc.storage.Repo.InvalidateEpicPlan(ctx, f.epic.ID))
	require.ErrorIs(t, gate(), backlogdto.ErrIntegrationCheckPending, "a plan being revised cannot close on an older check")
	ok, err := f.svc.storage.Repo.SetEpicPlanValidated(ctx, f.epic.ID, 1)
	require.NoError(t, err)
	require.True(t, ok)

	f.child(t, "added later", epicplan.SubtypeSlice, nil, contract.ID)
	require.ErrorIs(t, gate(), backlogdto.ErrIntegrationCheckPending, "a child the check never covered holds the epic")
}

func TestAfterEpicPlannerRan_should_Finalize_When_CallersDeadlineHasPassed(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	f.validPlan(t)
	require.NoError(t, f.svc.storage.Repo.InvalidateEpicPlan(context.Background(), f.epic.ID))
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	f.svc.afterEpicPlannerRan(expired, f.epic.ID, 1)

	epic := f.reload(t, f.epic.ID)
	assert.Equal(t, 1, epic.PlanValidatedVersion, "plan validation must not run on the triage write deadline")
	assert.NotEmpty(t, epic.IntegrationChildID)
}

func TestEpicPlannerRuns_should_BeCounted_NotJustFlagged(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	_, first, err := f.svc.epicFlow.BeginPlanner(ctx, f.epic.ID, "run-1")
	require.NoError(t, err)
	_, second, err := f.svc.epicFlow.BeginPlanner(ctx, f.epic.ID, "run-2")
	require.NoError(t, err)
	first()
	first()
	assert.True(t, f.svc.epicFlow.Busy(f.epic.ID), "the second run is still going")
	assert.False(t, f.svc.IsLivePlannerSession("run-1"))
	second()
	assert.False(t, f.svc.epicFlow.Busy(f.epic.ID))
}
