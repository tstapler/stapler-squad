package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/claudectl/claudectltest"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// makeAcknowledgedInstance creates a session instance with LastAcknowledged set after LastMeaningfulOutput,
// simulating a session the user has already dismissed from the review queue.
func makeAcknowledgedInstance(title string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{
		Title:  title,
		Status: domain.Active,
	})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Minute)
	inst.LastAcknowledged = time.Now().Add(-5 * time.Minute) // acked AFTER output
	// Keep the lock-free atomic shadows in sync with the plain fields set directly above —
	// IsAcknowledgedAfterOutput() reads only the atomic shadows (lastMeaningfulOutputNs,
	// lastAcknowledgedNs), not the plain time.Time fields, so tests that bypass the normal
	// write paths (UpdateTimestamps/MarkAcknowledged) must sync explicitly.
	inst.SyncAtomicTimestamps()
	return inst
}

// TestReviewQueuePoller_PreservesTimestampWhenStatusUnchanged verifies that
// the DetectedAt timestamp is only updated when the session's meaningful status changes,
// not on every poll cycle.
func TestReviewQueuePoller_PreservesTimestampWhenStatusUnchanged(t *testing.T) {
	t.Parallel()
	// Create review queue
	queue := queuepkg.NewReviewQueue()

	// Simulate initial detection: session added to queue
	initialTime := time.Now().Add(-5 * time.Minute)
	reason := queuepkg.ReasonIdleTimeout
	priority := queuepkg.PriorityLow
	context := "Timed out after 5m of inactivity"

	// First poll: add item to queue
	item1 := &queuepkg.ReviewItem{
		SessionID:   "test-session",
		SessionName: "test-session",
		Reason:      reason,
		Priority:    priority,
		DetectedAt:  initialTime,
		Context:     context,
	}
	queue.Add(item1)

	t.Logf("Initial add: Reason=%s, Priority=%s, DetectedAt=%s",
		reason, priority, initialTime.Format(time.RFC3339))

	// Simulate multiple poll cycles with unchanged status
	for i := 0; i < 5; i++ {
		// Simulate poller checking and re-adding with same status
		// This is what the fixed poller does
		detectedAt := time.Now()
		if existingItem, exists := queue.Get("test-session"); exists {
			// Preserve timestamp if status hasn't changed
			if existingItem.Reason == reason &&
				existingItem.Priority == priority &&
				existingItem.Context == context {
				detectedAt = existingItem.DetectedAt
			}
		}

		updatedItem := &queuepkg.ReviewItem{
			SessionID:   "test-session",
			SessionName: "test-session",
			Reason:      reason,
			Priority:    priority,
			DetectedAt:  detectedAt,
			Context:     context,
		}
		queue.Add(updatedItem)
	}

	// Get the item after multiple poll cycles
	finalItem, exists := queue.Get("test-session")
	if !exists {
		t.Fatal("Expected session to be in review queue")
	}

	// Verify timestamp was PRESERVED (not updated)
	if !finalItem.DetectedAt.Equal(initialTime) {
		t.Errorf("Expected timestamp to be preserved when status unchanged.\nInitial: %s\nAfter polls: %s\nDifference: %s",
			initialTime.Format(time.RFC3339Nano),
			finalItem.DetectedAt.Format(time.RFC3339Nano),
			finalItem.DetectedAt.Sub(initialTime))
	}

	t.Logf("✓ After 5 poll cycles: Timestamp preserved correctly at %s",
		finalItem.DetectedAt.Format(time.RFC3339))

	// Now simulate a status change
	newReason := queuepkg.ReasonApprovalPending
	newPriority := queuepkg.PriorityHigh
	newContext := "Waiting for approval to proceed"

	// Simulate poller detecting status change
	detectedAt := time.Now()
	if existingItem, exists := queue.Get("test-session"); exists {
		if existingItem.Reason == newReason &&
			existingItem.Priority == newPriority &&
			existingItem.Context == newContext {
			detectedAt = existingItem.DetectedAt
		}
	}

	changedItem := &queuepkg.ReviewItem{
		SessionID:   "test-session",
		SessionName: "test-session",
		Reason:      newReason,
		Priority:    newPriority,
		DetectedAt:  detectedAt,
		Context:     newContext,
	}
	queue.Add(changedItem)

	// Get the updated item
	updatedItem, _ := queue.Get("test-session")

	// Verify timestamp HAS changed (status changed)
	if updatedItem.DetectedAt.Equal(initialTime) {
		t.Errorf("Expected timestamp to update when status changed, but it remained: %s",
			initialTime.Format(time.RFC3339))
	}

	// Verify the reason changed
	if updatedItem.Reason != newReason {
		t.Errorf("Expected reason to change to %s, got %s", newReason, updatedItem.Reason)
	}

	// Verify priority changed
	if updatedItem.Priority != newPriority {
		t.Errorf("Expected priority to change to %s, got %s", newPriority, updatedItem.Priority)
	}

	t.Logf("✓ Status change detected: New timestamp=%s, Reason=%s, Priority=%s",
		updatedItem.DetectedAt.Format(time.RFC3339),
		updatedItem.Reason,
		updatedItem.Priority)
}

// TestReviewQueuePoller_ContextChangeUpdatesTimestamp verifies that
// changes to the Context field also trigger a timestamp update.
func TestReviewQueuePoller_ContextChangeUpdatesTimestamp(t *testing.T) {
	t.Parallel()
	// Create review queue
	queue := queuepkg.NewReviewQueue()

	// Manually add an item with initial context
	initialTime := time.Now().Add(-5 * time.Minute)
	item1 := &queuepkg.ReviewItem{
		SessionID:   "test-session",
		SessionName: "test-session",
		Reason:      queuepkg.ReasonIdleTimeout,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  initialTime,
		Context:     "Idle for 5 minutes",
	}
	queue.Add(item1)

	// Update with same reason/priority but different context
	item2 := &queuepkg.ReviewItem{
		SessionID:   "test-session",
		SessionName: "test-session",
		Reason:      queuepkg.ReasonIdleTimeout,
		Priority:    queuepkg.PriorityLow,
		DetectedAt:  time.Now(),            // New timestamp
		Context:     "Idle for 10 minutes", // Different context
	}

	// Simulate what the poller does: check existing item
	existingItem, exists := queue.Get("test-session")
	if !exists {
		t.Fatal("Expected item to exist in queue")
	}

	// Preserve timestamp if status unchanged
	if existingItem.Reason == item2.Reason &&
		existingItem.Priority == item2.Priority &&
		existingItem.Context == item2.Context {
		item2.DetectedAt = existingItem.DetectedAt
	}

	queue.Add(item2)

	// Get the updated item
	updatedItem, _ := queue.Get("test-session")

	// Since context changed, timestamp should be NEW (not preserved)
	if updatedItem.DetectedAt.Equal(initialTime) {
		t.Errorf("Expected timestamp to update when context changed, but it was preserved")
	}

	// Verify context was updated
	if updatedItem.Context != "Idle for 10 minutes" {
		t.Errorf("Expected context to be updated to 'Idle for 10 minutes', got '%s'", updatedItem.Context)
	}

	t.Logf("Context change correctly triggered timestamp update")
}

