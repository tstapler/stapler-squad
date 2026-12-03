package session

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// TestDefaultStatusDeterminer_Determine verifies the pure detection logic of DefaultStatusDeterminer.
// These tests run without a real tmux session: all inputs are constructed in-memory.
func TestDefaultStatusDeterminer_Determine(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	tests := []struct {
		name         string
		content      string
		statusInfo   statusmgr.InstanceStatusInfo
		instSetup    func(inst *instance.Instance) // optional additional setup on the instance
		wantAction   DetectionAction
		checkAction  bool // set to true to assert wantAction
		wantReason   queue.AttentionReason
		wantPriority queue.Priority
	}{
		// --- Controller-active path ---
		{
			name: "active_controller_needs_approval",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusNeedsApproval,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonApprovalPending,
			wantPriority: queue.PriorityHigh,
		},
		{
			name: "active_controller_needs_approval_via_pending_approvals_count",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusUnknown,
				PendingApprovals:   1,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonApprovalPending,
			wantPriority: queue.PriorityHigh,
		},
		{
			name: "active_controller_input_required",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusInputRequired,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonInputRequired,
			wantPriority: queue.PriorityMedium,
		},
		{
			name: "active_controller_error",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusError,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonErrorState,
			wantPriority: queue.PriorityUrgent,
		},
		{
			name: "active_controller_tests_failing",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusTestsFailing,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonTestsFailing,
			wantPriority: queue.PriorityHigh,
		},
		{
			name: "active_controller_task_complete",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusSuccess,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonTaskComplete,
			wantPriority: queue.PriorityLow,
		},
		{
			name: "active_controller_idle_active_returns_remove",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusUnknown,
				IdleState:          detection.IdleStateInfo{State: detection.IdleStateActive},
			},
			checkAction: true,
			wantAction:  DetectionActionRemove,
		},
		{
			name: "active_controller_idle_timeout_adds_idle",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusUnknown,
				IdleState:          detection.IdleStateInfo{State: detection.IdleStateTimeout},
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonIdle,
			wantPriority: queue.PriorityLow,
		},
		{
			name: "active_controller_waiting_state_skips",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusUnknown,
				IdleState:          detection.IdleStateInfo{State: detection.IdleStateWaiting},
			},
			// No stale output → DetectionActionSkip (unless staleness kicks in)
			// Use a fresh LastMeaningfulOutput so staleness doesn't fire.
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Second)
			},
			checkAction: true,
			wantAction:  DetectionActionSkip,
		},

		// --- No-controller path (terminal content detection) ---
		{
			name:    "no_controller_approval_in_terminal",
			content: "Yes, allow reading /etc/hosts\nYes, allow once",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonApprovalPending,
			wantPriority: queue.PriorityHigh,
		},
		{
			name:    "no_controller_content_does_not_panic",
			content: "? Do you want to continue",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			// Smoke test: detection depends on patterns, just verify no panic.
			// checkAction is false — don't assert specific action.
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
				inst.UpdatedAt = time.Now()
			},
		},
		{
			name:    "no_controller_generic_content_smoke_test",
			content: "Error: command not found",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			// Smoke test — verify no panic. checkAction is false.
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
				inst.UpdatedAt = time.Now()
			},
		},
		{
			name:    "no_controller_active_status_smoke_test",
			content: "esc to interrupt\n⏺ Recording",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			// Smoke test — verify no panic. checkAction is false.
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
			},
		},
		{
			// Regression guard: the no-controller branch's status switch must include
			// StatusCompacting alongside StatusExecuting/StatusProcessing/
			// StatusWaitingForAgent, or a compacting session with no live controller
			// falls through to the basicIdleThreshold fallback below and gets spuriously
			// queued as ReasonIdle while Claude is actively compacting.
			name:    "no_controller_compacting_removes_not_idle",
			content: "✻ Compacting conversation… (esc to interrupt)",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				// UpdatedAt in the past would trigger basicIdleThreshold if the
				// status switch didn't short-circuit first — proves the fix, not
				// just the absence of a panic.
				inst.UpdatedAt = time.Now().Add(-10 * time.Second)
				inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Second)
			},
			checkAction: true,
			wantAction:  DetectionActionRemove,
		},
		{
			name:    "no_controller_empty_content_idle_after_threshold",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				// UpdatedAt in the past → triggers basicIdleThreshold
				inst.UpdatedAt = time.Now().Add(-10 * time.Second)
				inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Second)
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonIdle,
			wantPriority: queue.PriorityLow,
		},
		{
			name:    "no_controller_fresh_session_skip",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				// UpdatedAt just now → below basicIdleThreshold, no staleness
				inst.UpdatedAt = time.Now()
				inst.LastMeaningfulOutput = time.Now()
			},
			checkAction: true,
			wantAction:  DetectionActionSkip,
		},

		// --- Staleness path ---
		{
			name:    "stale_session_adds_stale_reason",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				// Set LastMeaningfulOutput far in the past (beyond StalenessThreshold=5m,
				// recalibrated from an undocumented 2m — ADR-001-staleness-threshold-recalibration.md)
				inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Minute)
				inst.UpdatedAt = time.Now().Add(-10 * time.Minute)
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonStale,
			wantPriority: queue.PriorityLow,
		},
		{
			// ADR-001 boundary case: 3 min since output must NOT be flagged stale
			// under the recalibrated 5-minute threshold (would have been flagged
			// under the old 2-minute threshold — this is the exact false-positive
			// shape the recalibration fixes). UpdatedAt is kept fresh so the
			// separate idle check (basicIdleThreshold=5s) doesn't also fire and
			// mask what this case is actually testing.
			name:    "session_stale_under_new_5min_threshold_does_not_flag",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-3 * time.Minute)
				inst.UpdatedAt = time.Now()
			},
			checkAction: true,
			wantAction:  DetectionActionSkip,
		},
		{
			// ADR-001 boundary case: 6 min since output must be flagged stale
			// (just past the recalibrated 5-minute threshold). UpdatedAt kept
			// fresh for the same reason as above.
			name:    "session_stale_over_new_5min_threshold_flags",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				inst.LastMeaningfulOutput = time.Now().Add(-6 * time.Minute)
				inst.UpdatedAt = time.Now()
			},
			checkAction:  true,
			wantAction:   DetectionActionAdd,
			wantReason:   queue.ReasonStale,
			wantPriority: queue.PriorityLow,
		},
		{
			name:    "acknowledged_stale_session_skips_stale",
			content: "",
			statusInfo: statusmgr.InstanceStatusInfo{
				IsControllerActive: false,
			},
			instSetup: func(inst *instance.Instance) {
				// Output is old, but user acknowledged AFTER output → both the stale flag
				// and the no-controller idle fallback are suppressed (Epic 1.2:
				// suppressedByAck guards both Idle sites, not just Stale).
				inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Minute)
				inst.UpdatedAt = time.Now().Add(-10 * time.Minute)
				inst.LastAcknowledged = time.Now().Add(-5 * time.Minute) // after output
			},
			checkAction: true,
			wantAction:  DetectionActionSkip,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewWithData(fields.Data{
				Title:  "test-session",
				UUID:   "test-uuid",
				Status: domain.Active,
			})
			inst.MarkStarted()
			// Set a sensible default so staleness doesn't fire unexpectedly
			if inst.LastMeaningfulOutput.IsZero() {
				inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
			}
			if inst.UpdatedAt.IsZero() {
				inst.UpdatedAt = time.Now()
			}

			if tt.instSetup != nil {
				tt.instSetup(inst)
			}
			// Keep the lock-free atomic shadows (lastMeaningfulOutputNs, lastAcknowledgedNs)
			// in sync with the plain fields set directly above — production writers always
			// update both together (UpdateTimestamps, MarkAcknowledged); this test bypasses
			// that discipline via direct field assignment, so it must sync explicitly before
			// calling Determine(), which reads the atomic-only accessors on the live Instance.
			inst.SyncAtomicTimestamps()

			result := determiner.Determine(inst, tt.content, tt.statusInfo, detector, DeterminerOptions{})

			// checkAction is true when this test explicitly asserts Action.
			if tt.checkAction && result.Action != tt.wantAction {
				t.Errorf("Action: got %v, want %v", result.Action, tt.wantAction)
			}
			if tt.wantReason != "" && result.Reason != tt.wantReason {
				t.Errorf("Reason: got %v, want %v", result.Reason, tt.wantReason)
			}
			if tt.wantPriority != 0 && result.Priority != tt.wantPriority {
				t.Errorf("Priority: got %v, want %v", result.Priority, tt.wantPriority)
			}
		})
	}
}

