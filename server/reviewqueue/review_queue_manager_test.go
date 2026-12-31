package reviewqueue

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/deliverygate"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil"
)

// TestOnControllerStatusChange_NilContextBeforeStart_DoesNotPanic is the regression test
// for a nil-pointer panic: a ReactiveQueueManager constructed but never Start()ed has a nil
// rqm.ctx. A controller can report a status change before Start() runs (e.g. in a test
// fixture, or a race during startup), and OnControllerStatusChange used to read rqm.ctx.Done()
// directly instead of the baseContext() helper already used elsewhere in this file to guard
// exactly this case.
func TestOnControllerStatusChange_NilContextBeforeStart_DoesNotPanic(t *testing.T) {
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	poller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	t.Cleanup(eventBus.Close)

	rqm := NewReactiveQueueManager(queue, poller, eventBus, statusManager, nil)
	// rqm.ctx is intentionally nil here — Start() is never called.

	require.NotPanics(t, func() {
		rqm.OnControllerStatusChange(instance.NewWithData(fields.Data{Title: "never-started"}), detection.DetectedStatus(0))
	})

	// OnControllerStatusChange dispatches to a background goroutine; give it a moment to
	// run so a reintroduced nil-pointer panic surfaces in this test rather than crashing
	// the process asynchronously during an unrelated later test.
	time.Sleep(50 * time.Millisecond) //nolint:notimesleeptest negative check on a fire-and-forget goroutine with no completion signal or observable effect
}

// TestReactiveQueueManagerIntegration tests the full reactive queue workflow
func TestReactiveQueueManagerIntegration(t *testing.T) {
	// Setup components
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	reviewQueuePoller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	// Create manager
	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	// Start manager
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	// Wait for manager to initialize
	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}

	// Test 1: Add stream client
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	filters := &WatchReviewQueueFilters{
		InitialSnapshot:   true,
		IncludeStatistics: true,
	}

	eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
	defer reactiveQueueMgr.RemoveStreamClient(clientID)

	if clientID == "" {
		t.Fatal("Expected non-empty client ID")
	}

	// Drain any initial events (statistics from empty queue)
	drainEvents(eventCh, 100*time.Millisecond)

	// Test 2: Add item to queue and verify event
	item := &queuepkg.ReviewItem{
		SessionID:   "test-session-1",
		SessionName: "Test Session",
		Reason:      queuepkg.ReasonApprovalPending,
		Priority:    queuepkg.PriorityHigh,
		DetectedAt:  time.Now(),
		Context:     "Test context",
	}

	queue.Add(item)

	// Should receive ItemAdded event (may also get statistics)
	foundItemAdded := false
	timeout := time.After(1 * time.Second)
	for !foundItemAdded {
		select {
		case event := <-eventCh:
			if event.Event == nil {
				t.Fatal("Expected event to have data")
			}
			if _, ok := event.Event.(*sessionv1.ReviewQueueEvent_ItemAdded); ok {
				foundItemAdded = true
			}
			// Ignore statistics events
		case <-timeout:
			t.Fatal("Timeout waiting for ItemAdded event")
		}
	}

	// Test 3: Remove item and verify event
	queue.Remove("test-session-1")

	foundItemRemoved := false
	timeout = time.After(1 * time.Second)
	for !foundItemRemoved {
		select {
		case event := <-eventCh:
			if event.Event == nil {
				t.Fatal("Expected event to have data")
			}
			if _, ok := event.Event.(*sessionv1.ReviewQueueEvent_ItemRemoved); ok {
				foundItemRemoved = true
			}
			// Ignore statistics events
		case <-timeout:
			t.Fatal("Timeout waiting for ItemRemoved event")
		}
	}

	// Test 4: Publish user interaction event
	eventBus.Publish(events.NewUserInteractionEvent(
		"test-session-1",
		"terminal_input",
		"",
	))

	// Test 5: Publish session acknowledged event
	eventBus.Publish(events.NewSessionAcknowledgedEvent(
		"test-session-1",
		"user_acknowledged",
	))

	// Test 6: Remove stream client (channel will be closed asynchronously)
	reactiveQueueMgr.RemoveStreamClient(clientID)

	// Cleanup
	reactiveQueueMgr.Stop()
}

// TestOnItemAdded_EventBusBehavior_BUG001 verifies the BUG-001 fix:
// OnItemAdded must NOT publish to the EventBus for ReasonApprovalPending because
// the ApprovalHandler already broadcasts a richer notification via broadcastApprovalNotification.
// Publishing a second event here creates duplicate notification cards in the UI.
// All other reasons SHOULD publish to the EventBus for history/toast routing.
func TestOnItemAdded_EventBusBehavior_BUG001(t *testing.T) {
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	poller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)

	mgr := NewReactiveQueueManager(queue, poller, eventBus, statusManager, nil)

	// Subscribe to the EventBus to capture any notifications published by OnItemAdded.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eventCh, _ := eventBus.Subscribe(ctx)

	// ── Case 1: ReasonApprovalPending → NO EventBus event ──────────────────
	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:  "session-approval",
		Reason:     queuepkg.ReasonApprovalPending,
		Priority:   queuepkg.PriorityHigh,
		DetectedAt: time.Now(),
	})

	select {
	case ev := <-eventCh:
		t.Errorf("BUG-001 regression: expected NO EventBus event for ReasonApprovalPending, got type=%s", ev.Type)
	case <-time.After(100 * time.Millisecond):
		// Correct — no event emitted
	}

	// ── Case 2: ReasonInputRequired → EventBus notification SHOULD fire ────
	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:  "session-input",
		Reason:     queuepkg.ReasonInputRequired,
		Priority:   queuepkg.PriorityHigh,
		DetectedAt: time.Now(),
	})

	select {
	case ev := <-eventCh:
		if ev.Type != events.EventNotification {
			t.Errorf("expected EventNotification for ReasonInputRequired, got %s", ev.Type)
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("expected EventBus event for ReasonInputRequired, got none (timeout)")
	}

	// ── Case 3: ReasonErrorState → EventBus notification SHOULD fire ────────
	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:  "session-error",
		Reason:     queuepkg.ReasonErrorState,
		Priority:   queuepkg.PriorityMedium,
		DetectedAt: time.Now(),
	})

	select {
	case ev := <-eventCh:
		if ev.Type != events.EventNotification {
			t.Errorf("expected EventNotification for ReasonErrorState, got %s", ev.Type)
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("expected EventBus event for ReasonErrorState, got none (timeout)")
	}
}

// TestReactiveQueueManager_EventSessionDeleted_RemovesFromQueue verifies that
// publishing EventSessionDeleted removes the session from the review queue (UT-GO-03).
func TestReactiveQueueManager_EventSessionDeleted_RemovesFromQueue(t *testing.T) {
	mgr, poller, bus := newReactiveQueueTestSetup(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go mgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return poller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}
	defer mgr.Stop()

	// Add a session to the queue.
	const sessionID = "delete-target-session"
	mgr.queue.Add(&queuepkg.ReviewItem{
		SessionID:  sessionID,
		Reason:     queuepkg.ReasonInputRequired,
		Priority:   queuepkg.PriorityMedium,
		DetectedAt: time.Now(),
	})

	// Confirm it's in the queue.
	if items := mgr.queue.List(); len(items) == 0 {
		t.Fatal("expected item to be in queue before deletion")
	}

	// Publish EventSessionDeleted.
	bus.Publish(events.NewSessionDeletedEvent(sessionID))

	// Wait for the queue to be emptied.
	if err := testutil.WaitForCondition(func() bool {
		return len(mgr.queue.List()) == 0
	}, testutil.FastWaitConfig()); err != nil {
		t.Errorf("session was not removed from queue after EventSessionDeleted: queue len = %d", len(mgr.queue.List()))
	}
}

