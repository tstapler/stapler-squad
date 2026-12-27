package itemlink

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// BackgroundOutcome is the server-computed result of a hidden (background)
// session, surfaced as Session.background_outcome. See ADR-001 decision 6.
type BackgroundOutcome string

const (
	BackgroundOutcomeCompleted BackgroundOutcome = "completed"
	BackgroundOutcomeFailed    BackgroundOutcome = "failed"
	BackgroundOutcomeUnknown   BackgroundOutcome = "unknown"
)

// failureEndReasons are the ItemSession.end_reason values that mean the
// session failed. end_reason is free text from several producers, so this is
// an allowlist: any value not listed is a non-failure.
var FailureEndReasons = map[string]struct{}{
	"pool_saturated":         {},
	"idle":                   {},
	"timeout":                {},
	"claude_not_found":       {},
	"subprocess_start_error": {},
	"fanout_ceiling":         {},
	"cost_ceiling":           {},
	"other":                  {},
	"parse_error":            {},
	"triage_circuit_tripped": {},
	"dispatch_failed":        {},
	"dispatch_incomplete":    {},
	"jules_timed_out":        {},
	"jules_session_missing":  {},
	"jules_failed":           {},
	"crash":                  {},
	"turn_cap":               {},
	"idle_timeout":           {},
}

// nonFailureEndReasons are the known end_reason values that are not failures.
// It exists so a new producer must be classified deliberately
// (TestEndReasonClassification_ShouldCoverEveryKnownProducer).
var NonFailureEndReasons = map[string]struct{}{
	"":                          {},
	"shutdown":                  {}, // our own restart
	"clean":                     {},
	"killed":                    {},
	"unknown":                   {},
	"jules_completed":           {},
	"jules_completed_no_pr":     {},
	"cost_budget_exceeded":      {}, // CapacityMonitor guardrail via stopGuardrailSession
	"idle_wait_loop_escalation": {}, // CapacityMonitor guardrail via stopGuardrailSession
}

// IsFailureEndReason reports whether endReason is on the failure allowlist.
func IsFailureEndReason(endReason string) bool {
	_, ok := FailureEndReasons[endReason]
	return ok
}

// ComputeBackgroundOutcome derives a hidden session's outcome. is is nil when
// the session has no ItemSession. A recorded verdict wins over a failure
// reason; the diagnose role records no verdict, so it is always unknown.
func ComputeBackgroundOutcome(status domain.Status, is *backlogdto.ItemSessionSummary) BackgroundOutcome {
	if is != nil && is.Role == instance.SessionRoleDiagnose {
		return BackgroundOutcomeUnknown
	}
	if is != nil && hasRecordedResult(is) {
		return BackgroundOutcomeCompleted
	}
	if status == domain.Crashed || (is != nil && IsFailureEndReason(is.EndReason)) {
		return BackgroundOutcomeFailed
	}
	return BackgroundOutcomeUnknown
}

func hasRecordedResult(is *backlogdto.ItemSessionSummary) bool {
	switch is.Role {
	case instance.SessionRoleReview:
		return is.ReviewVerdict != nil
	case instance.SessionRoleTriage:
		return is.TriageResult != ""
	}
	return false
}