// TestDefaultStatusDeterminer_ControllerStatusTakesPriorityOverIdleActive verifies
// that when a controller reports StatusNeedsApproval AND IdleStateActive simultaneously,
// the approval wins (idle-active is only checked when no status-based condition is set).
func TestDefaultStatusDeterminer_ControllerStatusTakesPriorityOverIdleActive(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusNeedsApproval,
		IdleState:          detection.IdleStateInfo{State: detection.IdleStateActive},
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add (approval takes priority over idle-active), got %v", result.Action)
	}
	if result.Reason != queue.ReasonApprovalPending {
		t.Errorf("expected ReasonApprovalPending, got %v", result.Reason)
	}
}

// TestDefaultStatusDeterminer_StatusContextPassedThrough verifies that the StatusContext
// from InstanceStatusInfo is used as the queue item context when non-empty.
func TestDefaultStatusDeterminer_StatusContextPassedThrough(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	customContext := "tool use blocked by policy xyz"
	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusNeedsApproval,
		StatusContext:      customContext,
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Context != customContext {
		t.Errorf("expected context %q, got %q", customContext, result.Context)
	}
}

// TestDefaultStatusDeterminer_NeedsApprovalDefaultContext verifies that when StatusContext
// is empty, a non-empty default context is used.
func TestDefaultStatusDeterminer_NeedsApprovalDefaultContext(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusNeedsApproval,
		StatusContext:      "",
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Context == "" {
		t.Error("expected non-empty default context for StatusNeedsApproval")
	}
}

