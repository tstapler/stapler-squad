package instance

import (
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func TestRetryExhausted_should_ReturnTrue_When_AttemptAtOrAboveMax(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "t"})
	inst.RetryAttempt = 2
	inst.RetryMaxAttempts = 2
	if !inst.retryExhausted() {
		t.Error("retryExhausted() = false, want true when RetryAttempt >= RetryMaxAttempts")
	}
}

func TestRetryExhausted_should_ReturnFalse_When_MaxAttemptsUnset(t *testing.T) {
	t.Parallel()
	// A fresh Instance (driver never started, RetryMaxAttempts still its
	// zero value) must not report "exhausted" — that would incorrectly
	// short-circuit every one-shot/no-policy code path.
	inst := NewWithData(fields.Data{Title: "t"})
	if inst.retryExhausted() {
		t.Error("retryExhausted() = true, want false when RetryMaxAttempts is unset (zero)")
	}
}

func TestIsRetryPending_should_ReturnTrue_When_NextRetryAtSet(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "t"})
	inst.NextRetryAt = time.Now().Add(time.Minute)
	if !inst.IsRetryPending() {
		t.Error("IsRetryPending() = false, want true when NextRetryAt is set")
	}
}

func TestBuildRetryContinuationPrompt_should_PrependFailureReasonAndWorktreeHint_When_ReasonGiven(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "t", InitialPrompt: "do the task"})
	inst.RetryAttempt = 2

	got := BuildRetryContinuationPrompt(inst, "tmux_exited")

	if !containsAll(got, "Previous attempt failed due to tmux_exited.", "retry attempt 2", "worktree itself may be the problem", "do the task") {
		t.Errorf("buildRetryContinuationPrompt() = %q, missing expected failure-reason prefix, attempt number, worktree-integrity hint, or fallback prompt text", got)
	}
}

func TestBuildRetryContinuationPrompt_should_ApplyPrefix_When_JSONLContinuationUnavailable(t *testing.T) {
	t.Parallel()
	// No HistoryFilePath set -> buildContinuationPrompt falls back to the
	// generic message, then to InitialPrompt (AC3's fallback path).
	inst := NewWithData(fields.Data{Title: "t", InitialPrompt: "resume the workflow"})

	got := BuildRetryContinuationPrompt(inst, "crashed")

	if !containsAll(got, "Previous attempt failed due to crashed.", "resume the workflow") {
		t.Errorf("buildRetryContinuationPrompt() = %q, want failure-reason prefix applied even on the fallback prompt path", got)
	}
}

func containsAll(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestIsRetryPending_should_ReturnFalse_When_NoRetryScheduledOrInFlight(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "t"})
	if inst.IsRetryPending() {
		t.Error("IsRetryPending() = true, want false for a fresh instance")
	}
}
