package domain

import "strings"

// Closed set of ItemSession.end_reason values written for every session exit.
// Other producers (pool_saturated, shutdown, parse_error, dispatch_*, jules_*,
// guardrail stops) keep their own literals; this file owns the values derived
// from a lifecycle exit.
const (
	EndReasonClean       = "clean"
	EndReasonCrash       = "crash"
	EndReasonKilled      = "killed"
	EndReasonTurnCap     = "turn_cap"
	EndReasonIdleTimeout = "idle_timeout"
	EndReasonUnknown     = "unknown"
)

// ClassifyLifecycleExitReason maps the raw reason string carried by an
// EventExited/EventStopped lifecycle event to a closed end_reason value. The
// raw strings are produced in session/instance (operator-destroy, pty-eof,
// dead-pane-*) and session/review_queue_poller.go (reconcile-*).
func ClassifyLifecycleExitReason(raw string) string {
	switch {
	case raw == "operator-destroy":
		return EndReasonKilled
	case raw == "dead-pane-exited-normally":
		return EndReasonClean
	case strings.HasPrefix(raw, "dead-pane-crashed"), raw == "reconcile-session-missing", raw == "pty-eof":
		return EndReasonCrash
	default:
		return EndReasonUnknown
	}
}