// TestDefaultStatusDeterminer_InputRequired verifies StatusInputRequired mapping.
func TestDefaultStatusDeterminer_InputRequired(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusInputRequired,
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add, got %v", result.Action)
	}
	if result.Reason != queue.ReasonInputRequired {
		t.Errorf("expected ReasonInputRequired, got %v", result.Reason)
	}
	if result.Priority != queue.PriorityMedium {
		t.Errorf("expected PriorityMedium, got %v", result.Priority)
	}
}

// TestDefaultStatusDeterminer_Error verifies StatusError mapping.
func TestDefaultStatusDeterminer_Error(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusError,
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add, got %v", result.Action)
	}
	if result.Reason != queue.ReasonErrorState {
		t.Errorf("expected ReasonErrorState, got %v", result.Reason)
	}
	if result.Priority != queue.PriorityUrgent {
		t.Errorf("expected PriorityUrgent, got %v", result.Priority)
	}
}

// TestDefaultStatusDeterminer_UnknownStatusWithNoIdleStateSkips verifies that
// StatusUnknown with no idle-state information and a fresh session results in Skip.
func TestDefaultStatusDeterminer_UnknownStatusWithNoIdleStateSkips(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	// Fresh output — below staleness threshold and idle threshold
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusUnknown,
		IdleState:          detection.IdleStateInfo{State: detection.IdleStateWaiting},
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionSkip {
		t.Errorf("expected Skip for fresh session with no actionable status, got %v", result.Action)
	}
}

