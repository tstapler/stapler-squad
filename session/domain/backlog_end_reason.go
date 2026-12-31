package domain

import (
	"strconv"
	"strings"
	"time"
)

// Closed set of ItemSession.end_reason values written for every session exit.
// Other producers (pool_saturated, shutdown, parse_error, dispatch_*, jules_*,
// guardrail stops) keep their own literals; this file owns the values derived
// from a lifecycle exit or a driver stop.
const (
	EndReasonClean       = "clean"
	EndReasonCrash       = "crash"
	EndReasonKilled      = "killed"
	EndReasonTurnCap     = "turn_cap"
	EndReasonIdleTimeout = "idle_timeout"
	EndReasonUnknown     = "unknown"
)

// EndReasonRefineWindow bounds how long after ended_at a blank or "unknown"
// reason may still be replaced: two 60s reconcile ticks.
const EndReasonRefineWindow = 2 * time.Minute

// Raw lifecycle reasons for deliberate ends that the caller announces itself.
const (
	ExitReasonPaneKilled = "pane-killed"
	ExitReasonIdleStop   = "idle-timeout"
	ExitReasonHibernated = "hibernated"
)

const (
	deadPaneCrashedPrefix = "dead-pane-crashed"
	exitCodePrefix        = "exited: code="
	reconnectFailedPrefix = "reconnect failed:"
)

// lifecycleExitReasons maps every fixed raw reason a producer sends. A
// transport ending (PTY EOF, control mode closing, a lost reconnect) says
// nothing about how the program ended, so those are deliberately unknown.
var lifecycleExitReasons = map[string]string{
	"operator-destroy":                   EndReasonKilled,
	ExitReasonPaneKilled:                 EndReasonKilled,
	ExitReasonIdleStop:                   EndReasonIdleTimeout,
	ExitReasonHibernated:                 EndReasonKilled, // exit-derived, so a resume reopens the row
	"dead-pane-exited-normally":          EndReasonClean,
	"reconcile-session-missing":          EndReasonCrash,
	"crash: process exited unexpectedly": EndReasonCrash,
	"pty-eof":                            EndReasonUnknown,
	"control-mode-%exit":                 EndReasonUnknown,
	"control-mode-pipe-closed":           EndReasonUnknown,
	"session-closed":                     EndReasonUnknown,
	"control-mode-stopped":               EndReasonUnknown, // a deliberate close; never delivered
}

// LookupLifecycleExitReason maps the raw reason of an EventExited/EventStopped
// lifecycle event to a closed end_reason value; known is false for a string no
// producer is documented to send. Producers are session/instance,
// session/review_queue_poller.go, session/tmux control mode, session/tymux and
// the native process backend; tools/sourceguards/session/lifecycle_reason_scan_test.go checks them.
func LookupLifecycleExitReason(raw string) (endReason string, known bool) {
	if r, ok := lifecycleExitReasons[raw]; ok {
		return r, true
	}
	if code, ok := strings.CutPrefix(raw, exitCodePrefix); ok {
		n, err := strconv.Atoi(code)
		switch {
		case err != nil:
			return EndReasonUnknown, code == "unknown"
		case n == 0:
			return EndReasonClean, true
		default:
			return EndReasonCrash, true
		}
	}
	switch {
	case strings.HasPrefix(raw, deadPaneCrashedPrefix):
		return EndReasonCrash, true
	case strings.HasPrefix(raw, reconnectFailedPrefix):
		return EndReasonUnknown, true
	}
	return EndReasonUnknown, false
}

// ClassifyLifecycleExitReason is LookupLifecycleExitReason without the flag.
func ClassifyLifecycleExitReason(raw string) string {
	r, _ := LookupLifecycleExitReason(raw)
	return r
}

// DeadPaneExitReason is the raw lifecycle reason for a pane whose program's exit
// status was read: the same strings MarkExitedNormally and MarkCrashed send.
func DeadPaneExitReason(code int, signal string) string {
	if code == 0 && signal == "" {
		return "dead-pane-exited-normally"
	}
	detail := "exit code " + strconv.Itoa(code)
	if signal != "" {
		detail = "signal " + signal
	}
	return deadPaneCrashedPrefix + ": " + detail
}

// EndReasonForStop is the end_reason of an item session closed because its
// autonomous driver stopped. Stops that say nothing about the session's own
// end are unknown.
func EndReasonForStop(reason StopReason, snap StopSnapshot) string {
	switch reason {
	case StopReasonDone:
		return EndReasonClean
	case StopReasonMaxTurns:
		return EndReasonTurnCap
	case StopReasonStaleWork, StopReasonStartupTimeout:
		return EndReasonIdleTimeout
	case StopReasonDeadPane:
		if snap.PaneDead && snap.ExitCode == 0 {
			return EndReasonClean
		}
		return EndReasonCrash
	case StopReasonCancelledExternal:
		return EndReasonKilled
	default:
		return EndReasonUnknown
	}
}

// IsExitDerivedEndReason reports whether reason records how a process ended, as
// opposed to a decision about the item session (turn cap, parse error, ...). A
// relaunch of the same session reopens only these.
func IsExitDerivedEndReason(reason string) bool {
	switch reason {
	case "", EndReasonClean, EndReasonCrash, EndReasonKilled, EndReasonUnknown:
		return true
	}
	return false
}