// TestReviewQueue_SortsByLastActivity verifies that review items are sorted
// by LastActivity timestamp, with most recent activity first (within same priority).
func TestReviewQueue_SortsByLastActivity(t *testing.T) {
	t.Parallel()
	// Create review queue
	queue := queuepkg.NewReviewQueue()

	// Create three sessions with same priority but different LastActivity times
	now := time.Now()

	// Session 1: Last activity 5 days ago
	item1 := &queuepkg.ReviewItem{
		SessionID:    "session-old",
		SessionName:  "session-old",
		Reason:       queuepkg.ReasonInputRequired,
		Priority:     queuepkg.PriorityMedium,
		DetectedAt:   now.Add(-5 * 24 * time.Hour),
		Context:      "Waiting for input",
		LastActivity: now.Add(-5 * 24 * time.Hour), // 5 days ago
	}

	// Session 2: Last activity 6 days ago (oldest)
	item2 := &queuepkg.ReviewItem{
		SessionID:    "session-oldest",
		SessionName:  "session-oldest",
		Reason:       queuepkg.ReasonInputRequired,
		Priority:     queuepkg.PriorityMedium,
		DetectedAt:   now.Add(-6 * 24 * time.Hour),
		Context:      "Waiting for input",
		LastActivity: now.Add(-6 * 24 * time.Hour), // 6 days ago
	}

	// Session 3: Last activity 10 days ago but had recent activity
	item3 := &queuepkg.ReviewItem{
		SessionID:    "session-recent",
		SessionName:  "session-recent",
		Reason:       queuepkg.ReasonInputRequired,
		Priority:     queuepkg.PriorityMedium,
		DetectedAt:   now.Add(-10 * 24 * time.Hour),
		Context:      "Waiting for input",
		LastActivity: now.Add(-1 * time.Hour), // 1 hour ago (most recent)
	}

	// Add items in random order
	queue.Add(item2)
	queue.Add(item1)
	queue.Add(item3)

	// Get sorted list
	items := queue.List()

	// Verify we have all 3 items
	if len(items) != 3 {
		t.Fatalf("Expected 3 items in queue, got %d", len(items))
	}

	// Verify sorting: most recent activity should be first
	if items[0].SessionID != "session-recent" {
		t.Errorf("Expected first item to be 'session-recent' (most recent activity), got '%s'", items[0].SessionID)
	}

	if items[1].SessionID != "session-old" {
		t.Errorf("Expected second item to be 'session-old', got '%s'", items[1].SessionID)
	}

	if items[2].SessionID != "session-oldest" {
		t.Errorf("Expected third item to be 'session-oldest' (least recent activity), got '%s'", items[2].SessionID)
	}

	// Verify the LastActivity times are in correct order
	if !items[0].LastActivity.After(items[1].LastActivity) {
		t.Error("First item should have more recent LastActivity than second item")
	}

	if !items[1].LastActivity.After(items[2].LastActivity) {
		t.Error("Second item should have more recent LastActivity than third item")
	}

	t.Logf("✓ Review queue correctly sorted by LastActivity (most recent first)")
	t.Logf("  1. %s - Last activity: %s ago", items[0].SessionID, detection.FormatDuration(time.Since(items[0].LastActivity)))
	t.Logf("  2. %s - Last activity: %s ago", items[1].SessionID, detection.FormatDuration(time.Since(items[1].LastActivity)))
	t.Logf("  3. %s - Last activity: %s ago", items[2].SessionID, detection.FormatDuration(time.Since(items[2].LastActivity)))
}

// newSimpleTestPoller creates a ReviewQueuePoller wired with a fresh queue and status manager,
// with nil storage (no persistence). Safe to use in unit tests.
func newSimpleTestPoller() *ReviewQueuePoller {
	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	return NewReviewQueuePoller(queue, statusMgr, nil)
}

// newSimpleTestPollerWithManager creates a ReviewQueuePoller and returns the concrete
// *InstanceStatusManager so tests can register controllers directly.
func newSimpleTestPollerWithManager() (*ReviewQueuePoller, *statusmgr.InstanceStatusManager) {
	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	return NewReviewQueuePoller(queue, statusMgr, nil), statusMgr
}

// newTestPollerInstance creates a minimal started/paused Instance for use in poller tests.
func newTestPollerInstance(title, uuid string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{
		Title:   title,
		UUID:    uuid,
		Status:  domain.Paused,
		Program: "claude",
	})
	inst.MarkStarted()
	return inst
}

// --- Instance management tests ---

// TestReviewQueuePoller_SetInstances_ReplacesAll verifies that SetInstances replaces
// all previously tracked instances with the provided slice.
func TestReviewQueuePoller_SetInstances_ReplacesAll(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	first := newTestPollerInstance("session-a", "uuid-a")
	second := newTestPollerInstance("session-b", "uuid-b")
	poller.SetInstances([]*instance.Instance{first, second})

	replacement := newTestPollerInstance("session-c", "uuid-c")
	poller.SetInstances([]*instance.Instance{replacement})

	got := poller.GetInstances()
	if len(got) != 1 {
		t.Fatalf("expected 1 instance after SetInstances, got %d", len(got))
	}
	if got[0].Title != "session-c" {
		t.Errorf("expected instance 'session-c', got %q", got[0].Title)
	}
}

// TestReviewQueuePoller_AddInstance_AppendsWithoutReplacing verifies that AddInstance
// appends a new instance without removing existing ones.
func TestReviewQueuePoller_AddInstance_AppendsWithoutReplacing(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	first := newTestPollerInstance("session-a", "uuid-a")
	poller.SetInstances([]*instance.Instance{first})

	second := newTestPollerInstance("session-b", "uuid-b")
	poller.AddInstance(second)

	got := poller.GetInstances()
	if len(got) != 2 {
		t.Fatalf("expected 2 instances after AddInstance, got %d", len(got))
	}
}

// TestReviewQueuePoller_RemoveInstance_ByTitle verifies that RemoveInstance removes
// the instance matching the given title and leaves others intact.
func TestReviewQueuePoller_RemoveInstance_ByTitle(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	a := newTestPollerInstance("session-a", "uuid-a")
	b := newTestPollerInstance("session-b", "uuid-b")
	poller.SetInstances([]*instance.Instance{a, b})

	poller.RemoveInstance("session-a")

	got := poller.GetInstances()
	if len(got) != 1 {
		t.Fatalf("expected 1 instance after RemoveInstance, got %d", len(got))
	}
	if got[0].Title != "session-b" {
		t.Errorf("expected remaining instance 'session-b', got %q", got[0].Title)
	}
}

// TestReviewQueuePoller_RemoveInstance_NotFound_NoError verifies that calling
// RemoveInstance with an unknown ID does not panic and leaves the list unchanged.
func TestReviewQueuePoller_RemoveInstance_NotFound_NoError(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	a := newTestPollerInstance("session-a", "uuid-a")
	poller.SetInstances([]*instance.Instance{a})

	// Should not panic.
	poller.RemoveInstance("nonexistent")

	got := poller.GetInstances()
	if len(got) != 1 {
		t.Errorf("expected list unchanged (1 instance), got %d", len(got))
	}
}

// TestReviewQueuePoller_GetMonitoredCount verifies that GetMonitoredCount returns
// the number of currently tracked instances.
func TestReviewQueuePoller_GetMonitoredCount(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	if poller.GetMonitoredCount() != 0 {
		t.Fatalf("expected 0 monitored instances initially, got %d", poller.GetMonitoredCount())
	}

	poller.SetInstances([]*instance.Instance{
		newTestPollerInstance("session-a", "uuid-a"),
		newTestPollerInstance("session-b", "uuid-b"),
		newTestPollerInstance("session-c", "uuid-c"),
	})

	if got := poller.GetMonitoredCount(); got != 3 {
		t.Errorf("expected 3 monitored instances, got %d", got)
	}
}

// TestReviewQueuePoller_FindInstance_ByTitle verifies that FindInstance returns
// the correct instance when looked up by title.
func TestReviewQueuePoller_FindInstance_ByTitle(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	a := newTestPollerInstance("session-a", "uuid-a")
	b := newTestPollerInstance("session-b", "uuid-b")
	poller.SetInstances([]*instance.Instance{a, b})

	found := poller.FindInstance("session-a")
	if found == nil {
		t.Fatal("expected to find instance 'session-a', got nil")
	}
	if found.Title != "session-a" {
		t.Errorf("expected Title 'session-a', got %q", found.Title)
	}
}

// TestReviewQueuePoller_FindInstance_ByUUID verifies that FindInstance returns
// the correct instance when looked up by UUID.
func TestReviewQueuePoller_FindInstance_ByUUID(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	a := newTestPollerInstance("session-a", "uuid-a")
	b := newTestPollerInstance("session-b", "uuid-b")
	poller.SetInstances([]*instance.Instance{a, b})

	found := poller.FindInstance("uuid-b")
	if found == nil {
		t.Fatal("expected to find instance by UUID 'uuid-b', got nil")
	}
	if found.UUID != "uuid-b" {
		t.Errorf("expected UUID 'uuid-b', got %q", found.UUID)
	}
}

// TestReviewQueuePoller_FindInstance_NotFound verifies that FindInstance returns
// nil when the given ID does not match any tracked instance.
func TestReviewQueuePoller_FindInstance_NotFound(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	poller.SetInstances([]*instance.Instance{
		newTestPollerInstance("session-a", "uuid-a"),
	})

	found := poller.FindInstance("nonexistent")
	if found != nil {
		t.Errorf("expected nil for unknown ID, got %+v", found)
	}
}

// --- Lifecycle tests ---