// TestDetermine_ReturnsSkip_When_InstanceHiddenAndReasonIsTaskCompleteIdleOrStale verifies
// the reason-scoped Hidden gate added at the end of Determine(): a Hidden instance must
// never produce DetectionActionAdd for ReasonTaskComplete/ReasonIdle/ReasonStale, but the
// narrowing must NOT suppress ReasonErrorState/ReasonTestsFailing — no other durable
// detector watches a still-alive, stuck-in-error Hidden review session.
func TestDetermine_ReturnsSkip_When_InstanceHiddenAndReasonIsTaskCompleteIdleOrStale(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	newHiddenInstance := func() *instance.Instance {
		inst := instance.NewWithData(fields.Data{
			Title:  "review:153f8eac",
			UUID:   "aaaa1111-2222-3333-4444-555566667777",
			Status: domain.Active,
			Hidden: true,
		})
		inst.MarkStarted()
		return inst
	}

	t.Run("task_complete_suppressed", func(t *testing.T) {
		t.Parallel()
		inst := newHiddenInstance()
		inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
		inst.SyncAtomicTimestamps()

		statusInfo := statusmgr.InstanceStatusInfo{
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusSuccess,
		}

		result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

		if result.Action != DetectionActionSkip {
			t.Errorf("expected Skip for Hidden instance with ReasonTaskComplete, got %v (reason=%v)", result.Action, result.Reason)
		}
	})

	t.Run("idle_suppressed", func(t *testing.T) {
		t.Parallel()
		inst := newHiddenInstance()
		inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
		inst.SyncAtomicTimestamps()

		statusInfo := statusmgr.InstanceStatusInfo{
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusUnknown,
			IdleState:          detection.IdleStateInfo{State: detection.IdleStateTimeout},
		}

		result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

		if result.Action != DetectionActionSkip {
			t.Errorf("expected Skip for Hidden instance with ReasonIdle, got %v (reason=%v)", result.Action, result.Reason)
		}
	})

	t.Run("stale_suppressed", func(t *testing.T) {
		t.Parallel()
		inst := newHiddenInstance()
		// Beyond StalenessThreshold (5m) so the staleness path fires ReasonStale.
		inst.LastMeaningfulOutput = time.Now().Add(-10 * time.Minute)
		inst.UpdatedAt = time.Now().Add(-10 * time.Minute)
		inst.SyncAtomicTimestamps()

		statusInfo := statusmgr.InstanceStatusInfo{
			IsControllerActive: false,
		}

		result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

		if result.Action != DetectionActionSkip {
			t.Errorf("expected Skip for Hidden instance with ReasonStale, got %v (reason=%v)", result.Action, result.Reason)
		}
	})

	// Safety-net cases: the narrowing must not over-suppress ReasonErrorState or
	// ReasonTestsFailing — these must still produce DetectionActionAdd even when Hidden.
	t.Run("error_state_not_suppressed", func(t *testing.T) {
		t.Parallel()
		inst := newHiddenInstance()
		inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
		inst.SyncAtomicTimestamps()

		statusInfo := statusmgr.InstanceStatusInfo{
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusError,
		}

		result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

		if result.Action != DetectionActionAdd {
			t.Errorf("expected Add for Hidden instance with ReasonErrorState (safety net), got %v", result.Action)
		}
		if result.Reason != queue.ReasonErrorState {
			t.Errorf("expected ReasonErrorState, got %v", result.Reason)
		}
	})

	t.Run("tests_failing_not_suppressed", func(t *testing.T) {
		t.Parallel()
		inst := newHiddenInstance()
		inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
		inst.SyncAtomicTimestamps()

		statusInfo := statusmgr.InstanceStatusInfo{
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusTestsFailing,
		}

		result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

		if result.Action != DetectionActionAdd {
			t.Errorf("expected Add for Hidden instance with ReasonTestsFailing (safety net), got %v", result.Action)
		}
		if result.Reason != queue.ReasonTestsFailing {
			t.Errorf("expected ReasonTestsFailing, got %v", result.Reason)
		}
	})
}

