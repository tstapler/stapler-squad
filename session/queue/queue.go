package queue

import (
	"fmt"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/git"
	"sort"
	"sync"
	"time"
)

// AttentionReason describes why a session needs user attention.
type AttentionReason string

const (
	ReasonApprovalPending    AttentionReason = "approval_pending"    // Waiting for approval dialog response
	ReasonInputRequired      AttentionReason = "input_required"      // Waiting for user input
	ReasonErrorState         AttentionReason = "error_state"         // Error occurred
	ReasonTestsFailing       AttentionReason = "tests_failing"       // Tests are failing
	ReasonIdleTimeout        AttentionReason = "idle_timeout"        // DEPRECATED: No activity for extended period (use ReasonIdle or ReasonStale)
	ReasonTaskComplete       AttentionReason = "task_complete"       // Task completed, waiting for next instruction
	ReasonUncommittedChanges AttentionReason = "uncommitted_changes" // Uncommitted git changes ready to commit
	ReasonIdle               AttentionReason = "idle"                // Session idle, ready for next task (short idle, expected)
	ReasonStale              AttentionReason = "stale"               // No output for extended period (may be stuck)
	ReasonWaitingForUser     AttentionReason = "waiting_for_user"    // Explicitly waiting for user input (detected prompt)
)

// String returns a human-readable description of the attention reason.
func (r AttentionReason) String() string {
	switch r {
	case ReasonApprovalPending:
		return "Approval Pending"
	case ReasonInputRequired:
		return "Input Required"
	case ReasonErrorState:
		return "Error State"
	case ReasonTestsFailing:
		return "Tests Failing"
	case ReasonIdleTimeout:
		return "Idle Timeout"
	case ReasonTaskComplete:
		return "Task Complete"
	case ReasonUncommittedChanges:
		return "Uncommitted Changes"
	default:
		return string(r)
	}
}

// Priority defines the urgency level of a review item.
type Priority int

const (
	PriorityUrgent Priority = 1 // Blocking errors
	PriorityHigh   Priority = 2 // Approval dialogs
	PriorityMedium Priority = 3 // Input requests
	PriorityLow    Priority = 4 // Idle/complete
)

// IsHigherThan returns true if p is higher priority than other.
// Note: LOWER numeric value = HIGHER priority (Urgent=1, Low=4).
func (p Priority) IsHigherThan(other Priority) bool {
	return p < other
}

// IsLowerThan returns true if p is lower priority than other.
// Note: HIGHER numeric value = LOWER priority (Urgent=1, Low=4).
func (p Priority) IsLowerThan(other Priority) bool {
	return p > other
}

// IsValid returns true if p is a defined priority level.
func (p Priority) IsValid() bool {
	return p >= PriorityUrgent && p <= PriorityLow
}

// String returns a human-readable description of the priority level.
func (p Priority) String() string {
	switch p {
	case PriorityUrgent:
		return "Urgent"
	case PriorityHigh:
		return "High"
	case PriorityMedium:
		return "Medium"
	case PriorityLow:
		return "Low"
	default:
		return fmt.Sprintf("Priority(%d)", p)
	}
}

// Emoji returns an emoji representation of the priority level.
func (p Priority) Emoji() string {
	switch p {
	case PriorityUrgent:
		return "🔴"
	case PriorityHigh:
		return "🟡"
	case PriorityMedium:
		return "🔵"
	case PriorityLow:
		return "⚪"
	default:
		return "⭕"
	}
}

// Score contains the assembled quality gate results for a passing Sweep.
// Populated by the Fixer after a successful Lookout run.
type Score struct {
	TestResults  *TestResults
	DiffSummary  *DiffSummary
	RetryHistory *RetryHistory
}

// TestResults holds a Sweep's test run outcome.
type TestResults struct {
	Passed           bool
	OutputExcerpt    string // Capped at 2000 chars
	DurationMs       int64
	TestsRun         int32
	TestsFailed      int32
	FailingTestNames []string
}

// DiffSummary summarises the git diff at the time of the sweep.
type DiffSummary struct {
	FilesChanged int32
	ChangedFiles []string
	LinesAdded   int32
	LinesDeleted int32
	Excerpt      string // Capped at 1000 chars
}

