package pane

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/streamhub"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// CapturePaneContent captures the current visible tmux pane content.
// This is a simple wrapper around TmuxSession.CapturePaneContent() for compatibility
// with the terminal WebSocket handlers.
func (t Terminal) CapturePaneContent() (string, error) {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return "", streamhub.ErrSessionNotStarted
	}
	return t.host.Manager().CapturePaneContent()
}

// CapturePaneContentContext is CapturePaneContent with ctx bounding the capture subprocess.
// Unlike PreviewContext it never falls back to the raw PTY buffer: a failed capture is an error.
func (t Terminal) CapturePaneContentContext(ctx context.Context) (string, error) {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return "", streamhub.ErrSessionNotStarted
	}
	if c, ok := proccontract.CapabilityOf[proccontract.ContextCapturer](t.host.WiredManager()); ok {
		return c.CapturePaneContentContext(ctx)
	}
	return t.host.Manager().CapturePaneContent()
}

// terminalResyncExecGateFastLaneFlagName mirrors server/services'
// terminalResyncExecGateFastLaneFlagName (flagsvc/feature_flag_service.go). It can't
// be shared directly — server/services imports session, so the reverse
// import would cycle — so the literal is duplicated here; keep both in sync
// if the flag is ever renamed.
const terminalResyncExecGateFastLaneFlagName = "terminal:resync-exec-gate-fast-lane"

// CapturePaneContentPriority captures the current visible tmux pane content
// via the resync exec-gate fast lane (Epic 4.2) when the instance is
// tmux-backed, falling back to the plain CapturePaneContent() call for
// non-tmux-backed instances (there is no fast lane to reach there, and the
// plain call is a correct, if unoptimized, behavior).
func (t Terminal) CapturePaneContentPriority() (string, error) {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return "", streamhub.ErrSessionNotStarted
	}
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](t.host.WiredManager()); ok {
		return p.CapturePaneContentPriority()
	}
	t.logFastLaneAssertionFailure("CapturePaneContentPriority")
	// Scroll-forward and resync read an exited pane's final grid, so don't surface the exit.
	return tymux.FinalScreen(t.host.Manager().CapturePaneContent())
}

// CapturePaneContentRawPriority mirrors CapturePaneContentPriority but
// returns the unjoined variant — see CapturePaneContentRaw's doc comment for
// why a terminal-rendering caller needs this instead of the joined form. The
// non-tmux fallback is CapturePaneContentRaw, not CapturePaneContent, for the
// same reason.
//
// ctx is caller-supplied, not manufactured here — see
// session/tmux/exec_gate.go's runFastLaneSubprocess doc comment: a resync
// operation calls this alongside RefreshTmuxClientPriority/
// GetPaneDimensionsPriority in sequence, and all of them must share the same
// overall deadline rather than each getting an independent fresh one.
func (t Terminal) CapturePaneContentRawPriority(ctx context.Context) (streamhub.RawPaneContent, error) {
	if !t.terminalScreenReady() {
		return "", streamhub.ErrSessionNotStarted
	}
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](t.host.WiredManager()); ok {
		content, err := p.CapturePaneContentRawPriority(ctx)
		return streamhub.RawPaneContent(content), err
	}
	t.logFastLaneAssertionFailure("CapturePaneContentRawPriority")
	content, err := t.host.Manager().CapturePaneContentRaw()
	return streamhub.RawPaneContent(content), err
}

// RefreshTmuxClientPriority forces the tmux client to refresh via the resync
// exec-gate fast lane (Epic 4.2) when the instance is tmux-backed, falling
// back to the plain RefreshTmuxClient() call otherwise. See
// CapturePaneContentPriority's doc comment for the fallback rationale, and
// CapturePaneContentRawPriority's for why ctx is caller-supplied.
func (t Terminal) RefreshTmuxClientPriority(ctx context.Context) error {
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](t.host.WiredManager()); ok {
		return p.RefreshClientPriority(ctx)
	}
	t.logFastLaneAssertionFailure("RefreshTmuxClientPriority")
	return t.host.Manager().RefreshClient()
}