// TestDefaultStatusDeterminer_NoControllerApprovalInTerminal is the no-controller analog
// of the regression test for the bug: approval content in terminal must be detected even
// without a controller.
func TestDefaultStatusDeterminer_NoControllerApprovalInTerminal(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps() // keep atomic shadow in sync — see Determine()'s atomic-only reads

	approvalContent := "Yes, allow reading /etc/hosts\nYes, allow once"
	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: false,
	}

	result := determiner.Determine(inst, approvalContent, statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add for approval content without controller, got %v", result.Action)
	}
	if result.Reason != queue.ReasonApprovalPending {
		t.Errorf("expected ReasonApprovalPending, got %v", result.Reason)
	}
	if result.Priority != queue.PriorityHigh {
		t.Errorf("expected PriorityHigh, got %v", result.Priority)
	}
}

// waitingForAgentFooterContent is terminal content that the real StatusDetector
// classifies as StatusWaitingForAgent via the auto-mode footer override (the rest of
// the scan concludes idle, then applyFooterIdleOverride promotes it — see
// session/detection/detector.go's autoModeFooterRegex).
const waitingForAgentFooterContent = "❯ \n──────────────────────────────────────────────────────────────────────────────\n  ⏵⏵ auto mode on · 2 shells · ← for agents"

// TestDefaultStatusDeterminer_NoControllerWaitingForAgent_RecentlyUpdated_StillRemoved
// verifies that a session detected as StatusWaitingForAgent via the no-controller path
// is still removed from the review queue (matching pre-existing behavior) when it was
// updated recently — i.e. within waitingForAgentStuckThreshold.
func TestDefaultStatusDeterminer_NoControllerWaitingForAgent_RecentlyUpdated_StillRemoved(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.UpdatedAt = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{IsControllerActive: false}
	result := determiner.Determine(inst, waitingForAgentFooterContent, statusInfo, detector, DeterminerOptions{})

	if result.ClaudeStatus != detection.StatusWaitingForAgent {
		t.Fatalf("test content did not detect as StatusWaitingForAgent, got %v — fixture content is stale", result.ClaudeStatus)
	}
	if result.Action != DetectionActionRemove {
		t.Errorf("expected Remove for recently-updated WaitingForAgent session, got %v", result.Action)
	}
}

// TestDefaultStatusDeterminer_NoControllerWaitingForAgent_Stale_FallsThroughToTimeBasedAdd
// verifies that a session detected as StatusWaitingForAgent, but last updated long
// before waitingForAgentStuckThreshold, is NOT unconditionally removed — it falls
// through to the normal time-based idle re-add check and gets added back to the queue.
// This guards against a stuck/orphaned background shell (footer count never hits 0)
// hiding a genuinely idle session from the review queue indefinitely.
func TestDefaultStatusDeterminer_NoControllerWaitingForAgent_Stale_FallsThroughToTimeBasedAdd(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-waitingForAgentStuckThreshold - time.Minute)
	inst.UpdatedAt = time.Now().Add(-waitingForAgentStuckThreshold - time.Minute)
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{IsControllerActive: false}
	result := determiner.Determine(inst, waitingForAgentFooterContent, statusInfo, detector, DeterminerOptions{})

	if result.ClaudeStatus != detection.StatusWaitingForAgent {
		t.Fatalf("test content did not detect as StatusWaitingForAgent, got %v — fixture content is stale", result.ClaudeStatus)
	}
	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add (time-based idle fallback) for stale WaitingForAgent session, got %v", result.Action)
	}
	// Reason is ReasonStale rather than ReasonIdle here because UpdatedAt/LastMeaningfulOutput
	// are old enough to also cross the separate terminal-staleness threshold (5m default,
	// checked later in Determine) — either reason confirms the fix: the session fell through
	// to a time-based add instead of being unconditionally removed.
	if result.Reason != queue.ReasonIdle && result.Reason != queue.ReasonStale {
		t.Errorf("expected ReasonIdle or ReasonStale from the time-based fallback, got %v", result.Reason)
	}
}