// RetryHistory tracks each correction loop attempt.
type RetryHistory struct {
	AttemptCount int32
	MaxRetries   int32
	Attempts     []RetryAttempt
}

// RetryAttempt captures one correction iteration.
type RetryAttempt struct {
	Number        int32
	FailureReason string // Capped at 500 chars
	TimestampMs   int64
}

// ReviewItem represents a session that needs user attention.
type ReviewItem struct {
	SessionID   string            `json:"session_id"`
	SessionName string            `json:"session_name"`
	Reason      AttentionReason   `json:"reason"`
	Priority    Priority          `json:"priority"`
	DetectedAt  time.Time         `json:"detected_at"`
	Context     string            `json:"context"`            // Snippet of relevant output
	PatternName string            `json:"pattern_name"`       // Pattern that matched
	Metadata    map[string]string `json:"metadata,omitempty"` // Additional metadata

	// LastMessage is the raw tail of the agent's last assistant message (idle, complete and question
	// reasons). In-memory only (never persisted, never sent as-is): the server adapter redacts and
	// sanitizes it into AskSnippet. LastMessageChecked records that a lookup ran, even a fruitless one,
	// so the poller does not re-read the transcript every cycle.
	LastMessage        string `json:"-"`
	LastMessageChecked bool   `json:"-"`

	// Session details for rich display (matching Instance fields)
	Program      string         `json:"program"`       // Program running (claude, aider, etc.)
	Branch       string         `json:"branch"`        // Git branch name
	Path         string         `json:"path"`          // Repository path
	WorkingDir   string         `json:"working_dir"`   // Working directory
	Status       string         `json:"status"`        // Current session status (string form of session.Status)
	Tags         []string       `json:"tags"`          // Session tags
	Category     string         `json:"category"`      // Session category
	DiffStats    *git.DiffStats `json:"diff_stats"`    // Git diff statistics (nullable)
	LastActivity time.Time      `json:"last_activity"` // Last meaningful output time (used for sorting and display)

	// HasCommitsAhead mirrors Instance.GetHasCommitsAhead() — used to pre-emptively
	// disable the review queue's "Create PR" trigger (AC6 of session-pr-creation).
	HasCommitsAhead bool `json:"has_commits_ahead"`

	// IdleState is the active-work state at the time this item was last evaluated.
	// Used as a fallback for WorkingState when ClaudeStatus is Unknown.
	IdleState detection.IdleState `json:"idle_state,omitempty"`

	// ClaudeStatus is the raw DetectedStatus from the detection pipeline at the time
	// this item was last evaluated. It distinguishes Active from Processing, enabling
	// the WORKING_STATE_PROCESSING proto value that IdleState alone cannot produce.
	//
	// WARNING: DetectedStatus is serialized as an integer (iota). New values MUST be
	// appended to the end of the iota block in detection/status.go — inserting values
	// mid-iota will silently corrupt persisted queue entries read by older server versions.
	ClaudeStatus detection.DetectedStatus `json:"claude_status,omitempty"`

	// Score is set by the Fixer after a successful Sweep quality gate.
	// Nil if the Sweep has not yet completed or was not triggered.
	Score *Score `json:"score,omitempty"`
}

// RemovalInfo carries why a review item was removed, beyond the plain
// sessionID Remove() gives observers today. Constructed only via
// UserActionRemoval() or AutoResolvedByRuleRemoval(ruleName) so a
// Reason/RuleName mismatch (e.g. "user_action" paired with a non-empty
// RuleName) is not representable.
type RemovalInfo struct {
	reason   string
	ruleName string
}

// Reason reports why the item was removed (e.g. "user_action",
// "auto_resolved_by_rule").
func (r RemovalInfo) Reason() string { return r.reason }

// RuleName reports the display name of the rule that auto-resolved the
// item, or "" for any removal not driven by rule-reconciliation.
func (r RemovalInfo) RuleName() string { return r.ruleName }

// UserActionRemoval is the RemovalInfo for a normal, human-driven removal.
func UserActionRemoval() RemovalInfo {
	return RemovalInfo{reason: "user_action"}
}

