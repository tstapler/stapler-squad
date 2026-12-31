package session

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// stubDeterminer returns a fixed result so the post-Determine chain in checkSession can be
// pinned independently of terminal detection.
type stubDeterminer struct{ result DetectionResult }

func (s stubDeterminer) Determine(*instance.Instance, string, statusmgr.InstanceStatusInfo, detection.TerminalDetector, DeterminerOptions) DetectionResult {
	return s.result
}

// chainOutcome is what is left in the queue after one checkSession pass.
type chainOutcome struct {
	present  bool
	priority queue.Priority
	reason   queue.AttentionReason
}

var (
	chainGone = chainOutcome{}
	chainKept = func(p queue.Priority, r queue.AttentionReason) chainOutcome {
		return chainOutcome{present: true, priority: p, reason: r}
	}
)

// chainCase pins today's behavior of the gates that run after Determine (acknowledgment
// snooze, post-ack grace period, re-add spam limit). It documents, not endorses, the result.
type chainCase struct {
	name             string
	result           DetectionResult
	controllerActive bool
	bypassFix        bool
	// ack and addedAgo are offsets before "now"; zero means unset.
	ackAgo      time.Duration
	outputAgo   time.Duration
	addedAgo    time.Duration
	existing    *queue.ReviewItem
	wantOutcome chainOutcome
}

func chainAdd(p queue.Priority, r queue.AttentionReason) DetectionResult {
	return DetectionResult{Action: DetectionActionAdd, Priority: p, Reason: r, Context: "ctx"}
}

func chainCases() []chainCase {
	const sec = time.Second
	prompt := &queue.ReviewItem{SessionID: "s", Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh, Context: "old"}
	low := &queue.ReviewItem{SessionID: "s", Reason: queue.ReasonIdle, Priority: queue.PriorityLow, Context: "old"}
	med := &queue.ReviewItem{SessionID: "s", Reason: queue.ReasonInputRequired, Priority: queue.PriorityMedium, Context: "ctx"}

	return []chainCase{
		// The :901 gap: Medium (input required) is not "active high priority", so an
		// acknowledgment newer than the last output snoozes a live input prompt.
		{name: "medium_add_ack_after_output_is_snoozed", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, outputAgo: 60 * sec, ackAgo: 30 * sec, wantOutcome: chainGone},
		{name: "medium_add_ack_after_output_is_kept_when_bypass_fix_on", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, bypassFix: true, outputAgo: 60 * sec, ackAgo: 30 * sec,
			wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonInputRequired)},
		{name: "medium_non_human_add_ack_after_output_is_snoozed_when_bypass_fix_on", result: chainAdd(queue.PriorityMedium, queue.ReasonWaitingForUser),
			controllerActive: true, bypassFix: true, outputAgo: 60 * sec, ackAgo: 30 * sec, wantOutcome: chainGone},
		{name: "high_add_ack_after_output_bypasses_snooze_when_bypass_fix_on", result: chainAdd(queue.PriorityHigh, queue.ReasonApprovalPending),
			controllerActive: true, bypassFix: true, outputAgo: 60 * sec, ackAgo: 30 * sec,
			wantOutcome: chainKept(queue.PriorityHigh, queue.ReasonApprovalPending)},
		{name: "high_add_ack_after_output_bypasses_snooze", result: chainAdd(queue.PriorityHigh, queue.ReasonApprovalPending),
			controllerActive: true, outputAgo: 60 * sec, ackAgo: 30 * sec,
			wantOutcome: chainKept(queue.PriorityHigh, queue.ReasonApprovalPending)},
		{name: "urgent_add_ack_after_output_bypasses_snooze", result: chainAdd(queue.PriorityUrgent, queue.ReasonErrorState),
			controllerActive: true, outputAgo: 60 * sec, ackAgo: 30 * sec,
			wantOutcome: chainKept(queue.PriorityUrgent, queue.ReasonErrorState)},
		{name: "low_add_ack_after_output_is_snoozed", result: chainAdd(queue.PriorityLow, queue.ReasonIdle),
			controllerActive: true, outputAgo: 60 * sec, ackAgo: 30 * sec, wantOutcome: chainGone},
		{name: "skip_with_ack_after_output_removes_existing_item", result: DetectionResult{Action: DetectionActionSkip},
			controllerActive: true, outputAgo: 60 * sec, ackAgo: 30 * sec, existing: low, wantOutcome: chainGone},
		{name: "skip_without_ack_leaves_existing_item", result: DetectionResult{Action: DetectionActionSkip},
			controllerActive: true, existing: low, wantOutcome: chainKept(queue.PriorityLow, queue.ReasonIdle)},

		// Grace period: ack before the last output, but under 5 minutes ago.
		{name: "low_add_within_grace_period_is_removed", result: chainAdd(queue.PriorityLow, queue.ReasonIdle),
			controllerActive: true, outputAgo: 10 * sec, ackAgo: 60 * sec, wantOutcome: chainGone},
		{name: "low_add_after_grace_period_is_added", result: chainAdd(queue.PriorityLow, queue.ReasonIdle),
			controllerActive: true, outputAgo: 10 * sec, ackAgo: 10 * time.Minute,
			wantOutcome: chainKept(queue.PriorityLow, queue.ReasonIdle)},
		{name: "high_add_without_controller_within_grace_period_is_removed", result: chainAdd(queue.PriorityHigh, queue.ReasonApprovalPending),
			controllerActive: false, outputAgo: 10 * sec, ackAgo: 60 * sec, wantOutcome: chainGone},
		{name: "high_add_with_controller_ignores_grace_period", result: chainAdd(queue.PriorityHigh, queue.ReasonApprovalPending),
			controllerActive: true, outputAgo: 10 * sec, ackAgo: 60 * sec,
			wantOutcome: chainKept(queue.PriorityHigh, queue.ReasonApprovalPending)},
		{name: "medium_add_with_controller_ignores_grace_period", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, outputAgo: 10 * sec, ackAgo: 60 * sec,
			wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonInputRequired)},

		// Re-add spam limit: only applies when the item is already queued.
		{name: "readd_inside_interval_when_queued_is_dropped", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, addedAgo: 30 * sec, existing: &queue.ReviewItem{SessionID: "s", Reason: queue.ReasonWaitingForUser, Priority: queue.PriorityMedium, Context: "kept"},
			wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonWaitingForUser)},
		{name: "readd_inside_interval_with_escalation_replaces_item", result: chainAdd(queue.PriorityHigh, queue.ReasonApprovalPending),
			controllerActive: true, addedAgo: 30 * sec, existing: low,
			wantOutcome: chainKept(queue.PriorityHigh, queue.ReasonApprovalPending)},
		{name: "readd_inside_interval_when_not_queued_is_added", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, addedAgo: 30 * sec, wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonInputRequired)},
		{name: "readd_outside_interval_updates_item", result: chainAdd(queue.PriorityMedium, queue.ReasonInputRequired),
			controllerActive: true, addedAgo: 5 * time.Minute, existing: low,
			wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonInputRequired)},

		// Determiner Remove: prompt-reason items survive on the no-controller path only.
		{name: "remove_without_controller_keeps_prompt_item", result: DetectionResult{Action: DetectionActionRemove},
			controllerActive: false, existing: prompt, wantOutcome: chainKept(queue.PriorityHigh, queue.ReasonApprovalPending)},
		{name: "remove_with_controller_drops_prompt_item", result: DetectionResult{Action: DetectionActionRemove},
			controllerActive: true, existing: prompt, wantOutcome: chainGone},
		{name: "remove_without_controller_drops_non_prompt_item", result: DetectionResult{Action: DetectionActionRemove},
			controllerActive: false, existing: low, wantOutcome: chainGone},
		{name: "skip_leaves_medium_item", result: DetectionResult{Action: DetectionActionSkip},
			controllerActive: true, existing: med, wantOutcome: chainKept(queue.PriorityMedium, queue.ReasonInputRequired)},
	}
}

