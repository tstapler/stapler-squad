// Package scrollfwd forwards a viewer's scroll-up gesture into a session's own
// fullscreen CLI (Claude Code's PageUp) and captures the redrawn pane, instead
// of reading tmux-native scrollback.
package scrollfwd

import (
	"context"

	"github.com/tstapler/stapler-squad/session/detection"
)

// Host is what a Scroll reads from the session that owns the pane.
type Host interface {
	Program() string
	Title() string
	AltScreenActive() bool
	// DetectedStatusInfo is the detected status and whether a status controller is active at all.
	DetectedStatusInfo() (status detection.DetectedStatus, controllerActive bool)
	SendInputViaControlMode(ctx context.Context, data []byte) error
	// CapturePaneContentPriority captures the visible pane through the resync fast lane.
	CapturePaneContentPriority() (string, error)
	GetScrollbackHistory(startLine, endLine string) (string, error)
}

// State is the per-session transient orchestration state: the scroll lease. The zero value is
// ready to use, and it is deliberately not part of the session's snapshot.
type State struct {
	lease lease
}

// Scroll is a view over a session's State and Host; it holds no state of its own.
type Scroll struct {
	state *State
	host  Host
}

// New returns the scroll surface over state and host.
func New(state *State, host Host) Scroll { return Scroll{state: state, host: host} }