// GetPaneDimensionsPriority mirrors GetPaneDimensions but routes its
// subprocess fallback through the resync exec-gate fast lane when the
// instance is tmux-backed — see TmuxSession.GetPaneDimensionsPriority's doc
// comment. ctx is caller-supplied, for the same shared-deadline reason as
// CapturePaneContentRawPriority.
func (t Terminal) GetPaneDimensionsPriority(ctx context.Context) (width, height int, err error) {
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](t.host.WiredManager()); ok {
		return p.GetPaneDimensionsPriority(ctx)
	}
	t.logFastLaneAssertionFailure("GetPaneDimensionsPriority")
	return t.host.Manager().GetPaneDimensions()
}

// logFastLaneAssertionFailure logs, at debug level, that a Priority() call
// fell back to its non-priority sibling because the process manager wasn't a
// *TmuxBackend. It's a no-op unless terminal:resync-exec-gate-fast-lane is
// on: with the flag off, falling back is the expected no-op path and would
// just be noise. With the flag on, this distinguishes "flag on but this
// instance genuinely can't reach the fast lane" (e.g. a non-tmux backend)
// from "flag off, fast lane never attempted" — see pre-mortem.md P2 #4: a
// silent fallback here would otherwise mask a broken type assertion behind
// an unmoved top-line metric.
func (t Terminal) logFastLaneAssertionFailure(method string) {
	if !config.LoadConfig().GetFeatureFlag(terminalResyncExecGateFastLaneFlagName) {
		return
	}
	log.Debug("fast-lane priority call fell back to non-priority path: instance is not tmux-backed",
		"method", method, "instanceID", t.host.UUID(), "title", t.host.Title())
}

// IsAlternateScreenActiveBootstrap directly queries tmux (`#{alternate_on}`)
// for whether this instance's pane is currently showing its alternate
// screen buffer -- unlike GetAltScreenActive(), which only reflects
// transitions ObserveAltScreenTransition has actually observed live. Used
// once to bootstrap the initial snapshot sent to a fresh connection/hub
// (server/services/connectrpc_websocket.go's altScreenActiveForSnapshot):
// a session that entered alt screen before any output tap started
// observing it would otherwise report false forever, since byte-stream
// tracking alone can never recover a transition it missed. A successful
// query also persists its result via SetAltScreenActiveBootstrap, so
// AppScrollGate's own GetAltScreenActive() read sees the corrected value
// too, not just the one-off snapshot this call was made for. Returns false
// (not an error) for a non-tmux backend or a failed query -- this is a
// best-effort bootstrap, not a required capability.
func (t Terminal) IsAlternateScreenActiveBootstrap() bool {
	q, ok := proccontract.CapabilityOf[proccontract.AltScreenQuerier](t.host.WiredManager())
	if !ok {
		return false
	}
	active, err := q.IsAlternateScreenActive()
	if err != nil {
		log.ForSession(t.host.Title()).Debug("IsAlternateScreenActiveBootstrap query failed", "err", err)
		return false
	}
	t.host.SetAltScreenActiveBootstrap(active)
	return active
}

// CapturePaneContentRaw captures pane content with ANSI codes preserved (no line joining).
// Essential for hybrid streaming where cursor positioning codes must be preserved.
func (t Terminal) CapturePaneContentRaw() (streamhub.RawPaneContent, error) {
	if !t.terminalScreenReady() {
		return "", streamhub.ErrSessionNotStarted
	}

	content, err := t.host.Manager().CapturePaneContentRaw()
	return streamhub.RawPaneContent(content), err
}

// CapturePaneContentRawContext mirrors CapturePaneContentRaw but honors ctx:
// it delegates to CapturePaneContentRawPriority, which already races the
// underlying capture against ctx.Done() via the resync exec-gate fast lane
// (session/tmux/exec_gate.go's runFastLaneSubprocess) for tmux-backed
// instances. Satisfies streamhub.SessionController for
// StreamHub.applyNegotiatedSize.
func (t Terminal) CapturePaneContentRawContext(ctx context.Context) (streamhub.RawPaneContent, error) {
	return t.CapturePaneContentRawPriority(ctx)
}