// AutoResolvedByRuleRemoval is the RemovalInfo for a removal driven by
// rule-reconciliation resolving the underlying approval. ruleName must be
// non-empty — it is always available at this call site.
func AutoResolvedByRuleRemoval(ruleName string) RemovalInfo {
	return RemovalInfo{reason: "auto_resolved_by_rule", ruleName: ruleName}
}

// ReviewQueueObserver is notified when the review queue changes.
type ReviewQueueObserver interface {
	OnItemAdded(item *ReviewItem)
	OnItemRemoved(sessionID string, info RemovalInfo)
	OnQueueUpdated(items []*ReviewItem)
}

// ReviewQueueItemObserver is implemented by observers that need a queued item whose reason or
// pending approval changed, since what a person can do with it changed.
type ReviewQueueItemObserver interface {
	OnItemUpdated(item *ReviewItem)
}

// ReviewQueue manages sessions that need user attention.
type ReviewQueue struct {
	items     map[string]*ReviewItem
	mu        sync.RWMutex
	observers []ReviewQueueObserver
}

// NewReviewQueue creates a new review queue.
func NewReviewQueue() *ReviewQueue {
	return &ReviewQueue{
		items:     make(map[string]*ReviewItem),
		observers: make([]ReviewQueueObserver, 0),
	}
}

// Add adds a session to the review queue or updates it if already present.
// Returns true if this is a new item, false if it was updated.
func (rq *ReviewQueue) Add(item *ReviewItem) bool {
	// Prepare notification data while holding lock
	rq.mu.Lock()

	// Validate and fix invalid timestamps (per user requirement: reset to current time)
	minValidTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Now()
	if item.DetectedAt.IsZero() || item.DetectedAt.Before(minValidTime) {
		item.DetectedAt = now
	}
	if item.LastActivity.IsZero() || item.LastActivity.Before(minValidTime) {
		item.LastActivity = now
	}

	existingItem, exists := rq.items[item.SessionID]
	rq.items[item.SessionID] = item

	// Determine what notifications to send
	var notifyAdded bool
	var notifyUpdated, actionsChanged bool
	var sortedItems []*ReviewItem
	var observersCopy []ReviewQueueObserver

	if !exists {
		notifyAdded = true
		observersCopy = make([]ReviewQueueObserver, len(rq.observers))
		copy(observersCopy, rq.observers)
	} else {
		// Only fire OnQueueUpdated if something meaningful changed
		// This prevents spurious notifications when the poller preserves DetectedAt
		actionsChanged = existingItem.Reason != item.Reason ||
			existingItem.Metadata["pending_approval_id"] != item.Metadata["pending_approval_id"]
		hasSignificantChange := actionsChanged ||
			existingItem.Priority != item.Priority ||
			existingItem.Context != item.Context ||
			existingItem.LastMessage != item.LastMessage ||
			!existingItem.LastActivity.Equal(item.LastActivity)

		if hasSignificantChange {
			notifyUpdated = true
			sortedItems = rq.getSortedItemsUnsafe()
			observersCopy = make([]ReviewQueueObserver, len(rq.observers))
			copy(observersCopy, rq.observers)
		}
	}

	rq.mu.Unlock()

	// Notify observers AFTER releasing lock to avoid re-entrancy deadlock
	if notifyAdded {
		for _, observer := range observersCopy {
			observer.OnItemAdded(item)
		}
	}
	if notifyUpdated {
		for _, observer := range observersCopy {
			observer.OnQueueUpdated(sortedItems)
			if o, ok := observer.(ReviewQueueItemObserver); ok && actionsChanged {
				o.OnItemUpdated(item)
			}
		}
	}

	return !exists
}

// Remove removes a session from the review queue as a normal, human-driven
// removal. Returns true if the item was present and removed.
func (rq *ReviewQueue) Remove(sessionID string) bool {
	return rq.RemoveWithInfo(sessionID, UserActionRemoval())
}