// TestReactiveQueueManager_EventSessionArchived_RemovesFromQueue verifies that
// publishing EventSessionArchived (soft-archival, e.g. archiveItemWorkSessions
// superseding a prior round) removes the session from the review queue the same
// way EventSessionDeleted does — regression for archived/superseded sessions
// leaving a permanently stuck "no activity" queue entry behind.
func TestReactiveQueueManager_EventSessionArchived_RemovesFromQueue(t *testing.T) {
	mgr, poller, bus := newReactiveQueueTestSetup(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go mgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return poller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}
	defer mgr.Stop()

	const sessionID = "archive-target-session"
	mgr.queue.Add(&queuepkg.ReviewItem{
		SessionID:  sessionID,
		Reason:     queuepkg.ReasonStale,
		Priority:   queuepkg.PriorityLow,
		DetectedAt: time.Now(),
	})

	if items := mgr.queue.List(); len(items) == 0 {
		t.Fatal("expected item to be in queue before archival")
	}

	bus.Publish(events.NewSessionArchivedEvent(sessionID))

	if err := testutil.WaitForCondition(func() bool {
		return len(mgr.queue.List()) == 0
	}, testutil.FastWaitConfig()); err != nil {
		t.Errorf("session was not removed from queue after EventSessionArchived: queue len = %d", len(mgr.queue.List()))
	}
}

// drainEvents drains all events from channel within timeout
func drainEvents(ch <-chan *sessionv1.ReviewQueueEvent, timeout time.Duration) {
	deadline := time.After(timeout)
	for {
		select {
		case <-ch:
			// Drain event
		case <-deadline:
			return
		}
	}
}

// TestReactiveQueueManagerMultipleClients tests multiple concurrent clients
func TestReactiveQueueManagerMultipleClients(t *testing.T) {
	// Setup
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	reviewQueuePoller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}

	// Add 3 clients
	numClients := 3
	clients := make([]struct {
		ch       <-chan *sessionv1.ReviewQueueEvent
		id       string
		ctx      context.Context
		cancel   context.CancelFunc
		received int
	}, numClients)

	for i := 0; i < numClients; i++ {
		clientCtx, clientCancel := context.WithCancel(context.Background())
		filters := &WatchReviewQueueFilters{
			InitialSnapshot:   false,
			IncludeStatistics: true,
		}
		eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
		clients[i].ch = eventCh
		clients[i].id = clientID
		clients[i].ctx = clientCtx
		clients[i].cancel = clientCancel
	}

	// Add item to queue
	item := &queuepkg.ReviewItem{
		SessionID:   "test-multi-1",
		SessionName: "Multi Test",
		Reason:      queuepkg.ReasonApprovalPending,
		Priority:    queuepkg.PriorityMedium,
		DetectedAt:  time.Now(),
	}
	queue.Add(item)

	// All clients should receive the event
	timeout := time.After(1 * time.Second)
	for i := 0; i < numClients; i++ {
		select {
		case <-clients[i].ch:
			clients[i].received++
		case <-timeout:
			t.Errorf("Client %d did not receive event", i)
		}
	}

	// Verify all clients received the event
	for i := 0; i < numClients; i++ {
		if clients[i].received != 1 {
			t.Errorf("Client %d expected 1 event, got %d", i, clients[i].received)
		}
	}

	// Cleanup
	for i := 0; i < numClients; i++ {
		clients[i].cancel()
		reactiveQueueMgr.RemoveStreamClient(clients[i].id)
	}

	reactiveQueueMgr.Stop()
}

// TestReactiveQueueManagerFiltering tests client-side filtering
func TestReactiveQueueManagerFiltering(t *testing.T) {
	// Setup
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	reviewQueuePoller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}

	// Add client with priority filter (only HIGH priority)
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	filters := &WatchReviewQueueFilters{
		PriorityFilter:    []queuepkg.Priority{queuepkg.PriorityHigh},
		InitialSnapshot:   false,
		IncludeStatistics: false,
	}

	eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
	defer reactiveQueueMgr.RemoveStreamClient(clientID)

	// Add HIGH priority item - should be received
	highItem := &queuepkg.ReviewItem{
		SessionID:  "high-priority",
		Reason:     queuepkg.ReasonApprovalPending,
		Priority:   queuepkg.PriorityHigh,
		DetectedAt: time.Now(),
	}
	queue.Add(highItem)

	select {
	case <-eventCh:
		// Expected - high priority item received
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Expected to receive high priority event")
	}

	// Add LOW priority item - should NOT be received
	lowItem := &queuepkg.ReviewItem{
		SessionID:  "low-priority",
		Reason:     queuepkg.ReasonIdleTimeout,
		Priority:   queuepkg.PriorityLow,
		DetectedAt: time.Now(),
	}
	queue.Add(lowItem)

	select {
	case event := <-eventCh:
		t.Errorf("Expected to NOT receive low priority event, but got: %v", event)
	case <-time.After(200 * time.Millisecond):
		// Expected - low priority filtered out
	}

	reactiveQueueMgr.Stop()
}

// A browser must learn at once that a queued item gained, changed or lost its approval:
// the buttons act on that ID and hook approvals expire within minutes.
func TestReactiveQueueManager_should_PublishItemUpdated_When_ApprovalChangesOnQueuedItem(t *testing.T) {
	t.Parallel()
	mgr, _, _ := newReactiveQueueTestSetupWithStorage(t)
	mgr.queue.Subscribe(mgr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, clientID := mgr.AddStreamClient(ctx, &WatchReviewQueueFilters{})
	defer mgr.RemoveStreamClient(clientID)
	add := func(approvalID string) {
		item := &queuepkg.ReviewItem{SessionID: "s", Reason: queuepkg.ReasonApprovalPending, Priority: queuepkg.PriorityHigh, Metadata: map[string]string{}}
		if approvalID != "" {
			item.Metadata["pending_approval_id"] = approvalID
		}
		mgr.queue.Add(item)
	}
	nextUpdate := func() *sessionv1.ReviewQueueItemUpdatedEvent {
		for {
			select {
			case event := <-events:
				if u := event.GetItemUpdated(); u != nil {
					return u
				}
			case <-time.After(time.Second):
				t.Fatal("no ItemUpdated event")
			}
		}
	}

	add("")
	for _, id := range []string{"approval-1", "approval-2", ""} {
		add(id)
		update := nextUpdate()
		require.Equal(t, "s", update.GetSessionId())
		require.Equal(t, id, update.GetItem().GetMetadata()["pending_approval_id"])
	}
}

// A client filtering by reason must be told when an item stops matching, or it keeps the
// old buttons until its fallback poll.
func TestReactiveQueueManager_should_PublishRemoval_When_ItemLeavesClientsFilter(t *testing.T) {
	t.Parallel()
	mgr, _, _ := newReactiveQueueTestSetupWithStorage(t)
	mgr.queue.Subscribe(mgr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	filter := &WatchReviewQueueFilters{ReasonFilter: []queuepkg.AttentionReason{queuepkg.ReasonApprovalPending}}
	events, clientID := mgr.AddStreamClient(ctx, filter)
	defer mgr.RemoveStreamClient(clientID)
	nextRemoval := func() string {
		for {
			select {
			case event := <-events:
				require.Nil(t, event.GetItemUpdated(), "a filtered-out item must not be sent")
				if r := event.GetItemRemoved(); r != nil {
					return r.GetSessionId()
				}
			case <-time.After(time.Second):
				t.Fatal("no ItemRemoved event")
			}
		}
	}
	add := func(id string, reason queuepkg.AttentionReason) {
		mgr.queue.Add(&queuepkg.ReviewItem{SessionID: id, Reason: reason, Priority: queuepkg.PriorityHigh})
	}

	add("moves", queuepkg.ReasonApprovalPending)
	add("moves", queuepkg.ReasonErrorState)
	require.Equal(t, "moves", nextRemoval())

	add("goes", queuepkg.ReasonApprovalPending)
	mgr.queue.Remove("goes")
	require.Equal(t, "goes", nextRemoval())
}

// TestReactiveQueueManagerEventTypes tests all event types
func TestReactiveQueueManagerEventTypes(t *testing.T) {
	// Setup
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	reviewQueuePoller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}

	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	filters := &WatchReviewQueueFilters{
		IncludeStatistics: true,
		InitialSnapshot:   false,
	}

	eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
	defer reactiveQueueMgr.RemoveStreamClient(clientID)

	// Test ItemAdded
	item := &queuepkg.ReviewItem{
		SessionID:  "test-events",
		Priority:   queuepkg.PriorityMedium,
		Reason:     queuepkg.ReasonInputRequired,
		DetectedAt: time.Now(),
	}
	queue.Add(item)

	event := waitForEvent(t, eventCh, "ItemAdded", 500*time.Millisecond)
	if _, ok := event.Event.(*sessionv1.ReviewQueueEvent_ItemAdded); !ok {
		t.Errorf("Expected ItemAdded, got %T", event.Event)
	}

	// Test ItemRemoved
	queue.Remove("test-events")

	event = waitForEvent(t, eventCh, "ItemRemoved", 500*time.Millisecond)
	if _, ok := event.Event.(*sessionv1.ReviewQueueEvent_ItemRemoved); !ok {
		t.Errorf("Expected ItemRemoved, got %T", event.Event)
	}

	reactiveQueueMgr.Stop()
}

// newAutoResolvedRemovalTestFixture builds the queue/poller/eventBus/storage
// fixture for TestOnItemRemoved_AutoResolvedByRule_SetsReasonAndRuleName as a
// helper rather than a literal copy of the setup block already repeated across
// this file's other ReactiveQueueManager tests.
func newAutoResolvedRemovalTestFixture(t *testing.T) (*queuepkg.ReviewQueue, *session.ReviewQueuePoller, *events.EventBus, *statusmgr.InstanceStatusManager, *session.Storage) {
	t.Helper()
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	reviewQueuePoller := session.NewReviewQueuePoller(queue, statusManager, nil)
	eventBus := events.NewEventBus(10)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}
	return queue, reviewQueuePoller, eventBus, statusManager, storage
}