// CapturePaneRedraw captures a first paint that restores terminal state (modes, title, alt
// screen, scroll region, cursor) when the backend can produce one, so an attaching client's keys,
// paste and mouse work immediately. ok is false for backends that only have a text capture (tmux)
// and for a daemon too old to report terminal state, leaving callers on CapturePaneContentRaw's
// legacy paint; the no-capability case never touches the pane.
// Satisfies streamhub.FullStateSnapshotter.
func (t Terminal) CapturePaneRedraw(ctx context.Context) (streamhub.FullStateSnapshot, bool, error) {
	c, ok := proccontract.CapabilityOf[proccontract.RedrawCapturer](t.host.Manager())
	if !ok {
		return streamhub.FullStateSnapshot{}, false, nil
	}
	if !t.terminalScreenReady() {
		return streamhub.FullStateSnapshot{}, false, streamhub.ErrSessionNotStarted
	}
	data, altScreen, ok, err := c.CapturePaneRedraw(ctx)
	if err != nil || !ok {
		return streamhub.FullStateSnapshot{}, false, err
	}
	// The daemon's emulator is the authority on alt screen; keep the live-tracked flag that
	// AppScrollGate reads in step, as IsAlternateScreenActiveBootstrap does for tmux.
	if snap := t.host.Snapshot(); !snap.AltScreenBootstrapped || snap.AltScreenActive != altScreen {
		t.host.SetAltScreenActiveBootstrap(altScreen)
	}
	return streamhub.FullStateSnapshot{Data: data, AltScreen: altScreen}, true, nil
}

// SetPaneActivity forwards the hub's per-session priority class to the backend daemon when it
// takes hints; otherwise it is a no-op. Satisfies streamhub.ActivityHinter.
func (t Terminal) SetPaneActivity(ctx context.Context, activity qos.Activity) error {
	h, ok := proccontract.CapabilityOf[proccontract.PaneActivityHinter](t.host.Manager())
	if !ok {
		return nil
	}
	return h.SetPaneActivity(ctx, activity)
}

// SupportsInStreamResync reports whether ResyncInStream can splice by sequence number right now.
// Satisfies streamhub.InStreamResyncer.
func (t Terminal) SupportsInStreamResync() bool {
	c, ok := proccontract.CapabilityOf[proccontract.InStreamResyncer](t.host.Manager())
	return ok && t.terminalScreenReady() && c.SupportsInStreamResync()
}

// ResyncInStream captures the pane and splices a redraw plus all later output into every raw
// output subscriber's stream, in order. Satisfies streamhub.InStreamResyncer.
func (t Terminal) ResyncInStream(ctx context.Context) error {
	c, ok := proccontract.CapabilityOf[proccontract.InStreamResyncer](t.host.Manager())
	if !ok {
		return streamhub.ErrSessionNotStarted
	}
	if !t.terminalScreenReady() {
		return streamhub.ErrSessionNotStarted
	}
	return c.ResyncInStream(ctx)
}

// GetCurrentPaneContent captures the current visible tmux pane content.
// Delegates to processManager.CaptureViewport.
func (t Terminal) GetCurrentPaneContent(lines int) (string, error) {
	content, err := t.host.Manager().CaptureViewport(lines)
	if err != nil {
		return "", fmt.Errorf("failed to capture current pane content: %w", err)
	}
	return content, nil
}

// GetPaneCursorPosition gets the current cursor position in the tmux pane.
// Returns cursor X (column) and Y (row) coordinates, both 0-based.
func (t Terminal) GetPaneCursorPosition() (x, y int, err error) {
	return t.host.Manager().GetCursorPosition()
}

// GetPaneDimensions gets the current dimensions of the tmux pane.
// Returns width (columns) and height (rows).
func (t Terminal) GetPaneDimensions() (width, height int, err error) {
	return t.host.Manager().GetPaneDimensions()
}

// GetScrollbackHistory captures scrollback history from tmux using line ranges.
// Uses tmux's native scrollback capabilities instead of stored sequences.
// startLine and endLine follow tmux conventions: negative numbers go back from current position,
// use "-" for the start/end of history.
func (t Terminal) GetScrollbackHistory(startLine, endLine string) (string, error) {
	return t.host.Manager().CapturePaneContentWithOptions(startLine, endLine)
}