// RemoveWithInfo removes a session from the review queue, notifying
// observers with the given RemovalInfo (e.g. distinguishing a
// rule-reconciliation removal from a normal one). Returns true if the item
// was present and removed.
func (rq *ReviewQueue) RemoveWithInfo(sessionID string, info RemovalInfo) bool {
	rq.mu.Lock()

	if _, exists := rq.items[sessionID]; !exists {
		rq.mu.Unlock()
		return false
	}

	delete(rq.items, sessionID)

	// Copy observers list before releasing lock
	observersCopy := make([]ReviewQueueObserver, len(rq.observers))
	copy(observersCopy, rq.observers)

	rq.mu.Unlock()

	// Notify observers AFTER releasing lock to avoid re-entrancy deadlock
	for _, observer := range observersCopy {
		observer.OnItemRemoved(sessionID, info)
	}

	return true
}

// Get retrieves a review item by session ID.
func (rq *ReviewQueue) Get(sessionID string) (*ReviewItem, bool) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	item, exists := rq.items[sessionID]
	return item, exists
}

// Has checks if a session is in the review queue.
func (rq *ReviewQueue) Has(sessionID string) bool {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	_, exists := rq.items[sessionID]
	return exists
}

// List returns all items sorted by priority (most urgent first).
func (rq *ReviewQueue) List() []*ReviewItem {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	return rq.getSortedItemsUnsafe()
}

// getSortedItemsUnsafe returns sorted items without locking (internal use).
func (rq *ReviewQueue) getSortedItemsUnsafe() []*ReviewItem {
	items := make([]*ReviewItem, 0, len(rq.items))
	for _, item := range rq.items {
		items = append(items, item)
	}

	// Sort by priority (higher priority first), then by last activity time (most recent first)
	sort.Slice(items, func(i, j int) bool {
		if items[i].Priority != items[j].Priority {
			return items[i].Priority.IsHigherThan(items[j].Priority)
		}
		// Sort by last activity - most recent activity first (After means j is older than i)
		return items[i].LastActivity.After(items[j].LastActivity)
	})

	return items
}

// Count returns the number of items in the queue.
func (rq *ReviewQueue) Count() int {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	return len(rq.items)
}

// CountByPriority returns the count of items for each priority level.
func (rq *ReviewQueue) CountByPriority() map[Priority]int {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	counts := make(map[Priority]int)
	for _, item := range rq.items {
		counts[item.Priority]++
	}

	return counts
}

// CountByReason returns the count of items for each attention reason.
func (rq *ReviewQueue) CountByReason() map[AttentionReason]int {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	counts := make(map[AttentionReason]int)
	for _, item := range rq.items {
		counts[item.Reason]++
	}

	return counts
}

// Next returns the session ID of the next review item after the given session ID.
// If currentSessionID is empty or not found, returns the highest priority item.
// Returns empty string and false if the queue is empty.
func (rq *ReviewQueue) Next(currentSessionID string) (string, bool) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	items := rq.getSortedItemsUnsafe()
	if len(items) == 0 {
		return "", false
	}

	// If no current session, return first item
	if currentSessionID == "" {
		return items[0].SessionID, true
	}

	// Find current session in sorted list
	for i, item := range items {
		if item.SessionID == currentSessionID {
			// Return next item, wrapping around to start if at end
			nextIdx := (i + 1) % len(items)
			return items[nextIdx].SessionID, true
		}
	}

	// Current session not in queue, return first item
	return items[0].SessionID, true
}

// Previous returns the session ID of the previous review item before the given session ID.
// If currentSessionID is empty or not found, returns the highest priority item.
// Returns empty string and false if the queue is empty.
func (rq *ReviewQueue) Previous(currentSessionID string) (string, bool) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	items := rq.getSortedItemsUnsafe()
	if len(items) == 0 {
		return "", false
	}

	// If no current session, return first item
	if currentSessionID == "" {
		return items[0].SessionID, true
	}

	// Find current session in sorted list
	for i, item := range items {
		if item.SessionID == currentSessionID {
			// Return previous item, wrapping around to end if at start
			prevIdx := (i - 1 + len(items)) % len(items)
			return items[prevIdx].SessionID, true
		}
	}

	// Current session not in queue, return first item
	return items[0].SessionID, true
}