// TestReviewQueuePoller_IsRunning_InitiallyFalse verifies that a newly created
// poller reports IsRunning() == false before Start is called.
func TestReviewQueuePoller_IsRunning_InitiallyFalse(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	if poller.IsRunning() {
		t.Error("expected IsRunning() == false before Start(), got true")
	}
}

// TestDefaultReviewQueuePollerConfig_should_return5MinStalenessThreshold_When_Called
// is a regression guard for ADR-001-staleness-threshold-recalibration.md: the
// StalenessThreshold default was silently reduced from 5min to 2min with no
// documented rationale (see the ADR's git-archaeology section), causing a
// 37/41 false-positive "Stale" badge rate live. This pins the recalibrated
// value so a future edit can't silently drift it again without updating the
// ADR.
func TestDefaultReviewQueuePollerConfig_should_return5MinStalenessThreshold_When_Called(t *testing.T) {
	t.Parallel()
	cfg := DefaultReviewQueuePollerConfig()
	if cfg.StalenessThreshold != 5*time.Minute {
		t.Errorf("DefaultReviewQueuePollerConfig().StalenessThreshold = %s, want 5m", cfg.StalenessThreshold)
	}
}

// TestReviewQueuePoller_StartStop verifies that Start() transitions the poller to
// running and Stop() cleanly shuts it down.
func TestReviewQueuePoller_StartStop(t *testing.T) {
	t.Parallel()
	// Use a fast poll interval so the goroutine does minimal work during the test.
	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	cfg := DefaultReviewQueuePollerConfig()
	cfg.PollInterval = 100 * time.Millisecond
	cfg.ReconcileInterval = 0 // disable reconciliation to avoid tmux calls
	poller := NewReviewQueuePollerWithConfig(queue, statusMgr, nil, cfg)

	ctx := context.Background()
	poller.Start(ctx)
	t.Cleanup(poller.Stop)

	if !poller.IsRunning() {
		t.Error("expected IsRunning() == true after Start(), got false")
	}

	poller.Stop()

	// Wait up to 2s for the goroutine to finish.
	wait.RequireEventually(t, func() bool { return !poller.IsRunning() }, 2*time.Second, 5*time.Millisecond,
		"expected IsRunning() == false after Stop()")
}

// TestReviewQueuePoller_Start_Idempotent verifies that calling Start() twice does
// not spawn a second goroutine or panic.
func TestReviewQueuePoller_Start_Idempotent(t *testing.T) {
	t.Parallel()
	queue := queuepkg.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	cfg := DefaultReviewQueuePollerConfig()
	cfg.PollInterval = 100 * time.Millisecond
	cfg.ReconcileInterval = 0
	poller := NewReviewQueuePollerWithConfig(queue, statusMgr, nil, cfg)

	ctx := context.Background()
	poller.Start(ctx)
	t.Cleanup(poller.Stop)

	// Second Start() should be a no-op (logged as "already started").
	poller.Start(ctx)

	if !poller.IsRunning() {
		t.Error("expected IsRunning() == true after double Start()")
	}
}

// TestReviewQueuePoller_AcknowledgedSession_RemovedOnNextPoll verifies that a session
// acknowledged after its last meaningful output is removed from the queue on the next poll.
// This is the regression test for the "skip button wipes list but doesn't remove status" bug.
func TestReviewQueuePoller_AcknowledgedSession_RemovedOnNextPoll(t *testing.T) {
	t.Parallel()
	queue := queuepkg.NewReviewQueue()
	statusManager := statusmgr.NewInstanceStatusManager()
	poller := NewReviewQueuePollerWithConfig(queue, statusManager, nil, ReviewQueuePollerConfig{
		StalenessThreshold: 5 * time.Minute,
		IdleThreshold:      5 * time.Second,
	})

	inst := makeAcknowledgedInstance("acked-session")

	// Pre-populate queue to simulate session being visible before user clicked Skip.
	queue.Add(&queuepkg.ReviewItem{
		SessionID:   "acked-session",
		SessionName: "acked-session",
		Reason:      queuepkg.ReasonInputRequired,
		Priority:    queuepkg.PriorityMedium,
		DetectedAt:  time.Now().Add(-1 * time.Minute),
	})
	poller.AddInstance(inst)

	if _, exists := queue.Get("acked-session"); !exists {
		t.Fatal("precondition: session must be in queue before checkSession")
	}

	poller.checkSession(inst, nil)

	if _, exists := queue.Get("acked-session"); exists {
		t.Error("session should have been removed from queue after acknowledgment snooze")
	}
}

// TestReviewQueuePoller_AcknowledgedSession_ResurfacesAfterNewOutput verifies that
// a snoozed session re-enters the queue once new meaningful output arrives.
func TestReviewQueuePoller_AcknowledgedSession_ResurfacesAfterNewOutput(t *testing.T) {
	t.Parallel()
	inst := makeAcknowledgedInstance("resurface-session")

	// Simulate new output arriving AFTER the acknowledgment.
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second) // newer than LastAcknowledged
	inst.SyncAtomicTimestamps()                                  // re-sync atomic shadow after direct field write

	// IsAcknowledgedAfterOutput should now return false — new output supersedes ack.
	if inst.IsAcknowledgedAfterOutput() {
		t.Error("session with new output after acknowledgment should NOT be considered snoozed")
	}
}

// TestReviewQueuePoller_SkipIdleSession_StaysSuppressedAcrossPolls is the integration-level
// regression test for review_queue_determiner.go's suppressedByAck helper (wrapping
// IsAcknowledgedAfterOutput()): a session the user has "Skip"ped must not reappear in the
// review queue on the very next poll tick, or any subsequent tick, as long as no new
// terminal output arrives. Mirrors
// TestDefaultStatusDeterminer_IdleAckSuppression_StaysOutUntilNewOutput's scenario but
// drives it through a real ReviewQueuePoller + Instance across multiple checkSessionsSafe()
// ticks instead of calling Determine() directly — this is the actual "doesn't reappear on
// the very next poll tick" success metric, not just the pure-function unit test.
func TestReviewQueuePoller_SkipIdleSession_StaysSuppressedAcrossPolls(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	inst := instance.NewWithData(fields.Data{
		Title:  "skip-idle-session",
		UUID:   "uuid-skip-idle",
		Status: domain.Active,
	})
	inst.MarkStarted()

	// Idle long enough to cross the no-controller basicIdleThreshold (5s), but recent
	// enough to stay well under the default StalenessThreshold (5m) so ReasonStale never fires.
	past := time.Now().Add(-10 * time.Second)
	inst.CreatedAt = past
	inst.UpdatedAt = past
	inst.LastMeaningfulOutput = past
	inst.SyncAtomicTimestamps()

	// Pre-warm the content cache so GetContent() returns "" without needing a live tmux
	// session — same pattern as makeStaleInstance.
	poller.injectCachedContent(inst.Title, "")

	poller.AddInstance(inst)

	// Tick 1: the session is genuinely idle with no acknowledgment — must be added.
	if err := poller.checkSessionsSafe(); err != nil {
		t.Fatalf("checkSessionsSafe (tick 1) returned error: %v", err)
	}
	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("expected idle session to be added to the review queue on tick 1")
	}
	if item.Reason != queuepkg.ReasonIdle {
		t.Errorf("expected ReasonIdle on tick 1, got %v", item.Reason)
	}

	// Simulate the user clicking "Skip". The real skip handler
	// (server/services/reviewqueuerpc/review_queue_service.go's AcknowledgeSession) calls exactly this
	// method on the live instance — reuse it rather than reinventing the acknowledgment
	// mechanism by poking timestamp fields directly.
	inst.MarkAcknowledged()

	// Tick 2 (the very next poll after Skip): must not reappear.
	if err := poller.checkSessionsSafe(); err != nil {
		t.Fatalf("checkSessionsSafe (tick 2) returned error: %v", err)
	}
	if _, exists := poller.queue.Get(inst.Title); exists {
		t.Error("session must not reappear in the queue on the very next poll tick after Skip")
	}

	// Tick 3: still no new output — must remain suppressed.
	if err := poller.checkSessionsSafe(); err != nil {
		t.Fatalf("checkSessionsSafe (tick 3) returned error: %v", err)
	}
	if _, exists := poller.queue.Get(inst.Title); exists {
		t.Error("session must remain suppressed across a second subsequent poll tick with no new output")
	}
}