func TestCheckSession_Should_PreserveCharacterizedSuppressionChain_When_RefactoredToSuppressionPolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range chainCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inst := startedInstance("s", func(inst *instance.Instance, now time.Time) {
				if tc.outputAgo != 0 {
					inst.LastMeaningfulOutput = now.Add(-tc.outputAgo)
				}
				if tc.ackAgo != 0 {
					inst.LastAcknowledged = now.Add(-tc.ackAgo)
				}
				if tc.addedAgo != 0 {
					inst.LastAddedToQueue = now.Add(-tc.addedAgo)
				}
			})

			poller := NewReviewQueuePoller(queue.NewReviewQueue(), newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
				"s": {IsControllerActive: tc.controllerActive},
			}), nil)
			poller.SetOptionsSource(func() (DeterminerOptions, RuleOptions) {
				return DeterminerOptions{}, RuleOptions{AckBypassFix: tc.bypassFix}
			})
			poller.statusDeterminer = stubDeterminer{result: tc.result}
			poller.contentProvider = newFakeContentProvider(map[string]string{})
			if tc.existing != nil {
				seed := *tc.existing
				seed.SessionID, seed.SessionName = "s", "s"
				poller.queue.Add(&seed)
			}

			poller.checkSession(inst, nil)

			item, present := poller.queue.Get("s")
			got := chainOutcome{present: present}
			if present {
				got.priority, got.reason = item.Priority, item.Reason
			}
			if got != tc.wantOutcome {
				t.Errorf("queue after checkSession = %+v, want %+v", got, tc.wantOutcome)
			}
		})
	}
}