// Clear removes all items from the queue.
func (rq *ReviewQueue) Clear() {
	rq.mu.Lock()

	rq.items = make(map[string]*ReviewItem)

	// Copy observers list before releasing lock
	observersCopy := make([]ReviewQueueObserver, len(rq.observers))
	copy(observersCopy, rq.observers)

	rq.mu.Unlock()

	// Notify observers AFTER releasing lock to avoid re-entrancy deadlock
	emptyList := []*ReviewItem{}
	for _, observer := range observersCopy {
		observer.OnQueueUpdated(emptyList)
	}
}

// Subscribe adds an observer to receive queue update notifications.
func (rq *ReviewQueue) Subscribe(observer ReviewQueueObserver) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	rq.observers = append(rq.observers, observer)
}

// Unsubscribe removes an observer from receiving notifications.
func (rq *ReviewQueue) Unsubscribe(observer ReviewQueueObserver) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	for i, obs := range rq.observers {
		if obs == observer {
			rq.observers = append(rq.observers[:i], rq.observers[i+1:]...)
			return
		}
	}
}

// GetStatistics returns summary statistics about the review queue.
func (rq *ReviewQueue) GetStatistics() ReviewQueueStatistics {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	stats := ReviewQueueStatistics{
		TotalItems: len(rq.items),
		ByPriority: make(map[Priority]int),
		ByReason:   make(map[AttentionReason]int),
	}

	var totalAge time.Duration
	var oldestTime time.Time // Initialize to zero time (far past)
	var validItemCount int   // Count of items with valid timestamps

	// Timestamp validation threshold - any timestamp before this is considered invalid
	minValidTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	for _, item := range rq.items {
		stats.ByPriority[item.Priority]++
		stats.ByReason[item.Reason]++

		// MIGRATION FIX: Skip items with zero or invalid timestamps for age calculations.
		// This filters out old queue items that were added before the LastMeaningfulOutput
		// migration ran, which would otherwise show "20412d ago" in statistics.
		if item.DetectedAt.IsZero() || item.DetectedAt.Before(minValidTime) ||
			item.LastActivity.IsZero() || item.LastActivity.Before(minValidTime) {
			log.Info("GetStatistics: skipping item due to invalid timestamps", "session", item.SessionID)
			continue
		}

		age := time.Since(item.DetectedAt)
		totalAge += age
		validItemCount++

		// Track the oldest (earliest) DetectedAt timestamp
		if oldestTime.IsZero() || item.DetectedAt.Before(oldestTime) {
			oldestTime = item.DetectedAt
			stats.OldestItem = item.SessionID
		}
	}

	if validItemCount > 0 {
		stats.AverageAge = totalAge / time.Duration(validItemCount)
		if !oldestTime.IsZero() {
			stats.OldestAge = time.Since(oldestTime)
		}
	} else if len(rq.items) > 0 {
		// Only log if there are items but none are valid (indicates a problem)
		log.Info("GetStatistics: no valid items", "total_items", len(rq.items))
	}

	return stats
}

// ReviewQueueStatistics provides summary information about the queue.
type ReviewQueueStatistics struct {
	TotalItems int
	ByPriority map[Priority]int
	ByReason   map[AttentionReason]int
	AverageAge time.Duration
	OldestAge  time.Duration
	OldestItem string
}

// DeterminePriority calculates the priority for a review item based on multiple factors.
func DeterminePriority(reason AttentionReason, detectedStatus detection.DetectedStatus, age time.Duration) Priority {
	// Base priority from reason
	basePriority := ReasonToPriority(reason)

	// Adjust based on detected status
	if detectedStatus == detection.StatusError {
		return PriorityUrgent
	}

	// Age-based urgency increase (items waiting longer get higher priority)
	if age > 30*time.Minute {
		if basePriority.IsLowerThan(PriorityUrgent) {
			basePriority-- // Decrement numeric value to increase urgency
		}
	}

	return basePriority
}

// ReasonToPriority maps attention reasons to base priority levels.
func ReasonToPriority(reason AttentionReason) Priority {
	switch reason {
	case ReasonErrorState:
		return PriorityUrgent
	case ReasonApprovalPending, ReasonTestsFailing:
		return PriorityHigh
	case ReasonInputRequired:
		return PriorityMedium
	case ReasonTaskComplete, ReasonIdleTimeout, ReasonUncommittedChanges:
		return PriorityLow
	default:
		return PriorityMedium
	}
}