// TestReviewQueuePoller_ControllerSession_NotStarted_WithApproval_AddsToQueue verifies
// that sessions with GetController() != nil (controller wired but not yet started) are
// evaluated by the poller rather than skipped. When approval-prompt content is present in
// the terminal cache the session must appear in the review queue.
//
// This is the regression test for the bug where the early-return guard prevented any
// queue update for sessions with a non-nil controller, regardless of their actual state.
func TestReviewQueuePoller_ControllerSession_NotStarted_WithApproval_AddsToQueue(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	inst := instance.NewWithData(fields.Data{
		Title:  "controller-session",
		UUID:   "uuid-ctrl",
		Status: domain.Active,
	})
	inst.MarkStarted()

	// Wire a controller that is NOT started (ctx == nil → IsStarted() = false).
	// GetController() returns non-nil, but IsControllerActive will be false so the
	// no-controller terminal-content path runs.
	bareController := claudectl.NewBareForTest(inst.Title, inst)
	inst.SetControllerForTest(bareController)

	// Pre-populate the content cache with an approval prompt so the no-controller
	// detection path finds it without needing a live tmux session.
	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	poller.injectCachedContent(inst.Title, approvalContent)

	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with approval prompt must be added to the review queue")
	}
	if item.Reason != queuepkg.ReasonApprovalPending {
		t.Errorf("expected reason %s, got %s", queuepkg.ReasonApprovalPending, item.Reason)
	}
}

// TestReviewQueuePoller_ArchivedSession_ExcludedFromQueue verifies that a session with
// ArchivedAt set is skipped by shouldSkipSession and never added to the review queue —
// even when its cached terminal content would otherwise trigger an approval-pending
// detection. This is the regression test for the bug where archiveItemWorkSessions
// (server/services/backlog_service.go) sets Instance.ArchivedAt and kills the tmux pane
// during a backlog item reopen, but never sets Hidden or transitions Status to Stopped —
// so shouldSkipSession (which checked only Hidden/Status/Started) never excluded it, and
// the dead-paned session sat in the queue forever as a false ATTENTION_REASON_STALE entry.
// See docs/tasks/backlog-feature-improvement.md, 2026-08-02 entry.
func TestReviewQueuePoller_ArchivedSession_ExcludedFromQueue(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	inst := instance.NewWithData(fields.Data{
		Title:  "archived-session",
		UUID:   "uuid-archived",
		Status: domain.Active,
	})
	inst.MarkStarted()
	archivedAt := time.Now().Add(-1 * time.Hour)
	inst.ArchivedAt = &archivedAt

	// Sanity check the fix directly: shouldSkipSession must report true for an
	// archived instance regardless of any other state.
	if !poller.shouldSkipSession(inst) {
		t.Fatal("shouldSkipSession must return true for an instance with ArchivedAt set")
	}

	// Pre-populate the content cache with an approval prompt — if the poller did NOT
	// skip archived sessions, this content would cause it to be added to the queue via
	// the same no-controller detection path exercised in
	// TestReviewQueuePoller_ControllerSession_NotStarted_WithApproval_AddsToQueue.
	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	poller.injectCachedContent(inst.Title, approvalContent)

	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	if _, exists := poller.queue.Get(inst.Title); exists {
		t.Error("archived session must never be added to the review queue")
	}
}

// TestReviewQueuePoller_ControllerSession_Started_NeedsApproval_AddsToQueue verifies that
// sessions with an active (started) claudectl.ClaudeController that reports StatusNeedsApproval are
// added to the review queue via the controller-based detection path (lines 696-828).
func TestReviewQueuePoller_ControllerSession_Started_NeedsApproval_AddsToQueue(t *testing.T) {
	t.Parallel()
	poller, statusMgr := newSimpleTestPollerWithManager()

	// Use a mock claudectl.InstanceContext so GetCurrentStatus() returns StatusNeedsApproval
	// without requiring a real tmux session.
	approvalContent := "Yes, allow reading /home/user/file.go\nYes, allow once"
	ctrl, _ := claudectltest.NewController(approvalContent)

	inst := instance.NewWithData(fields.Data{
		Title:  "active-controller-session",
		UUID:   "uuid-active",
		Status: domain.Active,
	})
	inst.MarkStarted()
	ctrl.SetSessionNameForTest(inst.Title)

	// Mark the controller as started by setting a non-nil context.
	ctrl.MarkRunningForTest(t.Context())

	inst.SetControllerForTest(ctrl)
	statusMgr.RegisterController(inst.Title, ctrl)

	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with active controller reporting NeedsApproval must be in the review queue")
	}
	if item.Reason != queuepkg.ReasonApprovalPending {
		t.Errorf("expected reason %s, got %s", queuepkg.ReasonApprovalPending, item.Reason)
	}
	if item.Priority != queuepkg.PriorityHigh {
		t.Errorf("expected priority %s, got %s", queuepkg.PriorityHigh, item.Priority)
	}
}

// TestReviewQueuePoller_AcknowledgmentSnooze_ConditionLogic documents the bypass that
// caused the bug and asserts the corrected condition applies universally.
func TestReviewQueuePoller_AcknowledgmentSnooze_ConditionLogic(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		shouldAdd          bool
		priority           queuepkg.Priority
		isControllerActive bool
		wantOldBypassSkip  bool // true = old code SKIPPED the snooze (the bug)
	}{
		{
			name:               "input-required medium-priority active-controller (the bug scenario)",
			shouldAdd:          true,
			priority:           queuepkg.PriorityMedium,
			isControllerActive: true,
			wantOldBypassSkip:  true, // old code bypassed snooze → bug
		},
		{
			name:               "error-state urgent active-controller",
			shouldAdd:          true,
			priority:           queuepkg.PriorityUrgent,
			isControllerActive: true,
			wantOldBypassSkip:  true, // old code bypassed snooze → bug
		},
		{
			name:               "stale low-priority no-controller",
			shouldAdd:          true,
			priority:           queuepkg.PriorityLow,
			isControllerActive: false,
			wantOldBypassSkip:  false, // old code entered snooze block — worked correctly
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Reproduce the old condition that caused the bypass.
			// oldCondition=true  → snooze block is entered (not bypassed)
			// oldCondition=false → snooze block is skipped (bypassed = the bug)
			oldCondition := !tc.shouldAdd || tc.priority == queuepkg.PriorityLow || !tc.isControllerActive
			oldBypassed := !oldCondition
			if oldBypassed != tc.wantOldBypassSkip {
				t.Errorf("expected old-code bypass=%v for scenario %q, got bypass=%v (oldCondition=%v)",
					tc.wantOldBypassSkip, tc.name, oldBypassed, oldCondition)
			}

			// After the fix, IsAcknowledgedAfterOutput is checked unconditionally.
			// Verify the session state correctly reports "snoozed" after ack.
			inst := makeAcknowledgedInstance("test")
			if !inst.IsAcknowledgedAfterOutput() {
				t.Error("acknowledged session should report IsAcknowledgedAfterOutput=true")
			}
		})
	}
}

// makeStaleInstance creates a minimal Instance that will reach the staleness-check
// path in checkSession without calling tmux or git. The content cache is pre-warmed
// so getContent returns immediately without spawning a subprocess.
func makeStaleInstance(rqp *ReviewQueuePoller, title string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{
		Title:  title,
		Status: domain.Active,
	})
	inst.MarkStarted()
	// CreatedAt well in the past → GetTimeSinceLastMeaningfulOutput() > StalenessThreshold
	inst.CreatedAt = time.Now().Add(-10 * time.Minute)
	inst.UpdatedAt = inst.CreatedAt

	// Pre-warm content cache so getContent returns without calling inst.Preview() (tmux).
	rqp.injectCachedContent(title, "")

	return inst
}

// BenchmarkCheckSessionsConcurrent exercises the concurrent hot path of checkSessions
// with N stale sessions. It is the regression gate for hot-path log-mutex contention:
// if InfoLog.Printf calls are re-added to the staleness section of checkSession, the
// concurrent goroutines will serialise on the log mutex and ns/op will increase sharply.
//
// Run with: go test -bench=BenchmarkCheckSessionsConcurrent -benchmem ./session/
func BenchmarkCheckSessionsConcurrent(b *testing.B) {
	for _, n := range []int{1, 5, 10, 20} {
		b.Run(fmt.Sprintf("sessions-%d", n), func(b *testing.B) {
			queue := queuepkg.NewReviewQueue()
			statusMgr := statusmgr.NewInstanceStatusManager()
			cfg := DefaultReviewQueuePollerConfig()
			cfg.StalenessThreshold = 1 * time.Minute // ensure all instances are stale
			rqp := NewReviewQueuePollerWithConfig(queue, statusMgr, nil, cfg)

			instances := make([]*instance.Instance, n)
			for i := 0; i < n; i++ {
				instances[i] = makeStaleInstance(rqp, fmt.Sprintf("bench-session-%d", i))
			}
			rqp.SetInstances(instances)

			b.ResetTimer()
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				rqp.checkSessions()
			}
		})
	}
}

