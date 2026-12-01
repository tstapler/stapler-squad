package pane

import (
	"context"
	"errors"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// PreviewBlocked reports whether preview capture should be skipped for this instance -
// either because it hasn't started yet, or because its lifecycle status makes a live
// terminal capture meaningless (Paused/Stopped/Hibernated).
//
// Reads Host.Gate(), which never waits on the session's lock: StopController holds it across a
// controller join, and terminal I/O must not stall behind that.
// Preview() and PreviewFullHistory() share this check so the two can't drift.
func (t Terminal) PreviewBlocked() bool {
	status := t.host.Gate()
	return !t.host.Started() || status == domain.Paused || status == domain.Stopped || status == domain.Hibernated
}

// Preview returns the current visible terminal content.
// Prefers tmux's own capture-pane (authoritative rendered screen) for tmux-backed
// instances; falls back to the in-memory PTY buffer from claudectl.ClaudeController otherwise.
//
// Its underlying capture-pane subprocess runs with context.Background() and
// cannot be cancelled. Driver-loop callers (session_driver.go) MUST use
// PreviewContext(ctx) with the loop's own cancellable ctx instead — an
// in-flight Preview() call here previously blocked the driver goroutine from
// ever reaching its `defer cancel()` on stop, leaking the capture-pane
// subprocess across Driver().Stop/Destroy().
func (t Terminal) Preview() (string, error) {
	if t.PreviewBlocked() {
		return "", nil
	}

	// tmux performs real terminal emulation (cursor movement, redraws, screen
	// clears), so capture-pane returns the actual current screen rather than an
	// approximation reconstructed from a raw byte stream. CapturePaneContent has
	// a 1s TTL cache (see TmuxProcessManager), so preferring it here does not add
	// a subprocess spawn on every poll tick.
	if _, ok := proccontract.CapabilityOf[proccontract.CachedScreenCapturer](t.host.WiredManager()); ok {
		if content, err := t.host.WiredManager().CapturePaneContent(); err == nil {
			return content, nil
		}
	}

	// Native backend (capture-pane not yet implemented there) or tmux capture
	// failed: fall back to the in-memory PTY buffer.
	// GetRecentOutput(0) would return the ENTIRE 10MB session-lifetime buffer
	// (PTYAccess.GetRecentOutput treats n<=0 as "give me everything"), not the
	// current screen — a dialog answered minutes ago would still scan as
	// "visible" to callers like isStartupDialog/shouldApprovePrompt for as
	// long as it takes 10MB of subsequent output to evict it. Bound the read
	// to the same tail window the working status-detection path already uses.
	if raw, ok := t.host.RecentOutput(detection.StatusDetectionTailBytes); ok {
		return string(raw), nil
	}

	// No controller at all (e.g. external/attached sessions): try capture-pane
	// directly. Skip the TmuxAlive() pre-check (which spawns a subprocess); let
	// CapturePaneContent handle the "session doesn't exist" case via its own error path.
	content, err := tymux.FinalScreen(t.host.Manager().CapturePaneContent())
	if err != nil {
		return "", nil
	}

	return content, nil
}

// CapturePaneContentFinal is CapturePaneContent for readers that want what an
// exited pane last showed (previews, debug dumps) rather than a fail-fast
// ErrPaneExited. Liveness-sensitive loops keep calling CapturePaneContent.
func (t Terminal) CapturePaneContentFinal() (string, error) {
	return tymux.FinalScreen(t.CapturePaneContent())
}

// PreviewContext is Preview with an external context threaded onto the
// underlying tmux subprocess call itself (not just the exec-gate wait), so a
// caller that cancels ctx can kill an already-running capture-pane process
// rather than only giving up on waiting for it. Used by the SessionDriver
// polling loop (session_driver.go), whose stop channel needs to interrupt a
// capture already in flight so Driver().Stop's bounded join can't stall
// on a stuck subprocess — see runGatedWith's doc comment in
// session/tmux/exec_gate.go for why the gate's own timeout doesn't cover
// this. Falls back to the plain, non-cancellable Preview() for backends that
// don't expose a context-aware capture (native backend, no active tmux
// session, or no controller).
func (t Terminal) PreviewContext(ctx context.Context) (string, error) {
	if t.PreviewBlocked() {
		return "", nil
	}

	if c, ok := proccontract.CapabilityOf[proccontract.ContextCapturer](t.host.WiredManager()); ok {
		content, err := c.CapturePaneContentContext(ctx)
		if err == nil {
			return content, nil
		}
		// A cancellation/deadline means the caller no longer wants this
		// result — falling back to the non-cancellable Preview() here
		// would silently ignore that and block on a fresh subprocess
		// call anyway, defeating the whole point of threading ctx
		// through in the first place (see doc comment above). Only
		// fall back for genuine capture failures (e.g. subprocess
		// error, no pane).
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", ctx.Err()
		}
	}

	return t.Preview()
}

// PreviewFullHistory captures the entire tmux pane output including full scrollback history.
func (t Terminal) PreviewFullHistory() (string, error) {
	if t.PreviewBlocked() {
		return "", nil
	}

	// Check if the tmux session is still alive before trying to capture content
	if !t.TmuxAlive() {
		return "", nil
	}

	content, err := t.host.Manager().CapturePaneContentWithOptions("-", "-")
	if err != nil {
		return "", err
	}

	return content, nil
}