// TestOnItemRemoved_AutoResolvedByRule_SetsReasonAndRuleName is the regression test for
// review finding #4: OnItemRemoved's Reason/AutoResolvedByRule field-setting logic had no
// assertion on the actual field values, only that an ItemRemoved event fired at all. This
// exercises the auto-resolved-by-rule removal path specifically (session.RemoveWithInfo with
// session.AutoResolvedByRuleRemoval) and asserts both fields on the emitted proto event.
func TestOnItemRemoved_AutoResolvedByRule_SetsReasonAndRuleName(t *testing.T) {
	queue, reviewQueuePoller, eventBus, statusManager, storage := newAutoResolvedRemovalTestFixture(t)

	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		t.Fatalf("manager failed to initialize: %v", err)
	}

	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	filters := &WatchReviewQueueFilters{
		IncludeStatistics: true,
		InitialSnapshot:   false,
	}

	eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
	defer reactiveQueueMgr.RemoveStreamClient(clientID)

	item := &queuepkg.ReviewItem{
		SessionID:  "test-auto-resolved",
		Priority:   queuepkg.PriorityHigh,
		Reason:     queuepkg.ReasonApprovalPending,
		DetectedAt: time.Now(),
	}
	queue.Add(item)
	waitForEvent(t, eventCh, "ItemAdded", 500*time.Millisecond)

	queue.RemoveWithInfo("test-auto-resolved", queuepkg.AutoResolvedByRuleRemoval("auto_resolved_by_rule"))

	event := waitForEvent(t, eventCh, "ItemRemoved", 500*time.Millisecond)
	removed, ok := event.Event.(*sessionv1.ReviewQueueEvent_ItemRemoved)
	require.True(t, ok, "expected ItemRemoved, got %T", event.Event)
	require.Equal(t, "auto_resolved_by_rule", removed.ItemRemoved.GetReason())
	require.Equal(t, "auto_resolved_by_rule", removed.ItemRemoved.GetAutoResolvedByRule())

	reactiveQueueMgr.Stop()
}

// Helper function to wait for an event with timeout
func waitForEvent(t *testing.T, eventCh <-chan *sessionv1.ReviewQueueEvent, eventType string, timeout time.Duration) *sessionv1.ReviewQueueEvent {
	t.Helper()
	select {
	case event := <-eventCh:
		if event == nil {
			t.Fatalf("Received nil event for %s", eventType)
		}
		return event
	case <-time.After(timeout):
		t.Fatalf("Timeout waiting for %s event", eventType)
		return nil
	}
}

// BenchmarkReactiveQueueManagerThroughput measures event processing throughput
func BenchmarkReactiveQueueManagerThroughput(b *testing.B) {
	// Setup
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	// Use a fast poll interval so event delivery isn't gated on the default 2s cycle.
	benchPollerCfg := session.DefaultReviewQueuePollerConfig()
	benchPollerCfg.PollInterval = 10 * time.Millisecond
	benchPollerCfg.SlowPollInterval = 10 * time.Millisecond
	reviewQueuePoller := session.NewReviewQueuePollerWithConfig(queue, statusManager, nil, benchPollerCfg)
	eventBus := events.NewEventBus(100)
	repo := session.NewTestEntRepository(b)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		b.Fatalf("Failed to create storage: %v", err)
	}

	reactiveQueueMgr := NewReactiveQueueManager(
		queue,
		reviewQueuePoller,
		eventBus,
		statusManager,
		storage,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reactiveQueueMgr.Start(ctx)

	if err := testutil.WaitForCondition(func() bool {
		return reviewQueuePoller.IsRunning()
	}, testutil.FastWaitConfig()); err != nil {
		b.Fatalf("manager failed to initialize: %v", err)
	}

	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	filters := &WatchReviewQueueFilters{
		IncludeStatistics: false,
		InitialSnapshot:   false,
	}

	eventCh, clientID := reactiveQueueMgr.AddStreamClient(clientCtx, filters)
	defer reactiveQueueMgr.RemoveStreamClient(clientID)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		queue.Add(&queuepkg.ReviewItem{
			SessionID:  fmt.Sprintf("bench-%d", i),
			Priority:   queuepkg.PriorityMedium,
			Reason:     queuepkg.ReasonInputRequired,
			DetectedAt: time.Now(),
		})
	}

	b.StopTimer()

	// Drain events delivered during the run. The event channel is buffered at 100;
	// at high b.N most events are dropped by publishToClients (by design — slow consumers
	// don't block the publisher). We verify at least one event arrived to confirm the
	// reactive path is wired, without blocking indefinitely.
	delivered := 0
	drain := time.After(200 * time.Millisecond)
drainLoop:
	for {
		select {
		case <-eventCh:
			delivered++
		case <-drain:
			break drainLoop
		}
	}
	if delivered == 0 {
		b.Fatalf("no events delivered: reactive observer not wired (added %d items)", b.N)
	}
	b.ReportMetric(float64(delivered)/float64(b.N)*100, "delivery%")

	reactiveQueueMgr.Stop()
}

// --------------------------------------------------------------------------
// Session ID resolution in review-queue notification events
// --------------------------------------------------------------------------