// --- reconcileSessions multi-socket regression tests ---
//
// Instances can be spread across multiple tmux server sockets. reconcileSessions
// previously derived a single socket from the first managed instance that had one
// set and queried tmux.ListAllSessions with only that socket, applying its result to
// every instance regardless of the instance's own socket. An instance on a different
// socket than the one picked would be checked against the wrong socket's live-session
// set -- falsely "not found" (if actually alive on its own socket) or falsely "alive"
// (if a same-named session happened to exist on the picked socket) -- causing sessions
// to flap between Active and Stopped depending on iteration order. These tests pin the
// fixed behavior: each instance's liveness is resolved against its own socket only.

// TestReviewQueuePoller_ReconcileSessions_ActiveInstancesOnDifferentSockets_StayIndependent
// is the direct regression test for the bug: two Active instances on different sockets,
// both genuinely alive on their own socket. Under the old single-socket assumption,
// whichever socket was NOT picked would see its instance falsely marked Stopped.
func TestReviewQueuePoller_ReconcileSessions_ActiveInstancesOnDifferentSockets_StayIndependent(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	instDefault := makeSocketTestInstance("default-socket-session", "session-default", "", domain.Active)
	instCustom := makeSocketTestInstance("custom-socket-session", "session-custom", "custom", domain.Active)
	poller.SetInstances([]*instance.Instance{instDefault, instCustom})

	// Each session is alive, but only on its own socket.
	querier.setLiveSessions("", "session-default")
	querier.setLiveSessions("custom", "session-custom")

	poller.reconcileSessions()

	if instDefault.Status != domain.Active {
		t.Errorf("default-socket instance: got status %v, want Active (it IS alive on its own socket \"\")", instDefault.Status)
	}
	if instCustom.Status != domain.Active {
		t.Errorf("custom-socket instance: got status %v, want Active (it IS alive on its own socket \"custom\")", instCustom.Status)
	}

	sockets := querier.socketsQueried()
	if len(sockets) != 2 {
		t.Fatalf("expected both sockets to be queried independently, got %v", sockets)
	}
}

// TestReviewQueuePoller_ReconcileSessions_TymuxBackend_NeverQueriedOrFlipped is
// the regression test for a real incident (tymux-validation-test,
// 2026-09-06/07): a tymux-backed instance has no tmux server socket at all,
// so it can never appear in a ListSessions result — reconcileSessions used to
// treat that as "not found in live sessions" and transition every tymux
// session to Stopped within one poll cycle, moments after creation. tymux
// liveness is push-based instead (the standing Attach stream's
// exit/reconnect-exhaustion callback), so reconcileSessions must skip tymux
// instances entirely — not just leave them Active, but never even query a
// socket on their behalf.
func TestReviewQueuePoller_ReconcileSessions_TymuxBackend_NeverQueriedOrFlipped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	tymuxInst := makeSocketTestInstance("tymux-session", "session-tymux", "tymux-only-socket", domain.Active)
	tymuxInst.Backend = domain.BackendTymux
	poller.SetInstances([]*instance.Instance{tymuxInst})

	// Deliberately do NOT call querier.setLiveSessions for "tymux-only-socket"
	// — if reconcileSessions ever queries it, ListSessions returns an empty
	// live set and the old bug (flip to Stopped) would reproduce immediately.

	poller.reconcileSessions()

	if tymuxInst.Status != domain.Active {
		t.Errorf("tymux instance: got status %v, want Active (untouched — tymux liveness isn't polled here)", tymuxInst.Status)
	}
	if sockets := querier.socketsQueried(); len(sockets) != 0 {
		t.Errorf("expected reconcileSessions to never query a tymux-backed instance's socket, got %v", sockets)
	}
}