// TestDefaultStatusDeterminer_ControllerWaitingForAgent_RecentlyUpdated_Removed verifies
// that the controller-active path mirrors the no-controller path's grace-period logic
// (see TestDefaultStatusDeterminer_NoControllerWaitingForAgent_RecentlyUpdated_StillRemoved
// above): a recently-updated StatusWaitingForAgent session is removed, not flagged idle.
func TestDefaultStatusDeterminer_ControllerWaitingForAgent_RecentlyUpdated_Removed(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.UpdatedAt = time.Now().Add(-2 * time.Minute)
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusWaitingForAgent,
	}
	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionRemove {
		t.Errorf("expected Remove for recently-updated controller-active WaitingForAgent session, got %v", result.Action)
	}
}

// TestDefaultStatusDeterminer_ControllerWaitingForAgent_Stale_FallsThroughToIdle verifies
// that a controller-active StatusWaitingForAgent session, last updated well past
// waitingForAgentStuckThreshold, is NOT unconditionally removed — it falls through to the
// normal idle-state/staleness checks exactly as the no-controller path does (see
// TestDefaultStatusDeterminer_NoControllerWaitingForAgent_Stale_FallsThroughToTimeBasedAdd
// above), guarding against a stuck/orphaned background task hiding an idle session forever.
func TestDefaultStatusDeterminer_ControllerWaitingForAgent_Stale_FallsThroughToIdle(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-waitingForAgentStuckThreshold - time.Minute)
	inst.UpdatedAt = time.Now().Add(-waitingForAgentStuckThreshold - time.Minute)
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusWaitingForAgent,
	}
	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add (idle/stale fallback) for stale controller-active WaitingForAgent session, got %v", result.Action)
	}
	// Reason is ReasonIdle or ReasonStale depending on which threshold fires first — either
	// confirms the fix: the session fell through instead of being unconditionally removed.
	if result.Reason != queue.ReasonIdle && result.Reason != queue.ReasonStale {
		t.Errorf("expected ReasonIdle or ReasonStale from the fallback, got %v", result.Reason)
	}
}

// TestDefaultStatusDeterminer_IdleAckSuppression_StaysOutUntilNewOutput verifies that
// acknowledging an idle session (the review queue's "skip" action calling
// MarkAcknowledged()) keeps it out of the queue until genuinely new terminal output
// arrives — exercised via the no-controller time-based idle fallback.
func TestDefaultStatusDeterminer_IdleAckSuppression_StaysOutUntilNewOutput(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "sess-a1b2c3", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()

	t0 := time.Now().Add(-30 * time.Second)
	inst.LastMeaningfulOutput = t0
	inst.UpdatedAt = t0
	inst.LastAcknowledged = t0.Add(1 * time.Second) // acked after output, via "skip"
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{IsControllerActive: false}
	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionSkip {
		t.Errorf("expected Skip for an acknowledged idle session with no new output, got %v (reason %v)", result.Action, result.Reason)
	}

	// New terminal output advances LastMeaningfulOutput past the acknowledgment, then the
	// session idles again past the threshold — suppression must no longer apply.
	newOutput := t0.Add(15 * time.Second)
	inst.LastMeaningfulOutput = newOutput
	inst.UpdatedAt = newOutput
	inst.SyncAtomicTimestamps()

	result = determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add once new output un-suppresses the session, got %v", result.Action)
	}
	if result.Reason != queue.ReasonIdle {
		t.Errorf("expected ReasonIdle, got %v", result.Reason)
	}
}

