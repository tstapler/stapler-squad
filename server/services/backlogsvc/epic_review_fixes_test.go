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
	"github.com/tstapler/stapler-squad/session/tokens"
)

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