// TestReviewQueuePoller_ReconcileSessions_MixedBackends_TmuxStillReconciled
// covers the actual rollout scenario the all-tymux test above doesn't:
// tmux and tymux instances coexisting, including sharing a socket string.
// The tymux instance must never be queried/flipped and the tmux instance
// must still be reconciled normally against its own real socket data.
func TestReviewQueuePoller_ReconcileSessions_MixedBackends_TmuxStillReconciled(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	tmuxInst := makeSocketTestInstance("tmux-session", "session-tmux", "shared-socket", domain.Active)
	tymuxInst := makeSocketTestInstance("tymux-session", "session-tymux-name", "shared-socket", domain.Active)
	tymuxInst.Backend = domain.BackendTymux
	poller.SetInstances([]*instance.Instance{tmuxInst, tymuxInst})

	// tmux session genuinely alive; the tymux instance's name is deliberately
	// absent -- if it leaked into the query, this socket's live set wouldn't
	// contain it and it would wrongly flip to Stopped.
	querier.setLiveSessions("shared-socket", "session-tmux")

	poller.reconcileSessions()

	if tmuxInst.Status != domain.Active {
		t.Errorf("tmux instance: got status %v, want Active", tmuxInst.Status)
	}
	if tymuxInst.Status != domain.Active {
		t.Errorf("tymux instance: got status %v, want Active (never touched)", tymuxInst.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_StoppedInstancesOnDifferentSockets_ReviveIndependently
// covers the Stopped→Active direction: only the instance actually alive on its own
// socket should revive; the other must stay Stopped.
func TestReviewQueuePoller_ReconcileSessions_StoppedInstancesOnDifferentSockets_ReviveIndependently(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	instDefault := makeSocketTestInstance("default-socket-session", "session-default", "", domain.Stopped)
	instCustom := makeSocketTestInstance("custom-socket-session", "session-custom", "custom", domain.Stopped)
	poller.SetInstances([]*instance.Instance{instDefault, instCustom})

	// Default-socket session came back; custom-socket session is still gone.
	querier.setLiveSessions("", "session-default")
	querier.setLiveSessions("custom") // empty: nothing alive there

	poller.reconcileSessions()

	if instDefault.Status != domain.Active {
		t.Errorf("default-socket instance: got status %v, want Active (revived)", instDefault.Status)
	}
	if instCustom.Status != domain.Stopped {
		t.Errorf("custom-socket instance: got status %v, want Stopped (still not found on its own socket)", instCustom.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_StoppedWithDeadPane_StaysStopped is the
// regression test for the 2026-09-06 incident: remain-on-exit keeps a tmux pane
// object alive as a "Pane is dead (signal N, ...)" placeholder after the wrapped
// program exits, so liveSessions[name] alone cannot distinguish "pane exists with
// a live process" from "pane exists, program already dead". Blindly reviving on
// pane existence alone left sessions stuck showing Active with no live process
// behind them -- frozen terminal, no response to input or resize.
func TestReviewQueuePoller_ReconcileSessions_StoppedWithDeadPane_StaysStopped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	mock := &procbackendtest.MockTmuxManager{
		TmuxSessionName:  "session-dead-pane",
		IsAliveReturn:    true,
		HasSessionReturn: true,
		PaneExitDead:     true, // remain-on-exit placeholder: wrapped program already exited
		PaneExitCode:     1,
		PaneExitSignal:   "",
	}
	inst := instance.NewWithData(fields.Data{
		Title:            "dead-pane-session",
		Status:           domain.Stopped,
		IsManaged:        true,
		TmuxServerSocket: "",
	})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))
	inst.MarkStarted()
	poller.SetInstances([]*instance.Instance{inst})

	querier.setLiveSessions("", "session-dead-pane")

	poller.reconcileSessions()

	if inst.Status != domain.Stopped {
		t.Errorf("got status %v, want Stopped (pane object exists but wrapped program has exited -- must not be reported Active)", inst.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_StoppedWithLivePane_RevivesToActive proves
// the companion positive case still works: a genuinely live process (not just a
// live pane object) does revive to Active, so the dead-pane check above isn't
// blocking legitimate revival.
func TestReviewQueuePoller_ReconcileSessions_StoppedWithLivePane_RevivesToActive(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	mock := &procbackendtest.MockTmuxManager{
		TmuxSessionName:  "session-live-pane",
		IsAliveReturn:    true,
		HasSessionReturn: true,
		PaneExitDead:     false, // wrapped program still running
	}
	inst := instance.NewWithData(fields.Data{
		Title:            "live-pane-session",
		Status:           domain.Stopped,
		IsManaged:        true,
		TmuxServerSocket: "",
	})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))
	inst.MarkStarted()
	poller.SetInstances([]*instance.Instance{inst})

	querier.setLiveSessions("", "session-live-pane")

	poller.reconcileSessions()

	if inst.Status != domain.Active {
		t.Errorf("got status %v, want Active (pane's wrapped program is genuinely still running)", inst.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_ServerDownOnOneSocket_DoesNotAffectOthers
// verifies that a down tmux server on one socket only skips reconciliation for
// instances on that socket, not for instances on other, healthy sockets.
func TestReviewQueuePoller_ReconcileSessions_ServerDownOnOneSocket_DoesNotAffectOthers(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	instDefault := makeSocketTestInstance("default-socket-session", "session-default", "", domain.Active)
	instCustom := makeSocketTestInstance("custom-socket-session", "session-custom", "custom", domain.Active)
	poller.SetInstances([]*instance.Instance{instDefault, instCustom})

	querier.setLiveSessions("", "session-default")
	querier.setDown("custom", true)

	poller.reconcileSessions()

	if instDefault.Status != domain.Active {
		t.Errorf("default-socket instance: got status %v, want Active (its own socket is healthy)", instDefault.Status)
	}
	// custom's server is down, so reconciliation for it is skipped this pass -- it
	// must NOT be marked Stopped just because its socket happened to be unreachable.
	if instCustom.Status != domain.Active {
		t.Errorf("custom-socket instance: got status %v, want Active (server-down must skip, not falsely mark Stopped)", instCustom.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_CrashedButTmuxAlive_RevivesToActive is the
// regression test for the Crashed defensive-symmetry case mirroring the existing
// Hibernated-but-alive handling: a Crashed session normally has no live tmux session
// (MarkCrashed kills it before setting the status), but if one is found alive anyway
// (e.g. an external `tmux new-session` reused the same name), reconcileSessions must
// bring it back in sync rather than leaving it stuck showing the Crashed banner over
// a live pane.
func TestReviewQueuePoller_ReconcileSessions_CrashedButTmuxAlive_RevivesToActive(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	instCrashed := makeSocketTestInstance("crashed-session", "session-crashed", "", domain.Crashed)
	poller.SetInstances([]*instance.Instance{instCrashed})

	querier.setLiveSessions("", "session-crashed")

	poller.reconcileSessions()

	if instCrashed.Status != domain.Active {
		t.Errorf("crashed instance found alive in tmux: got status %v, want Active (revived)", instCrashed.Status)
	}
}

// TestReviewQueuePoller_ReconcileSessions_CrashedAndTmuxGone_StaysUntouched verifies the
// expected steady state: a Crashed session with no live tmux session (the normal case,
// since MarkCrashed already killed it) is left alone -- not silently resurrected.
func TestReviewQueuePoller_ReconcileSessions_CrashedAndTmuxGone_StaysUntouched(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	instCrashed := makeSocketTestInstance("crashed-session", "session-crashed", "", domain.Crashed)
	poller.SetInstances([]*instance.Instance{instCrashed})

	querier.setLiveSessions("") // nothing alive

	poller.reconcileSessions()

	if instCrashed.Status != domain.Crashed {
		t.Errorf("crashed instance with no live tmux session: got status %v, want Crashed (untouched)", instCrashed.Status)
	}
}

// TestReviewQueuePoller_ShouldSkipSession_SkipsCrashed pins shouldSkipSession's Crashed
// exclusion: a Crashed session must not be checked for review-queue attention reasons --
// it already surfaces via its own distinct status/banner, and MarkCrashed already killed
// its tmux session, so there is no live pane content to inspect.
func TestReviewQueuePoller_ShouldSkipSession_SkipsCrashed(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	inst := makeSocketTestInstance("crashed-session", "session-crashed", "", domain.Crashed)
	inst.MarkStarted()

	if !poller.shouldSkipSession(inst) {
		t.Error("expected shouldSkipSession(Crashed instance) to be true")
	}
}

// TestReviewQueuePoller_ShouldSkipSession_SkipsHibernatedAndPermanentlyFailed pins the
// gap closed by switching shouldSkipSession to Status.IsSuspended(): Hibernated and
// PermanentlyFailed sessions have no live tmux pane either (hibernation explicitly kills
// the tmux session; PermanentlyFailed is terminal, awaiting an explicit Retry), so they
// must be excluded from review-queue attention-reason checks exactly like
// Stopped/Paused/Crashed already were.
func TestReviewQueuePoller_ShouldSkipSession_SkipsHibernatedAndPermanentlyFailed(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()

	hibernated := makeSocketTestInstance("hibernated-session", "session-hibernated", "", domain.Hibernated)
	hibernated.MarkStarted()
	if !poller.shouldSkipSession(hibernated) {
		t.Error("expected shouldSkipSession(Hibernated instance) to be true")
	}

	permFailed := makeSocketTestInstance("perm-failed-session", "session-perm-failed", "", domain.PermanentlyFailed)
	permFailed.MarkStarted()
	if !poller.shouldSkipSession(permFailed) {
		t.Error("expected shouldSkipSession(PermanentlyFailed instance) to be true")
	}
}

// stubApprovalMetadataProvider is a minimal ApprovalMetadataProvider for tests. It records
// each key it was queried with so tests can assert lookup order.
type stubApprovalMetadataProvider struct {
	bySessionID map[string][]domain.ApprovalMetadata
	queried     []string
}

func (s *stubApprovalMetadataProvider) GetApprovalMetadataBySession(sessionID string) []domain.ApprovalMetadata {
	s.queried = append(s.queried, sessionID)
	return s.bySessionID[sessionID]
}

// TestReviewQueuePoller_EnrichesApprovalMetadata_ByUUID is the regression test for the bug
// fixed alongside this test: ApprovalHandler.resolveSessionID stores PendingApproval.SessionID
// keyed by the session's UUID (Title only as a fallback when no UUID exists — see
// notify.StableIDForData), but checkSession's enrichment step queried the
// provider by snap.Title. That mismatch silently dropped pending_approval_id (and therefore
// the escalation reason) from every real queue item. This test seeds the stub provider ONLY
// under the UUID key — pre-fix, the first (and only) lookup by Title would find nothing and
// the escalation-reason fields would be absent from item.Metadata.
func TestReviewQueuePoller_EnrichesApprovalMetadata_ByUUID(t *testing.T) {
	t.Parallel()
	poller, statusMgr := newSimpleTestPollerWithManager()

	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	ctrl, _ := claudectltest.NewController(approvalContent)

	inst := instance.NewWithData(fields.Data{
		Title:  "session-title-not-used-as-key",
		UUID:   "session-uuid-1234",
		Status: domain.Active,
	})
	inst.MarkStarted()
	ctrl.SetSessionNameForTest(inst.Title)
	ctrl.MarkRunningForTest(t.Context())
	inst.SetControllerForTest(ctrl)
	statusMgr.RegisterController(inst.Title, ctrl)

	provider := &stubApprovalMetadataProvider{
		bySessionID: map[string][]domain.ApprovalMetadata{
			inst.UUID: {{
				ApprovalID:         "approval-1",
				ToolName:           "Bash",
				EscalationReason:   "No matching rule; escalated for manual review.",
				EscalationCategory: "no-match",
				RiskLevel:          "medium",
			}},
		},
	}
	poller.SetApprovalProvider(provider)

	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with active controller reporting NeedsApproval must be in the review queue")
	}
	if got := item.Metadata["pending_approval_id"]; got != "approval-1" {
		t.Errorf("pending_approval_id = %q, want %q (queried keys: %v)", got, "approval-1", provider.queried)
	}
	if got := item.Metadata["escalation_reason"]; got != "No matching rule; escalated for manual review." {
		t.Errorf("escalation_reason = %q, want the seeded reason (queried keys: %v)", got, provider.queried)
	}
	if got := item.Metadata["escalation_reason_category"]; got != "no-match" {
		t.Errorf("escalation_reason_category = %q, want %q", got, "no-match")
	}
	if got := item.Metadata["risk_level"]; got != "medium" {
		t.Errorf("risk_level = %q, want %q", got, "medium")
	}
}

// TestReviewQueuePoller_should_SetRiskLevelMetadataKey_When_ApprovalMetadataHasClassifiedRisk
// and TestReviewQueuePoller_should_OmitRiskLevelMetadataKey_When_ApprovalMetadataRiskLevelEmpty
// cover plan.md Task 2.2.2: item.Metadata["risk_level"] is set only when the underlying
// ApprovalMetadata.RiskLevel is non-empty -- an absent key (not an empty-string value) is the
// frontend's "not recorded" signal, mirroring the existing escalation_reason guard pattern.
func TestReviewQueuePoller_should_SetRiskLevelMetadataKey_When_ApprovalMetadataHasClassifiedRisk(t *testing.T) {
	t.Parallel()
	poller, statusMgr := newSimpleTestPollerWithManager()

	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	ctrl, _ := claudectltest.NewController(approvalContent)

	inst := instance.NewWithData(fields.Data{Title: "session-risk-set", UUID: "session-risk-set-uuid", Status: domain.Active})
	inst.MarkStarted()
	ctrl.SetSessionNameForTest(inst.Title)
	ctrl.MarkRunningForTest(t.Context())
	inst.SetControllerForTest(ctrl)
	statusMgr.RegisterController(inst.Title, ctrl)

	provider := &stubApprovalMetadataProvider{
		bySessionID: map[string][]domain.ApprovalMetadata{
			inst.UUID: {{ApprovalID: "approval-risk-set", RiskLevel: "critical"}},
		},
	}
	poller.SetApprovalProvider(provider)
	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with active controller reporting NeedsApproval must be in the review queue")
	}
	if got := item.Metadata["risk_level"]; got != "critical" {
		t.Errorf("risk_level = %q, want %q", got, "critical")
	}
}

func TestReviewQueuePoller_should_OmitRiskLevelMetadataKey_When_ApprovalMetadataRiskLevelEmpty(t *testing.T) {
	t.Parallel()
	poller, statusMgr := newSimpleTestPollerWithManager()

	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	ctrl, _ := claudectltest.NewController(approvalContent)

	inst := instance.NewWithData(fields.Data{Title: "session-risk-empty", UUID: "session-risk-empty-uuid", Status: domain.Active})
	inst.MarkStarted()
	ctrl.SetSessionNameForTest(inst.Title)
	ctrl.MarkRunningForTest(t.Context())
	inst.SetControllerForTest(ctrl)
	statusMgr.RegisterController(inst.Title, ctrl)

	provider := &stubApprovalMetadataProvider{
		bySessionID: map[string][]domain.ApprovalMetadata{
			inst.UUID: {{ApprovalID: "approval-risk-empty", RiskLevel: ""}},
		},
	}
	poller.SetApprovalProvider(provider)
	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with active controller reporting NeedsApproval must be in the review queue")
	}
	if _, ok := item.Metadata["risk_level"]; ok {
		t.Errorf("risk_level key must be absent (not empty-string) when RiskLevel is not recorded, got %q", item.Metadata["risk_level"])
	}
}

// TestHighestRiskApproval_should_ReturnCriticalItem_When_SessionHasConcurrentApprovalsAtMixedRisk
// covers GAP-004 (docs/bugs/open/review-queue-gaps.md): when a session has multiple concurrent
// pending approvals, the queue must surface the most dangerous one, not just the first.
func TestHighestRiskApproval_should_ReturnCriticalItem_When_SessionHasConcurrentApprovalsAtMixedRisk(t *testing.T) {
	t.Parallel()
	approvals := []domain.ApprovalMetadata{
		{ApprovalID: "a-medium", RiskLevel: "medium"},
		{ApprovalID: "b-critical", RiskLevel: "critical"},
		{ApprovalID: "c-low", RiskLevel: "low"},
	}
	got := highestRiskApproval(approvals)
	if got.ApprovalID != "b-critical" {
		t.Errorf("highestRiskApproval() = %q, want %q", got.ApprovalID, "b-critical")
	}
}

// TestHighestRiskApproval_should_KeepEarliestOnTie_When_MultipleApprovalsShareTopRisk covers
// the tiebreak rule: ties keep the earliest (first-inserted) approval.
func TestHighestRiskApproval_should_KeepEarliestOnTie_When_MultipleApprovalsShareTopRisk(t *testing.T) {
	t.Parallel()
	approvals := []domain.ApprovalMetadata{
		{ApprovalID: "first-high"},
		{ApprovalID: "second-high"},
	}
	approvals[0].RiskLevel = "high"
	approvals[1].RiskLevel = "high"
	got := highestRiskApproval(approvals)
	if got.ApprovalID != "first-high" {
		t.Errorf("highestRiskApproval() = %q, want %q (tie must keep the earliest)", got.ApprovalID, "first-high")
	}
}

// TestHighestRiskApproval_should_TreatUnrecordedAsHigh_When_MixedWithMedium covers the
// fail-safe rank: "" (not recorded) must rank alongside "high", never sort below "medium".
func TestHighestRiskApproval_should_TreatUnrecordedAsHigh_When_MixedWithMedium(t *testing.T) {
	t.Parallel()
	approvals := []domain.ApprovalMetadata{
		{ApprovalID: "medium-item", RiskLevel: "medium"},
		{ApprovalID: "unrecorded-item", RiskLevel: ""},
	}
	got := highestRiskApproval(approvals)
	if got.ApprovalID != "unrecorded-item" {
		t.Errorf("highestRiskApproval() = %q, want %q (unrecorded must outrank medium)", got.ApprovalID, "unrecorded-item")
	}
}

// TestRiskLevelRank_MatchesTypeScriptMirror pins the exact rank values so a one-sided edit
// to either this map or web-app/src/lib/sessions/riskLevel.ts's RISK_LEVEL_RANK fails loudly
// here instead of silently desyncing default sort order between the Go-side GAP-004
// tie-break and the frontend's default severity sort (sdd:6-verify Layer 2 finding,
// review-queue-severity). If this test ever needs to change, the TS mirror must change too.
func TestRiskLevelRank_MatchesTypeScriptMirror(t *testing.T) {
	t.Parallel()
	want := map[string]int{
		"critical": 4,
		"high":     3,
		"":         3,
		"medium":   2,
		"low":      1,
	}
	for level, wantRank := range want {
		if got := riskLevelRank(level); got != wantRank {
			t.Errorf("riskLevelRank(%q) = %d, want %d", level, got, wantRank)
		}
	}
	if len(riskLevelRankTable) != len(want) {
		t.Errorf("riskLevelRankTable has %d entries, want %d — update this test's `want` map and riskLevel.ts's RISK_LEVEL_RANK together", len(riskLevelRankTable), len(want))
	}
}

// TestRiskLevelRank_should_FallBackToUnrecordedRank_When_ValueIsUnrecognized covers a PR
// review finding (github.com/tstapler/stapler-squad/pull/411): a plain map lookup returns
// Go's zero value (0) for a key absent from riskLevelRankTable, which would rank a future/
// unrecognized RiskLevel string *below* "low" (rank 1) — the opposite of the fail-safe intent
// applied everywhere else. riskLevelRank() must fall back to the unrecorded rank instead.
func TestRiskLevelRank_should_FallBackToUnrecordedRank_When_ValueIsUnrecognized(t *testing.T) {
	t.Parallel()
	if got, want := riskLevelRank("some-future-risk-level"), riskLevelRank(""); got != want {
		t.Errorf("riskLevelRank(unrecognized) = %d, want %d (the unrecorded/fail-safe rank)", got, want)
	}
}

// TestReviewQueuePoller_EnrichesApprovalMetadata_ByTitleFallback covers the second half of
// checkSession's UUID-then-Title lookup: when a session has no UUID (or the UUID lookup
// misses), the provider must still be queried by Title so approvals keyed the old/fallback
// way are found. Seeds the stub ONLY under the Title key — pre-fix (or if this fallback were
// ever removed) the UUID-only lookup would miss and no metadata would be attached.
func TestReviewQueuePoller_EnrichesApprovalMetadata_ByTitleFallback(t *testing.T) {
	t.Parallel()
	poller, statusMgr := newSimpleTestPollerWithManager()

	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	ctrl, _ := claudectltest.NewController(approvalContent)

	inst := instance.NewWithData(fields.Data{
		Title:  "session-with-no-uuid",
		UUID:   "", // no stable UUID — resolveSessionID would have fallen back to Title too
		Status: domain.Active,
	})
	inst.MarkStarted()
	ctrl.SetSessionNameForTest(inst.Title)
	ctrl.MarkRunningForTest(t.Context())
	inst.SetControllerForTest(ctrl)
	statusMgr.RegisterController(inst.Title, ctrl)

	provider := &stubApprovalMetadataProvider{
		bySessionID: map[string][]domain.ApprovalMetadata{
			inst.Title: {{
				ApprovalID:         "approval-title-fallback",
				EscalationReason:   "No matching rule; escalated for manual review.",
				EscalationCategory: "no-match",
			}},
		},
	}
	poller.SetApprovalProvider(provider)

	poller.AddInstance(inst)
	poller.checkSession(inst, nil)

	item, exists := poller.queue.Get(inst.Title)
	if !exists {
		t.Fatal("session with active controller reporting NeedsApproval must be in the review queue")
	}
	if got := item.Metadata["pending_approval_id"]; got != "approval-title-fallback" {
		t.Errorf("pending_approval_id = %q, want %q (queried keys: %v)", got, "approval-title-fallback", provider.queried)
	}
}

// If this fails, an archived session whose pane outlived its archive-time kill
// is ratcheted back off Stopped on every poll tick (ADR-001,
// superseded-rework-session-retirement). reconcileSessions never calls
// shouldSkipSession, the file's only other ArchivedAt reader, so the guard has
// to live here.
func TestReviewQueuePoller_ReconcileSessions_ArchivedStoppedWithLivePane_StaysStopped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	mock := &procbackendtest.MockTmuxManager{
		TmuxSessionName:  "session-archived-live-pane",
		IsAliveReturn:    true,
		HasSessionReturn: true,
		PaneExitDead:     false, // wrapped program still running — the incident's shape
	}
	archivedAt := time.Now()
	inst := instance.NewWithData(fields.Data{
		Title:      "archived-live-pane-session",
		Status:     domain.Stopped,
		IsManaged:  true,
		ArchivedAt: &archivedAt,
	})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))
	inst.MarkStarted()
	poller.SetInstances([]*instance.Instance{inst})

	querier.setLiveSessions("", "session-archived-live-pane")

	poller.reconcileSessions()

	if got := inst.Snapshot().Status; got != domain.Stopped {
		t.Errorf("got status %v, want Stopped (an archived session must never be revived to Active)", got)
	}
}

// TestReviewQueuePoller_ReconcileSessions_ArchivedActiveWithNoPane_StillTransitionsToStopped
// proves guard 3 did not over-apply: the Active → Stopped correction arm is
// deliberately left unguarded, so an archived row that is still Active with no
// tmux session must keep converging to Stopped rather than being stranded.
func TestReviewQueuePoller_ReconcileSessions_ArchivedActiveWithNoPane_StillTransitionsToStopped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	archivedAt := time.Now()
	inst := makeSocketTestInstance("archived-active-no-pane", "session-archived-gone", "", domain.Active)
	inst.ArchivedAt = &archivedAt
	inst.MarkStarted()
	poller.SetInstances([]*instance.Instance{inst})

	// No live sessions on this socket at all.
	querier.setLiveSessions("")

	poller.reconcileSessions()

	if got := inst.Snapshot().Status; got != domain.Stopped {
		t.Errorf("got status %v, want Stopped (archived rows must still converge when their pane is gone)", got)
	}
}

// If this fails, warnArchivedLivePaneOnce's sync.Map throttle is not holding and
// every poll tick re-runs its tmux probe for the same archived session.
func TestReviewQueuePoller_WarnArchivedLivePane_ThrottledPerProcess(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	mock := &procbackendtest.MockTmuxManager{
		TmuxSessionName:  "session-archived-warn-once",
		IsAliveReturn:    true,
		HasSessionReturn: true,
		PaneExitDead:     false,
	}
	archivedAt := time.Now()
	inst := instance.NewWithData(fields.Data{
		Title:      "archived-warn-once-session",
		Status:     domain.Stopped,
		IsManaged:  true,
		ArchivedAt: &archivedAt,
	})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))
	inst.MarkStarted()
	poller.SetInstances([]*instance.Instance{inst})
	querier.setLiveSessions("", "session-archived-warn-once")

	poller.reconcileSessions()
	poller.reconcileSessions()

	if mock.PaneExitStatusCalls != 1 {
		t.Errorf("got %d PaneExitStatus() probes across two ticks, want 1 (the warning is throttled per process)", mock.PaneExitStatusCalls)
	}

	// RemoveInstance prunes the entry, so a re-added session warns again.
	poller.RemoveInstance(inst.Title)
	poller.SetInstances([]*instance.Instance{inst})
	poller.reconcileSessions()

	if mock.PaneExitStatusCalls != 2 {
		t.Errorf("got %d PaneExitStatus() probes after RemoveInstance, want 2 (removal must prune the throttle entry)", mock.PaneExitStatusCalls)
	}
}

func TestFakesForStatusDeterminer_Should_CompileAndRunPollerTests_When_SignatureUpdated(t *testing.T) {
	t.Parallel()
	rqp := NewReviewQueuePoller(queuepkg.NewReviewQueue(), statusmgr.NewInstanceStatusManager(), nil)
	rec := &optsRecordingDeterminer{}
	rqp.statusDeterminer = rec
	rqp.checkSession(makeStaleInstance(rqp, "fake-sig"), nil)
	if len(rec.seen) != 1 || rec.seen[0] != (DeterminerOptions{}) {
		t.Errorf("seen = %+v, want one call with zero options", rec.seen)
	}
}

func TestShouldSkipSession_Should_LogOncePerSessionAndIncrementSkipCounter_When_HiddenAndPausedSkipped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	var mu sync.Mutex
	counts := map[SkipReason]int{}
	var lines []string
	poller.explain.countSkip = func(r SkipReason) { mu.Lock(); counts[r]++; mu.Unlock() }
	poller.explain.info = func(msg string, args ...any) {
		mu.Lock()
		lines = append(lines, logLine(msg, args))
		mu.Unlock()
	}

	hidden := makeSocketTestInstance("sys-1", "uuid-sys-1", "", domain.Active)
	hidden.MarkStarted()
	hidden.Hidden = true
	hidden.SyncAtomicTimestamps()
	paused := makeSocketTestInstance("p-1", "uuid-p-1", "", domain.Paused)
	paused.MarkStarted()

	for _, inst := range []*instance.Instance{hidden, paused} {
		if !poller.shouldSkipSession(inst) {
			t.Fatalf("%s not skipped", inst.Title)
		}
	}
	poller.shouldSkipSession(hidden)

	if counts[SkipHidden] != 1 || counts[SkipSuspended] != 1 {
		t.Errorf("counts = %v, want hidden=1 suspended=1 (one increment per skipped session, not per evaluation)", counts)
	}
	want := []string{
		"skipping session session=sys-1 skip_reason=hidden",
		"skipping session session=p-1 skip_reason=suspended",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("log lines = %q, want %q", lines, want)
	}
}

type remoteNopRunner struct{}

func (remoteNopRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	return nil, nil
}

func (remoteNopRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}

func (remoteNopRunner) IsRemote() bool { return true }

type remoteNopPty struct{}

func (remoteNopPty) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("not used")
}

func TestReviewQueuePoller_ReconcileSessions_RemoteInstance_NeverQueriedOrFlipped(t *testing.T) {
	t.Parallel()
	poller := newSimpleTestPoller()
	querier := newFakeTmuxSocketQuerier()
	poller.tmuxSocket = querier

	remoteInst := makeSocketTestInstance("remote-session", "session-remote", "remote-only-socket", domain.Active)
	remoteInst.ExecutionTarget = proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev-1"}, remoteNopRunner{}, remoteNopPty{})
	poller.SetInstances([]*instance.Instance{remoteInst})

	poller.reconcileSessions()

	if remoteInst.Status != domain.Active {
		t.Errorf("remote instance: got status %v, want Active (its tmux is on the remote host, not polled here)", remoteInst.Status)
	}
	if sockets := querier.socketsQueried(); len(sockets) != 0 {
		t.Errorf("expected reconcileSessions to never query this machine's tmux for a remote instance, got %v", sockets)
	}
}