// newReactiveQueueTestSetup creates a ReactiveQueueManager with a real ReviewQueuePoller
// and event bus, returning both for use in tests.
func newReactiveQueueTestSetup(t *testing.T) (*ReactiveQueueManager, *session.ReviewQueuePoller, *events.EventBus) {
	t.Helper()
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("newReactiveQueueTestSetup: create storage: %v", err)
	}

	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	poller := session.NewReviewQueuePoller(queue, statusMgr, nil)
	bus := events.NewEventBus(32)
	t.Cleanup(bus.Close)

	mgr := NewReactiveQueueManager(queue, poller, bus, statusMgr, storage)
	return mgr, poller, bus
}

// TestOnItemAdded_NotificationUsesStableID verifies that when ReactiveQueueManager
// fires a notification for a newly-queued item, the event.SessionID is the session's
// UUID — not the title (which is what ReviewItem.SessionID holds as the queue key).
func TestOnItemAdded_NotificationUsesStableID(t *testing.T) {
	mgr, poller, bus := newReactiveQueueTestSetup(t)

	const sessionTitle = "stelekit"
	const sessionUUID = "aaaabbbb-1111-2222-3333-ffffffffffff"
	inst := instance.NewWithData(fields.Data{
		Title: sessionTitle,
		UUID:  sessionUUID,
	})
	poller.SetInstances([]*instance.Instance{inst})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	eventCh, _ := bus.Subscribe(ctx)

	// OnItemAdded is the callback fired by the queue when the poller adds an item.
	// ReviewItem.SessionID == inst.Title (the queue's key), as expected.
	item := &queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonInputRequired,
		Priority:    queuepkg.PriorityMedium,
		DetectedAt:  time.Now(),
	}
	mgr.OnItemAdded(item)

	// Collect events until we find the notification or time out.
	var gotID string
	deadline := time.After(2 * time.Second)
	for gotID == "" {
		select {
		case e := <-eventCh:
			if e.Type == events.EventNotification {
				gotID = e.SessionID
			}
		case <-deadline:
			t.Fatal("timed out waiting for notification event from OnItemAdded")
		}
	}

	if gotID != sessionUUID {
		t.Errorf("notification event.SessionID = %q, want UUID %q (title was %q)",
			gotID, sessionUUID, sessionTitle)
	}
}

// TestOnItemAdded_NotificationFallsBackToTitleWhenNoMatch verifies that when
// the poller has no matching instance, the raw title is used gracefully.
func TestOnItemAdded_NotificationFallsBackToTitleWhenNoMatch(t *testing.T) {
	mgr, _, bus := newReactiveQueueTestSetup(t)
	// No instances in poller — FindInstance will return nil.

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	eventCh, _ := bus.Subscribe(ctx)

	item := &queuepkg.ReviewItem{
		SessionID:   "orphan-session",
		SessionName: "orphan-session",
		Reason:      queuepkg.ReasonInputRequired,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	}
	mgr.OnItemAdded(item)

	var gotID string
	deadline := time.After(2 * time.Second)
	for gotID == "" {
		select {
		case e := <-eventCh:
			if e.Type == events.EventNotification {
				gotID = e.SessionID
			}
		case <-deadline:
			t.Fatal("timed out waiting for notification event")
		}
	}

	if gotID != "orphan-session" {
		t.Errorf("notification event.SessionID = %q, want raw title %q", gotID, "orphan-session")
	}
}

// fakeOneShotPRCreator is a test double for OneShotPRCreator that records every
// call so maybeAutoCreatePR's trigger behavior can be asserted without exercising
// the real headless LLM pool / claude binary.
type fakeOneShotPRCreator struct {
	mu     sync.Mutex
	calls  []string // sessionIDs passed to RunOneShotForSession
	prURL  string
	runErr error
}

func (f *fakeOneShotPRCreator) RunOneShotForSession(_ context.Context, sessionID, _ string, _ int32) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, sessionID)
	return f.prURL, f.runErr
}

func (f *fakeOneShotPRCreator) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// newReactiveQueueTestSetupWithStorage is like newReactiveQueueTestSetup but also
// returns the underlying *session.Storage, needed by tests that create backlog
// items / item sessions to exercise maybeAutoCreatePR's storage lookups.
func newReactiveQueueTestSetupWithStorage(t *testing.T) (*ReactiveQueueManager, *session.ReviewQueuePoller, *session.Storage) {
	t.Helper()
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	if err != nil {
		t.Fatalf("newReactiveQueueTestSetupWithStorage: create storage: %v", err)
	}

	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	poller := session.NewReviewQueuePoller(queue, statusMgr, nil)
	bus := events.NewEventBus(32)
	t.Cleanup(bus.Close)

	mgr := NewReactiveQueueManager(queue, poller, bus, statusMgr, storage)
	return mgr, poller, storage
}

// gateBusOn is the production wiring in miniature: a delivery gate (flag on or
// off) installed as mgr's bus publish filter and its Slack/webhook gate, seeded
// with insts. Hidden-session suppression is the gate's job, not the manager's.
func gateBusOn(t *testing.T, mgr *ReactiveQueueManager, flagOn bool, insts ...*instance.Instance) *deliverygate.Gate {
	t.Helper()
	gate := deliverygate.NewGate(deliverygate.WithFlagLoader(func() (deliverygate.FlagSettings, error) {
		return deliverygate.FlagSettings{Global: flagOn}, nil
	}))
	gate.Flags().Reload()
	mgr.eventBus.SetPublishFilter(gate.PublishFilter())
	mgr.SetQueueItemGate(gate.AllowQueueItem)
	gate.SeedFromInstances(insts)
	return gate
}

// TestMaybeAutoCreatePR_RunsOneShot_When_AutoCreatePREnabled verifies the opt-in
// "auto-create PR on Complete" policy (docs/tasks/backlog-feature-improvement.md,
// 2026-07-17 entry): when the backlog item behind a session has AutoCreatePR set
// and that session newly transitions to TASK_COMPLETE, the one-shot PR-creation
// prompt runs automatically — no manual Review Queue "Create PR" click required.
func TestMaybeAutoCreatePR_RunsOneShot_When_AutoCreatePREnabled(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/42"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "auto-create-pr item",
		Status:       string(domain.BacklogStatusInProgress),
		Priority:     3,
		AutoCreatePR: true,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "widgets-work-session"
	const sessionUUID = "cccc1111-2222-3333-4444-555566667777"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID})
	poller.SetInstances([]*instance.Instance{inst})

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	deadline := time.After(3 * time.Second)
	for fake.callCount() == 0 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for AutoCreatePR to invoke the one-shot PR runner")
		case <-time.After(20 * time.Millisecond):
		}
	}

	if got := fake.callCount(); got != 1 {
		t.Fatalf("expected exactly 1 one-shot call, got %d", got)
	}
	fake.mu.Lock()
	gotSessionID := fake.calls[0]
	fake.mu.Unlock()
	if gotSessionID != sessionUUID {
		t.Errorf("one-shot runner called with sessionID = %q, want stable UUID %q", gotSessionID, sessionUUID)
	}
}

// TestMaybeAutoCreatePR_DoesNothing_When_AutoCreatePRDisabled is the
// default-behavior guard: with AutoCreatePR left false (the default), a
// TASK_COMPLETE session must NOT trigger an automatic PR — the existing manual
// "Create PR" click in the Review Queue remains the only path.
func TestMaybeAutoCreatePR_DoesNothing_When_AutoCreatePRDisabled(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/99"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "manual-pr item",
		Status:   string(domain.BacklogStatusInProgress),
		Priority: 3,
		// AutoCreatePR intentionally omitted — defaults to false.
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "manual-work-session"
	const sessionUUID = "dddd1111-2222-3333-4444-555566667777"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID})
	poller.SetInstances([]*instance.Instance{inst})

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	assertNeverInvoked(t, fake, "AutoCreatePR=false must never invoke the one-shot PR runner")
}