// TestDefaultStatusDeterminer_IdleAckSuppression_ControllerActive_StaysOutUntilNewOutput
// mirrors TestDefaultStatusDeterminer_IdleAckSuppression_StaysOutUntilNewOutput via the
// controller-active IdleStateTimeout site, proving both sites share suppressedByAck.
func TestDefaultStatusDeterminer_IdleAckSuppression_ControllerActive_StaysOutUntilNewOutput(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "sess-a1b2c3", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()

	t0 := time.Now().Add(-30 * time.Second)
	inst.LastMeaningfulOutput = t0
	inst.UpdatedAt = t0
	inst.LastAcknowledged = t0.Add(1 * time.Second) // acked after output, via "skip"
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusUnknown,
		IdleState:          detection.IdleStateInfo{State: detection.IdleStateTimeout},
	}
	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionSkip {
		t.Errorf("expected Skip for an acknowledged idle session (controller-active) with no new output, got %v (reason %v)", result.Action, result.Reason)
	}

	// New terminal output advances LastMeaningfulOutput past the acknowledgment, then the
	// session idles again past the threshold — suppression must no longer apply.
	newOutput := t0.Add(15 * time.Second)
	inst.LastMeaningfulOutput = newOutput
	inst.UpdatedAt = newOutput
	inst.SyncAtomicTimestamps()

	result = determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add once new output un-suppresses the session, got %v", result.Action)
	}
	if result.Reason != queue.ReasonIdle {
		t.Errorf("expected ReasonIdle, got %v", result.Reason)
	}
}

// TestDefaultStatusDeterminer_ApprovalPending_NeverReachesIdleSuppression verifies that a
// session whose true reason is ReasonApprovalPending is never suppressed via the idle
// path, even when it carries a stale acknowledgment timestamp and an idle-looking
// IdleState — status-based conditions are checked strictly before idle handling in
// Determine(), so the idle-suppression branch is provably unreached.
func TestDefaultStatusDeterminer_ApprovalPending_NeverReachesIdleSuppression(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())

	inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
	inst.MarkStarted()

	t0 := time.Now().Add(-30 * time.Second)
	inst.LastMeaningfulOutput = t0
	inst.UpdatedAt = t0
	// Stale acknowledgment that would suppress an idle reason if the idle-suppression
	// branch were ever reached for this session — it must not be.
	inst.LastAcknowledged = t0.Add(1 * time.Second)
	inst.SyncAtomicTimestamps()

	statusInfo := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusNeedsApproval,
		IdleState:          detection.IdleStateInfo{State: detection.IdleStateTimeout},
	}

	result := determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})

	if result.Reason != queue.ReasonApprovalPending {
		t.Errorf("expected ReasonApprovalPending (idle-suppression branch must be unreachable), got %v", result.Reason)
	}
	if result.Priority != queue.PriorityHigh {
		t.Errorf("expected PriorityHigh, got %v", result.Priority)
	}
	if result.Action != DetectionActionAdd {
		t.Errorf("expected Add, got %v", result.Action)
	}
}

func TestStatusDeterminerInterface_Should_BuildWithOptionsSignature_When_PollerCallSiteChanged(t *testing.T) {
	t.Parallel()
	var _ StatusDeterminer = (*DefaultStatusDeterminer)(nil)
	var _ StatusDeterminer = stubDeterminer{}
	var _ StatusDeterminer = (*optsRecordingDeterminer)(nil)
}

// TestDetermine_HiddenGateReadsSnapshot_NoRaceWithWriter guards the lock-free-read rule:
// Determine must read Hidden through Snapshot(), not the raw field a locked setter writes.
func TestDetermine_HiddenGateReadsSnapshot_NoRaceWithWriter(t *testing.T) {
	t.Parallel()
	detector := detection.NewStatusDetector()
	determiner := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig())
	inst := instance.NewWithData(fields.Data{Title: "review:race", UUID: "bbbb1111-2222-3333-4444-555566667777", Status: domain.Active})
	inst.MarkStarted()
	inst.LastMeaningfulOutput = time.Now().Add(-1 * time.Second)
	inst.SyncAtomicTimestamps()
	instance.SetHiddenForTest(t, inst, false)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			instance.SetHiddenForTest(t, inst, i%2 == 0)
		}
	}()
	statusInfo := statusmgr.InstanceStatusInfo{IsControllerActive: true, ClaudeStatus: detection.StatusSuccess}
	for i := 0; i < 200; i++ {
		determiner.Determine(inst, "", statusInfo, detector, DeterminerOptions{})
	}
	<-done
}