// assertNeverInvoked polls fake.callCount() for a window instead of a single flat
// time.Sleep, failing immediately if the runner is ever invoked rather than only
// checking once after a fixed delay. Mirrors this file's existing "poll until"
// idiom (see TestOnItemAdded_NotificationUsesStableID) applied to a negative
// assertion.
func assertNeverInvoked(t *testing.T, fake *fakeOneShotPRCreator, msg string) {
	t.Helper()
	deadline := time.After(500 * time.Millisecond)
	for {
		if got := fake.callCount(); got > 0 {
			t.Fatalf("%s, got %d call(s)", msg, got)
		}
		select {
		case <-deadline:
			return
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// TestMaybeAutoCreatePR_DoesNothing_When_SessionNotBacklogLinked covers the
// guard that keeps this feature scoped to backlog work sessions: an ordinary
// session with no ItemSession row (most sessions in this app aren't backlog
// work items) must never trigger AutoCreatePR, even if it reaches
// TASK_COMPLETE. Regression guard for storage.GetItemSessionBySessionUUID's
// ErrNotFound branch in maybeAutoCreatePR.
func TestMaybeAutoCreatePR_DoesNothing_When_SessionNotBacklogLinked(t *testing.T) {
	mgr, poller, _ := newReactiveQueueTestSetupWithStorage(t)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/1"}
	mgr.SetOneShotRunner(fake)

	const sessionTitle = "ad-hoc-session"
	const sessionUUID = "eeee1111-2222-3333-4444-555566667777"
	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID})
	poller.SetInstances([]*instance.Instance{inst})
	// Deliberately no CreateBacklogItem / CreateItemSession call.

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	assertNeverInvoked(t, fake, "a session with no ItemSession row must never trigger AutoCreatePR")
}

// TestMaybeAutoCreatePR_DoesNothing_When_PRAlreadyExists covers the idempotency
// guard: a session that already has a GitHub PR URL (e.g. a prior automatic or
// manual run already created one) must not trigger a second one-shot run even
// if AutoCreatePR is true and the item re-enters the queue at TASK_COMPLETE.
func TestMaybeAutoCreatePR_DoesNothing_When_PRAlreadyExists(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/2"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "already-has-pr item",
		Status:       string(domain.BacklogStatusInProgress),
		Priority:     3,
		AutoCreatePR: true,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "already-has-pr-session"
	const sessionUUID = "ffff1111-2222-3333-4444-555566667777"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID, GitHubPRURL: "https://github.com/acme/widgets/pull/1"})
	poller.SetInstances([]*instance.Instance{inst})

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	assertNeverInvoked(t, fake, "a session that already has a PR must never trigger a second AutoCreatePR run")
}

// TestMaybeAutoCreatePR_DoesNothing_When_ReasonNotTaskComplete is the positive
// guard for the trigger condition itself: AutoCreatePR fires only for
// ReasonTaskComplete, not for any other AttentionReason that lands in the
// queue (approval pending, input required, etc.) even when AutoCreatePR is true.
func TestMaybeAutoCreatePR_DoesNothing_When_ReasonNotTaskComplete(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/3"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "not-yet-complete item",
		Status:       string(domain.BacklogStatusInProgress),
		Priority:     3,
		AutoCreatePR: true,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "not-yet-complete-session"
	const sessionUUID = "aaaa2222-3333-4444-5555-666677778888"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID})
	poller.SetInstances([]*instance.Instance{inst})

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonApprovalPending,
		Priority:    queuepkg.PriorityHigh,
		DetectedAt:  time.Now(),
	})

	assertNeverInvoked(t, fake, "a non-TASK_COMPLETE reason must never trigger AutoCreatePR")
}

// TestMaybeAutoCreatePR_TriggersViaOnQueueUpdated_When_ItemChangesReasonWhileQueued
// is the regression test for the CRITICAL gap found in code review: ReviewQueue.Add
// only fires OnItemAdded when the session's queue key is newly inserted
// (session/queue/queue.go's `exists` check). A session already queued for a
// different reason (e.g. ReasonIdle, when idle-timeout detection races ahead of
// the controller's completion-status detection) that later transitions to
// ReasonTaskComplete while remaining queued fires OnQueueUpdated instead — which
// must also trigger AutoCreatePR, or the feature silently misses this
// transition. Uses the real session.ReviewQueue (not direct OnItemAdded/
// OnQueueUpdated calls) so the observer wiring itself is exercised, not just
// maybeAutoCreatePR's internal logic.
func TestMaybeAutoCreatePR_TriggersViaOnQueueUpdated_When_ItemChangesReasonWhileQueued(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)
	mgr.queue.Subscribe(mgr) // wire the observer without a full Start() (no poller/event-bus loops needed)

	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/4"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "reason-changes-while-queued item",
		Status:       string(domain.BacklogStatusInProgress),
		Priority:     3,
		AutoCreatePR: true,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "reason-changes-while-queued-session"
	const sessionUUID = "bbbb2222-3333-4444-5555-666677778888"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{Title: sessionTitle, UUID: sessionUUID})
	poller.SetInstances([]*instance.Instance{inst})

	// Item first enters the queue for an unrelated reason — exists==false,
	// fires OnItemAdded, but Reason != TaskComplete so no trigger yet.
	mgr.queue.Add(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonIdle,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	// Same session, same queue key, now transitions to TaskComplete while
	// still present — exists==true, fires OnQueueUpdated, not OnItemAdded.
	mgr.queue.Add(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	deadline := time.After(3 * time.Second)
	for fake.callCount() == 0 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for AutoCreatePR to trigger via OnQueueUpdated after a reason change while queued")
		case <-time.After(20 * time.Millisecond):
		}
	}

	if got := fake.callCount(); got != 1 {
		t.Fatalf("expected exactly 1 one-shot call, got %d", got)
	}
}

// ─── AC4: OnItemAdded suppression for Hidden backlog-linked sessions ──────────

// T-LG-07: this test and ..._ReasonVariants pin
// that, with the delivery gate on (the default), a hidden session's routine
// TASK_COMPLETE/IDLE/STALE items are dropped by the gate, not by the manager.
//
// TestOnItemAdded_SuppressesNotification_When_SessionHidden verifies that a
// Hidden session (e.g. a headless triage/review worker) does not get a
// TASK_COMPLETE EventNotification published — Hidden sessions are excluded
// from the default session list/review queue UI, so routine completion
// notifications for them would be noise the operator can't act on directly.
func TestOnItemAdded_SuppressesNotification_When_SessionHidden(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "hidden-session backlog item",
		Status:   string(domain.BacklogStatusInProgress),
		Priority: 3,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionUUID = "aaaa1111-2222-3333-4444-555566667777"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "review",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{
		Title:  "review:153f8eac",
		UUID:   sessionUUID,
		Hidden: true,
	})
	poller.SetInstances([]*instance.Instance{inst})
	gateBusOn(t, mgr, true, inst)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	eventCh, _ := mgr.eventBus.Subscribe(ctx)

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:  "review:153f8eac",
		Reason:     queuepkg.ReasonTaskComplete,
		Priority:   queuepkg.PriorityLow,
		DetectedAt: time.Now(),
	})

	select {
	case ev := <-eventCh:
		t.Errorf("expected NO EventNotification for a Hidden session's TASK_COMPLETE, got type=%s", ev.Type)
	case <-time.After(300 * time.Millisecond):
		// Correct — no notification emitted.
	}
}

// TestOnItemAdded_SuppressesNotification_When_SessionHidden_ReasonVariants
// extends the base case to ReasonIdle and ReasonStale — the suppression must
// apply to all three "routine churn" reasons, not just TASK_COMPLETE.
func TestOnItemAdded_SuppressesNotification_When_SessionHidden_ReasonVariants(t *testing.T) {
	tests := []struct {
		name   string
		reason queuepkg.AttentionReason
	}{
		{"ReasonIdle", queuepkg.ReasonIdle},
		{"ReasonStale", queuepkg.ReasonStale},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title:    "hidden-session backlog item " + tc.name,
				Status:   string(domain.BacklogStatusInProgress),
				Priority: 3,
			})
			if err != nil {
				t.Fatalf("CreateBacklogItem: %v", err)
			}

			const sessionUUID = "aaaa1111-2222-3333-4444-555566667777"
			if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
				ItemID:      item.ID,
				SessionUUID: sessionUUID,
				SessionRole: "review",
			}); err != nil {
				t.Fatalf("CreateItemSession: %v", err)
			}

			inst := instance.NewWithData(fields.Data{
				Title:  "review:153f8eac",
				UUID:   sessionUUID,
				Hidden: true,
			})
			poller.SetInstances([]*instance.Instance{inst})
			gateBusOn(t, mgr, true, inst)

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			eventCh, _ := mgr.eventBus.Subscribe(ctx)

			mgr.OnItemAdded(&queuepkg.ReviewItem{
				SessionID:  "review:153f8eac",
				Reason:     tc.reason,
				Priority:   queuepkg.PriorityLow,
				DetectedAt: time.Now(),
			})

			select {
			case ev := <-eventCh:
				t.Errorf("expected NO EventNotification for a Hidden session's %s, got type=%s", tc.name, ev.Type)
			case <-time.After(300 * time.Millisecond):
				// Correct — no notification emitted.
			}
		})
	}
}

// TestOnItemAdded_PublishesNotification_When_SessionNotHidden_EvenIfBacklogLinked
// is the companion positive case: an ordinary (non-Hidden) backlog-linked
// session at TASK_COMPLETE must still get a notification, and that
// notification must carry item_id metadata resolved from the ItemSession
// linkage — proving the Hidden gate doesn't accidentally suppress the common
// case, and that metadata stamping actually reaches the published event.
func TestOnItemAdded_PublishesNotification_When_SessionNotHidden_EvenIfBacklogLinked(t *testing.T) {
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "visible-session backlog item",
		Status:   string(domain.BacklogStatusInProgress),
		Priority: 3,
	})
	if err != nil {
		t.Fatalf("CreateBacklogItem: %v", err)
	}

	const sessionTitle = "widgets-work-session"
	const sessionUUID = "bbbb1111-2222-3333-4444-555566667777"
	if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: "work",
	}); err != nil {
		t.Fatalf("CreateItemSession: %v", err)
	}

	inst := instance.NewWithData(fields.Data{
		Title:  sessionTitle,
		UUID:   sessionUUID,
		Hidden: false,
	})
	poller.SetInstances([]*instance.Instance{inst})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	eventCh, _ := mgr.eventBus.Subscribe(ctx)

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   sessionTitle,
		SessionName: sessionTitle,
		Reason:      queuepkg.ReasonTaskComplete,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),
	})

	var gotEvent *events.Event
	deadline := time.After(300 * time.Millisecond)
loop:
	for {
		select {
		case ev := <-eventCh:
			if ev.Type == events.EventNotification {
				gotEvent = ev
				break loop
			}
		case <-deadline:
			break loop
		}
	}

	if gotEvent == nil {
		t.Fatal("expected an EventNotification for a non-Hidden backlog-linked session, got none")
	}
	if got := gotEvent.NotificationMetadata["item_id"]; got != item.ID {
		t.Errorf("notification metadata item_id = %q, want %q", got, item.ID)
	}
	if got := gotEvent.NotificationMetadata["session_scoped"]; got != "true" {
		t.Errorf("notification metadata session_scoped = %q, want %q", got, "true")
	}
}

// TestOnItemAdded_PublishesNotification_When_SessionHidden_AndReasonIsErrorStateOrTestsFailing
// proves the suppression added above is correctly scoped: even a Hidden
// session must still surface a notification for ReasonErrorState/
// ReasonTestsFailing — those indicate a real problem an operator needs to
// see, unlike the routine TASK_COMPLETE/IDLE/STALE churn a headless worker
// generates in its ordinary course of operation.
func TestOnItemAdded_PublishesNotification_When_SessionHidden_AndReasonIsErrorStateOrTestsFailing(t *testing.T) {
	tests := []struct {
		name   string
		reason queuepkg.AttentionReason
	}{
		{"ReasonErrorState", queuepkg.ReasonErrorState},
		{"ReasonTestsFailing", queuepkg.ReasonTestsFailing},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)

			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title:    "hidden-session-with-problem backlog item " + tc.name,
				Status:   string(domain.BacklogStatusInProgress),
				Priority: 3,
			})
			if err != nil {
				t.Fatalf("CreateBacklogItem: %v", err)
			}

			const sessionUUID = "cccc9999-2222-3333-4444-555566667777"
			if _, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
				ItemID:      item.ID,
				SessionUUID: sessionUUID,
				SessionRole: "review",
			}); err != nil {
				t.Fatalf("CreateItemSession: %v", err)
			}

			inst := instance.NewWithData(fields.Data{
				Title:  "review:hidden-problem",
				UUID:   sessionUUID,
				Hidden: true,
			})
			poller.SetInstances([]*instance.Instance{inst})
			gateBusOn(t, mgr, true, inst)

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			eventCh, _ := mgr.eventBus.Subscribe(ctx)

			mgr.OnItemAdded(&queuepkg.ReviewItem{
				SessionID:  "review:hidden-problem",
				Reason:     tc.reason,
				Priority:   queuepkg.PriorityMedium,
				DetectedAt: time.Now(),
			})

			select {
			case ev := <-eventCh:
				if ev.Type != events.EventNotification {
					t.Errorf("expected EventNotification for Hidden session's %s, got %s", tc.name, ev.Type)
				}
			case <-time.After(300 * time.Millisecond):
				t.Errorf("expected EventNotification for Hidden session's %s, got none (timeout)", tc.name)
			}
		})
	}
}

// --------------------------------------------------------------------------
// Slack notification wiring (Epic 1.3, Story 1.3.1)
// --------------------------------------------------------------------------

// fakeSlackNotifierWiring is a test double for SlackNotifierWiring that records
// every call so OnItemAdded's Slack-wiring behavior can be asserted without a
// real *notify.SlackNotifier or network access.
type fakeSlackNotifierWiring struct {
	mu                                  sync.Mutex
	notifyReviewQueueItemCalls          int
	maybeNotifyQueueDepthThresholdCalls int
	thresholdFires                      bool // return value for MaybeNotifyQueueDepthThreshold
	gotDepth, gotThreshold              int
}

func (f *fakeSlackNotifierWiring) NotifyReviewQueueItem(ctx context.Context, cfg *config.Config, item *queuepkg.ReviewItem, dashboardURL string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifyReviewQueueItemCalls++
}

func (f *fakeSlackNotifierWiring) MaybeNotifyQueueDepthThreshold(ctx context.Context, cfg *config.Config, depth, threshold int, dashboardURL string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.maybeNotifyQueueDepthThresholdCalls++
	f.gotDepth = depth
	f.gotThreshold = threshold
	return f.thresholdFires
}

func (f *fakeSlackNotifierWiring) counts() (notify, maybeThreshold int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.notifyReviewQueueItemCalls, f.maybeNotifyQueueDepthThresholdCalls
}

// setTestSlackConfig points config.LoadConfig()/config.SaveConfig() at a fresh
// per-test temp directory (mirrors dependencies_test.go's
// TestBuildRuntimeDeps_should_ReadLiveConfigOnEveryCfgFnCall_When_ConfigJSONChangesAfterBoot
// pattern) and persists the given Slack settings so OnItemAdded's own
// config.LoadConfig() call sees them.
func setTestSlackConfig(t *testing.T, notifyOnQueueItem bool, queueDepthThreshold int) {
	t.Helper()
	envtest.NewIsolatedStateDir(t)
	cfg := config.LoadConfig()
	cfg.Slack.NotifyOnQueueItem = notifyOnQueueItem
	cfg.Slack.QueueDepthThreshold = queueDepthThreshold
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
}

// TestOnItemAdded_InvokesNotifyReviewQueueItem_When_SlackNotifierWired is the
// happy-path REQ-9 test (plan.md Story 1.3.1 AC1): a wired SlackNotifierWiring
// with NotifyOnQueueItem enabled and the depth threshold disabled (0) receives
// exactly one NotifyReviewQueueItem call for a ReasonTestsFailing item.
func TestOnItemAdded_InvokesNotifyReviewQueueItem_When_SlackNotifierWired(t *testing.T) {
	setTestSlackConfig(t, true, 0)

	mgr, _, _ := newReactiveQueueTestSetup(t)
	fake := &fakeSlackNotifierWiring{}
	mgr.SetSlackNotifier(fake)

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   "sess-1",
		SessionName: "sess-1",
		Reason:      queuepkg.ReasonTestsFailing,
		Priority:    queuepkg.PriorityHigh,
		DetectedAt:  time.Now(),
	})

	notify, maybeThreshold := fake.counts()
	if notify != 1 {
		t.Errorf("NotifyReviewQueueItem calls = %d, want 1", notify)
	}
	if maybeThreshold != 1 {
		t.Errorf("MaybeNotifyQueueDepthThreshold calls = %d, want 1 (always called under the wired guard, threshold=0 makes it a no-op internally)", maybeThreshold)
	}
}

// TestOnItemAdded_SkipsSlackNotifier_When_ReasonIsApprovalPending is the
// error/edge-path REQ-9 test (plan.md Story 1.3.1 AC2): a ReasonApprovalPending
// item never reaches the Slack notifier, avoiding the duplicate-card problem
// the existing eventBus.Publish guard already documents.
func TestOnItemAdded_SkipsSlackNotifier_When_ReasonIsApprovalPending(t *testing.T) {
	setTestSlackConfig(t, true, 5)

	mgr, _, _ := newReactiveQueueTestSetup(t)
	fake := &fakeSlackNotifierWiring{}
	mgr.SetSlackNotifier(fake)

	mgr.OnItemAdded(&queuepkg.ReviewItem{
		SessionID:   "sess-2",
		SessionName: "sess-2",
		Reason:      queuepkg.ReasonApprovalPending,
		Priority:    queuepkg.PriorityHigh,
		DetectedAt:  time.Now(),
	})

	notify, maybeThreshold := fake.counts()
	if notify != 0 {
		t.Errorf("NotifyReviewQueueItem calls = %d, want 0 for ReasonApprovalPending", notify)
	}
	if maybeThreshold != 0 {
		t.Errorf("MaybeNotifyQueueDepthThreshold calls = %d, want 0 for ReasonApprovalPending", maybeThreshold)
	}
}

// recordingSlackNotifierWiring is a SlackNotifierWiring test double whose
// methods make a real (headers-only) HTTP request against an httptest.Server
// in addition to recording call counts, giving
// TestOnItemAdded_Integration_DigestSuppressesPerItemNotification_When_BothWouldFire
// its "backed by httptest.Server" integration flavor (REQ-9's third row in
// validation.md) rather than a purely in-memory fake.
type recordingSlackNotifierWiring struct {
	mu                                  sync.Mutex
	notifyReviewQueueItemCalls          int
	maybeNotifyQueueDepthThresholdCalls int
	thresholdFires                      bool
	serverURL                           string
	requestPaths                        []string
}

func (f *recordingSlackNotifierWiring) ping(path string) {
	if f.serverURL == "" {
		return
	}
	resp, err := http.Get(f.serverURL + path)
	if err == nil {
		resp.Body.Close()
	}
	f.requestPaths = append(f.requestPaths, path)
}

func (f *recordingSlackNotifierWiring) NotifyReviewQueueItem(ctx context.Context, cfg *config.Config, item *queuepkg.ReviewItem, dashboardURL string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifyReviewQueueItemCalls++
	f.ping("/per-item")
}

func (f *recordingSlackNotifierWiring) MaybeNotifyQueueDepthThreshold(ctx context.Context, cfg *config.Config, depth, threshold int, dashboardURL string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.maybeNotifyQueueDepthThresholdCalls++
	f.ping("/digest")
	return f.thresholdFires
}

// TestOnItemAdded_Integration_DigestSuppressesPerItemNotification_When_BothWouldFire
// is the integration-path REQ-9 test (Task 1.3.1b): a real ReactiveQueueManager
// backed by a real session.ReviewQueue, with a fake SlackNotifierWiring backed by
// an httptest.Server, proves that when a threshold crossing would also fire a
// per-item notification on the same OnItemAdded call, only the digest fires —
// the plan's Unresolved Questions default.
func TestOnItemAdded_Integration_DigestSuppressesPerItemNotification_When_BothWouldFire(t *testing.T) {
	const threshold = 3
	setTestSlackConfig(t, true, threshold)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr, _, _ := newReactiveQueueTestSetup(t)
	fake := &recordingSlackNotifierWiring{serverURL: srv.URL, thresholdFires: true}
	mgr.SetSlackNotifier(fake)

	// Populate the real queue up to (threshold - 1) items first, without going
	// through OnItemAdded (mirrors this file's other integration test's direct
	// mgr.queue usage) — GetStatistics().TotalItems must reflect true queue
	// depth when the crossing item's own OnItemAdded call reads it.
	for i := 0; i < threshold-1; i++ {
		mgr.queue.Add(&queuepkg.ReviewItem{
			SessionID:   fmt.Sprintf("filler-%d", i),
			SessionName: fmt.Sprintf("filler-%d", i),
			Reason:      queuepkg.ReasonTestsFailing,
			Priority:    queuepkg.PriorityMedium,
			DetectedAt:  time.Now(),
		})
	}

	// The crossing item: queue depth becomes exactly `threshold` once added.
	crossingItem := &queuepkg.ReviewItem{
		SessionID:   "crossing-item",
		SessionName: "crossing-item",
		Reason:      queuepkg.ReasonTestsFailing,
		Priority:    queuepkg.PriorityHigh,
		DetectedAt:  time.Now(),
	}
	mgr.queue.Add(crossingItem)
	mgr.OnItemAdded(crossingItem)

	fake.mu.Lock()
	notify := fake.notifyReviewQueueItemCalls
	maybeThreshold := fake.maybeNotifyQueueDepthThresholdCalls
	fake.mu.Unlock()

	if maybeThreshold != 1 {
		t.Errorf("MaybeNotifyQueueDepthThreshold calls = %d, want 1", maybeThreshold)
	}
	if notify != 0 {
		t.Errorf("NotifyReviewQueueItem calls = %d, want 0 (suppressed by the digest firing on the same call)", notify)
	}
}

// T-LG-08: with the delivery gate's flag in either state the poller skips a
// Hidden session and the determiner turns a routine Add into Skip. Handed a
// routine item anyway, the manager publishes through the gate: nothing with the
// gate on (default), all three with it off (the rollback).
func TestReviewQueue_ShouldNeverEmitRoutineReasonsForHidden_WhenPollerSkipAndDetermineGateBothFlagStates(t *testing.T) {
	for _, flagOn := range []bool{false, true} {
		t.Run(fmt.Sprintf("flag_on=%v", flagOn), func(t *testing.T) {
			repo := session.NewTestEntRepository(t)
			storage, err := session.NewStorageWithRepository(repo)
			require.NoError(t, err)
			queue := queuepkg.NewReviewQueue()
			statusMgr := statusmgr.NewInstanceStatusManager()
			poller := session.NewReviewQueuePoller(queue, statusMgr, nil)
			bus := events.NewEventBus(32)
			t.Cleanup(bus.Close)
			gate := deliverygate.NewGate(deliverygate.WithFlagLoader(func() (deliverygate.FlagSettings, error) {
				return deliverygate.FlagSettings{Global: flagOn}, nil
			}))
			gate.Flags().Reload()
			bus.SetPublishFilter(gate.PublishFilter())
			mgr := NewReactiveQueueManager(queue, poller, bus, statusMgr, storage)

			hidden := instance.NewWithData(fields.Data{Title: "review:lg08", UUID: "lg08-uuid", Status: domain.Active, Hidden: true})
			poller.SetInstances([]*instance.Instance{hidden})
			gate.SeedFromInstances([]*instance.Instance{hidden})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			eventCh, _ := bus.Subscribe(ctx)

			// Layer 1: the poller never evaluates a hidden session.
			poller.CheckSession(hidden)
			require.Zero(t, queue.Count(), "poller must skip the hidden session")

			// Layer 2: the determiner downgrades a routine Add for it to Skip.
			determiner := session.NewDefaultStatusDeterminer(session.DefaultReviewQueuePollerConfig())
			res := determiner.Determine(hidden, "", statusmgr.InstanceStatusInfo{
				IsControllerActive: true, ClaudeStatus: detection.StatusSuccess,
			}, detection.NewStatusDetector(), session.DeterminerOptions{})
			require.Equal(t, session.DetectionActionSkip, res.Action)

			// Layer 3: handed the routine item anyway, only the gate decides.
			for _, reason := range []queuepkg.AttentionReason{queuepkg.ReasonTaskComplete, queuepkg.ReasonIdle, queuepkg.ReasonStale} {
				mgr.OnItemAdded(&queuepkg.ReviewItem{
					SessionID: "review:lg08", Reason: reason, Priority: queuepkg.PriorityLow, DetectedAt: time.Now(),
				})
			}
			// A sentinel published after the items bounds what the bus delivers.
			bus.Publish(events.NewNotificationEvent("", "", "lg08-sentinel",
				int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INFO), 1, "s", "s", nil))
			leaked := 0
			for {
				select {
				case ev := <-eventCh:
					if ev.Type == events.EventNotification && ev.NotificationID == "lg08-sentinel" {
						if flagOn {
							require.Zero(t, leaked, "gate on: hidden routine reasons must not reach the bus")
						} else {
							require.Equal(t, 1, leaked, "gate off: the rollback delivers routine task-complete; idle and stale never alert")
						}
						return
					}
					if ev.Type == events.EventNotification {
						leaked++
					}
				case <-ctx.Done():
					t.Fatal("sentinel never arrived")
				}
			}
		})
	}
}

func TestAutoCreate_ShouldShortCircuitOnlyOnOpenPROnCurrentBranch(t *testing.T) {
	cases := []struct {
		name     string
		state    domain.PRState
		head     string
		wantRuns bool
	}{
		{"merged PR on an earlier branch lets a new one be created", domain.PRStateMerged, "feat-a", true},
		{"merged PR on this branch does not block either", domain.PRStateMerged, "feat-b", true},
		{"open PR on another branch does not block", domain.PRStateOpen, "feat-a", true},
		{"open PR on this branch short-circuits", domain.PRStateOpen, "feat-b", false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)
			fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/42"}
			mgr.SetOneShotRunner(fake)
			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title: "auto-create item", Status: string(domain.BacklogStatusInProgress), Priority: 3, AutoCreatePR: true,
			})
			require.NoError(t, err)
			sessionUUID := fmt.Sprintf("dddd1111-2222-3333-4444-55556666777%d", i)
			_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: sessionUUID, SessionRole: "work"})
			require.NoError(t, err)

			inst := instance.NewWithData(fields.Data{Title: "multi-pr-session", UUID: sessionUUID, Branch: "feat-b", GitHubOwner: "acme", GitHubRepo: "widgets"})
			ref, err := domain.NewPRRef("", "acme", "widgets", 11)
			require.NoError(t, err)
			require.NoError(t, inst.AttachPR(ref, domain.AttachSourceBranchDiscovery,
				domain.PRInitial{State: tc.state, Terminal: tc.state.Terminal(), HeadBranch: tc.head}))
			poller.SetInstances([]*instance.Instance{inst})

			mgr.OnItemAdded(&queuepkg.ReviewItem{
				SessionID: "multi-pr-session", SessionName: "multi-pr-session",
				Reason: queuepkg.ReasonTaskComplete, Priority: queuepkg.PriorityLow, DetectedAt: time.Now(),
			})

			if !tc.wantRuns {
				assertNeverInvoked(t, fake, "an open PR on the current branch must short-circuit")
				return
			}
			deadline := time.After(3 * time.Second)
			for fake.callCount() == 0 {
				select {
				case <-deadline:
					t.Fatal("timed out waiting for the one-shot PR runner")
				case <-time.After(20 * time.Millisecond):
				}
			}
		})
	}
}

// autoCreatePRSessionWithOpenPR sets up an AutoCreatePR-enabled session whose
// Branch is empty and which already holds an open PR for branch feature-x.
func autoCreatePRSessionWithOpenPR(t *testing.T, gitInit bool, sessionUUID string) (*ReactiveQueueManager, *fakeOneShotPRCreator, *queuepkg.ReviewItem) {
	t.Helper()
	mgr, poller, storage := newReactiveQueueTestSetupWithStorage(t)
	fake := &fakeOneShotPRCreator{prURL: "https://github.com/acme/widgets/pull/1"}
	mgr.SetOneShotRunner(fake)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "empty-branch item", Status: string(domain.BacklogStatusInProgress), Priority: 3, AutoCreatePR: true,
	})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: sessionUUID, SessionRole: "work"})
	require.NoError(t, err)

	dir := t.TempDir()
	if gitInit {
		repo, gerr := gogit.PlainInit(dir, false)
		require.NoError(t, gerr)
		require.NoError(t, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, "refs/heads/feature-x")))
	}
	ref, err := domain.NewPRRef("", "acme", "widgets", 1)
	require.NoError(t, err)
	inst := instance.NewWithData(fields.Data{
		Title: "empty-branch", UUID: sessionUUID, Path: dir, HasPRLinks: true,
		PRs: []domain.PRView{{Ref: ref, State: domain.PRStateOpen, HeadBranch: "feature-x", SessionUUID: sessionUUID}},
	})
	poller.SetInstances([]*instance.Instance{inst})
	return mgr, fake, &queuepkg.ReviewItem{SessionID: "empty-branch", SessionName: "empty-branch", Reason: queuepkg.ReasonTaskComplete, Priority: queuepkg.PriorityLow, DetectedAt: time.Now()}
}

func TestMaybeAutoCreatePR_ShouldFallBackToCheckedOutBranch_WhenSnapshotBranchEmpty(t *testing.T) {
	mgr, fake, item := autoCreatePRSessionWithOpenPR(t, true, "eeee1111-2222-3333-4444-555566667777")
	mgr.OnItemAdded(item)
	mgr.wg.Wait()
	require.Zero(t, fake.callCount(), "the open PR on the checked-out branch must be seen, not a duplicate created")
}

func TestMaybeAutoCreatePR_ShouldNotCreate_WhenBranchUnknownAndSessionHoldsPRs(t *testing.T) {
	mgr, fake, item := autoCreatePRSessionWithOpenPR(t, false, "ffff1111-2222-3333-4444-555566667777")
	mgr.OnItemAdded(item)
	mgr.wg.Wait()
	require.Zero(t, fake.callCount(), "an unknown branch cannot prove no PR exists: fail closed")
}
