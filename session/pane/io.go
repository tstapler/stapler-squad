package pane

import (
	"context"
	"fmt"
	"os"

	ptyPkg "github.com/creack/pty"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/streamhub"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// GetPTYReader returns the PTY file handle for the tmux session.
func (t Terminal) GetPTYReader() (*os.File, error) {
	if !t.host.Started() {
		return nil, fmt.Errorf("session not started")
	}
	return t.host.Manager().GetPTY()
}

// RestoredPTY returns the PTY of a pane RestoreProcess just attached. Unlike GetPTYReader it
// has no started gate: a boot-loaded instance is not started until its first lazy restore.
func (t Terminal) RestoredPTY() (*os.File, error) {
	return t.host.Manager().GetPTY()
}

// GetPTYSession returns a live, resizable terminal connection for this
// instance's raw (non-control-mode) PTY-attach path --
// server/services/session_service.go's StreamTerminal raw-PTY fallback
// (ssh-remote-workspaces Phase 4, Task 4.4.1d). For a local instance this is
// exactly GetPTYReader()'s *os.File (which already satisfies
// tmux.PtySession: *os.File has Read/Write/Close, and localPTYSession below
// adds Resize via pty.Setsize). For a remote instance (IsRemote()) it opens
// a fresh SSH-backed PTY attached to the SAME remote tmux session via
// sshtransport.SSHPtyFactory (RequestPty + "tmux ... attach-session ..."), so a
// remote session's raw-PTY consumers see byte-identical behavior to a local
// one, differing only in transport underneath -- matching Story 4.4.1's
// acceptance criteria for streamViaControlMode, applied here to this
// separate raw-PTY code path. cols/rows seed the PTY's initial size (no
// terminal dimensions flow through StreamTerminal's handshake the way
// streamViaControlMode's CurrentPaneRequest does, so callers pass their own
// best-known size; tmux.defaultAttachCols/Rows-equivalent values are a
// reasonable default when none is known yet).
func (t Terminal) GetPTYSession(ctx context.Context, cols, rows int) (tmux.PtySession, error) {
	if !t.host.ExecutionTarget().IsRemote() {
		ptyFile, err := t.GetPTYReader()
		if err != nil {
			return nil, fmt.Errorf("failed to get PTY reader: %w", err)
		}
		return &localPTYSession{File: ptyFile}, nil
	}

	remote, ok := t.host.ExecutionTarget().(proccontract.RemoteExecutionTarget)
	if !ok {
		return nil, fmt.Errorf("session: IsRemote() true but ExecutionTarget is %T, not RemoteExecutionTarget", t.host.ExecutionTarget())
	}
	sshRunner, ok := remote.Runner().(*sshtransport.SSHRunner)
	if !ok {
		return nil, fmt.Errorf("session: remote target's CommandRunner is %T, not *sshtransport.SSHRunner", remote.Runner())
	}
	tmuxSession := t.GetTmuxSession()
	if tmuxSession == nil {
		return nil, fmt.Errorf("session: no tmux session to attach to")
	}

	// Declared as the tmux.RemotePtyFactory interface (not the concrete
	// *sshtransport.SSHPtyFactory NewSSHPtyFactory returns) so this call site is
	// actually written against the interface, matching how PtyFactory
	// itself is consumed elsewhere in this codebase (TmuxSession's
	// ptyFactory field is PtyFactory-typed despite Pty{} being its only real
	// implementation) -- see RemotePtyFactory's doc comment in
	// session/tmux/pty.go for why the interface exists at all.
	var factory tmux.RemotePtyFactory = sshtransport.NewSSHPtyFactory(sshRunner)

	// WrapRemoteCommand applies the same $TMUX-unset/$TERM-forced treatment
	// startRemoteControlMode applies to the remote "tmux -C attach-session"
	// -- necessary here too since "tmux attach-session" (no -C) is even more
	// sensitive to a stale/absent $TERM (it renders the pane directly,
	// unlike control mode's structured text protocol).
	runName, runArgs := tmux.WrapRemoteCommand(tmux.Binary(), tmuxSession.AttachArgs())
	ws := &ptyPkg.Winsize{Rows: tmux.ClampWinsizeDim(rows), Cols: tmux.ClampWinsizeDim(cols)}
	return factory.StartPty(ctx, ws, "", runName, runArgs...)
}

// localPTYSession adapts *os.File to tmux.PtySession for GetPTYSession's
// local branch -- *os.File already has Read/Write/Close; Resize is the only
// method it's missing, implemented via the same pty.Setsize the local
// control-mode/raw-attach paths already use elsewhere in this codebase
// (session/tmux/tmux.go's updateWindowSize).
type localPTYSession struct {
	*os.File
}

func (l *localPTYSession) Resize(cols, rows int) error {
	return ptyPkg.Setsize(l.File, &ptyPkg.Winsize{
		Rows: tmux.ClampWinsizeDim(rows),
		Cols: tmux.ClampWinsizeDim(cols),
	})
}

// WriteToPTY writes data to the PTY, sending input to the terminal session.
// This is used for forwarding client input to the tmux session.
func (t Terminal) WriteToPTY(data []byte) (int, error) {
	if !t.host.Started() {
		return 0, fmt.Errorf("session not started")
	}
	return t.host.Manager().SendKeys(string(data))
}

// ResizePTY resizes the terminal dimensions.
// This is used when clients resize their terminal windows.
func (t Terminal) ResizePTY(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("invalid terminal size %dx%d", cols, rows)
	}
	if !t.host.Started() {
		return fmt.Errorf("session not started")
	}
	if err := t.host.Manager().SetWindowSize(cols, rows); err != nil {
		return fmt.Errorf("failed to resize terminal: %w", err)
	}
	return nil
}

// ResizePTYContext mirrors ResizePTY but returns as soon as ctx is canceled or
// its deadline expires, instead of blocking out ResizePTY's own unbounded
// resize-window subprocess call (session/tmux/tmux.go's SetWindowSize
// fallback path, gated by the DEFAULT exec-gate pool's own independent 5s
// timeout — not the caller's ctx at all). Same goroutine-race pattern as
// SetWindowSizeContext/CapturePaneContentRawPriority for the resync fast
// lane. handleCurrentPaneRequest is the sole caller: without this, its resize
// step could silently add several more seconds on top of the shared
// tmux.ResyncFastLaneTimeout budget the rest of that function already
// respects — reproducing the exact "sequential unbounded calls exceed the
// client's stall watchdog" incident class session/tmux/exec_gate.go's
// runFastLaneSubprocess doc comment describes fixing (2026-08-25), just via
// the one call site that was missed.
func (t Terminal) ResizePTYContext(ctx context.Context, cols, rows int) error {
	done := make(chan error, 1)
	go func() { done <- t.ResizePTY(cols, rows) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SendPrompt sends a prompt to the tmux session. Delegates to processManager.SendPromptWithEnter.
func (t Terminal) SendPrompt(prompt string) error {
	if !t.host.Started() {
		return fmt.Errorf("instance not started")
	}
	return t.host.Manager().SendPromptWithEnter(prompt)
}

// StartControlMode starts the control mode stream on the underlying tmux
// session. This is the actual point where control-mode ownership is
// acquired, so every caller -- RPC handlers today, any future direct caller
// -- is protected even without calling streamhub.AcquireOwnershipLock
// itself. It doesn't assert an expected StreamPath because both the legacy
// and hub-owned paths call it unconditionally (the underlying subprocess
// start is refcounted either way); running inside AcquireAndResolve's
// critical section still makes a concurrent HubRegistry.GetOrCreate for the
// same session block on it rather than race.
func (t Terminal) StartControlMode() error {
	name := t.host.Manager().GetSessionIdentifier()
	if name == "" {
		// No session name (uninitialized instance, or non-tmux backend) means
		// no key to lock on -- every such instance would otherwise serialize
		// against each other under the same "" key for no reason.
		return t.host.Manager().StartControlMode()
	}
	return streamhub.AcquireOwnershipLock(name).AcquireAndResolve(effectiveStreamHubFlag(), func(streamhub.StreamPath) error {
		return t.host.Manager().StartControlMode()
	})
}

// effectiveStreamHubFlag mirrors server/services' useStreamHub(): both call
// config.EffectiveStreamHubEnabled, the single source of truth for the
// STAPLER_SQUAD_USE_STREAM_HUB/StreamHubGlobalOverride/rehearsal-gate
// resolution, duplicated as a thin wrapper here rather than imported
// (server/services must not be imported by package session — the reverse of
// the one-way dependency this project relies on) so this package's own
// ownership-lock choke point in StartControlMode observes the identical
// effective flag value.
func effectiveStreamHubFlag() bool {
	return config.EffectiveStreamHubEnabled(config.LoadConfig())
}

// StopControlMode stops the control mode stream.
func (t Terminal) StopControlMode() error {
	return t.host.Manager().StopControlMode()
}

// SubscribeControlModeUpdates returns a subscriber ID and a read-only output channel.
// Returns a pre-closed channel if the tmux session is not available.
func (t Terminal) SubscribeControlModeUpdates() (string, <-chan []byte) {
	return t.host.Manager().SubscribeToControlModeUpdates()
}

// UnsubscribeControlModeUpdates removes a subscriber by ID.
func (t Terminal) UnsubscribeControlModeUpdates(id string) {
	t.host.Manager().UnsubscribeFromControlModeUpdates(id)
}

// SetWindowSize propagates window size changes to the tmux session.
// This enables proper terminal resizing in environments like IntelliJ where SIGWINCH doesn't work.
//
// Guards on the started flag and status the same way CapturePaneContent and its
// siblings do, returning streamhub.ErrSessionNotStarted instead of falling
// through to the process manager's SetWindowSize. HasSession() alone is not a readiness
// signal: LoadInstances()'s reconciliation wires the *tmux.TmuxSession object
// (instance_serialization.go) synchronously, well before the async
// Start()/RestoreWithWorkDir() call that actually installs the PTY, so a
// resize landing in that window used to reach tmux.TmuxSession.SetWindowSize
// and fail with a raw "PTY is not initialized" error that
// StreamHub.applyNegotiatedSize's errors.Is(err, ErrSessionNotStarted)
// skip-and-retry branch (hub.go) couldn't recognize, plus logged a spurious
// WARN on every restart.
func (t Terminal) SetWindowSize(cols, rows int) error {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return streamhub.ErrSessionNotStarted
	}
	if t.host.Manager().HasSession() {
		return t.host.Manager().SetWindowSize(cols, rows)
	}
	return nil
}

// SetWindowSizeContext mirrors SetWindowSize but returns as soon as ctx is
// canceled or its deadline expires, instead of only ever waiting out
// SetWindowSize's own internal fixed timeout — the underlying tmux command
// path (session/tmux/tmux.go's cmCtx) has no caller-overridable context, so
// this wraps the blocking call in a goroutine and races it against ctx,
// following the same pattern as CapturePaneContentRawPriority for the
// resync fast lane. StreamHub.applyNegotiatedSize is the sole caller, via
// the streamhub.SessionController interface.
func (t Terminal) SetWindowSizeContext(ctx context.Context, cols, rows int) error {
	done := make(chan error, 1)
	go func() { done <- t.SetWindowSize(cols, rows) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RefreshTmuxClient forces the tmux client to refresh, triggering a redraw
// of the process running inside. This is critical after resizing to ensure
// cursor positions and line wrapping are recalculated for the new dimensions.
func (t Terminal) RefreshTmuxClient() error {
	return t.host.Manager().RefreshClient()
}

// BuildSubmittableInput appends EnterKeySequence to input when pressEnter is
// true, so SendKeys submits the line instead of leaving it unsubmitted in
// the input buffer. pressEnter stays a parameter because some callers
// forward a caller-supplied runtime choice (an MCP tool arg, an RPC field);
// callers that always want Enter pressed should use
// BuildSubmittableInputAndSubmit instead.
func BuildSubmittableInput(input string, pressEnter bool) string {
	if pressEnter {
		return input + writelease.EnterKeySequence
	}
	return input
}

// BuildSubmittableInputAndSubmit is BuildSubmittableInput with pressEnter
// always true, for call sites that unconditionally want Enter pressed.
func BuildSubmittableInputAndSubmit(input string) string {
	return BuildSubmittableInput(input, true)
}

// SendKeys sends keys to the tmux session.
func (t Terminal) SendKeys(keys string) error {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return fmt.Errorf("cannot send keys to instance that has not been started or is paused")
	}
	_, err := t.host.Manager().SendKeys(keys)
	return err
}

// SendKeysN is SendKeys that keeps the byte count, so a caller can tell a write
// that provably wrote nothing (0, err) from one that may have written. Its only
// caller is SubmitReplyOnce.
func (t Terminal) SendKeysN(keys string) (int, error) {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return 0, fmt.Errorf("cannot send keys to instance that has not been started or is paused")
	}
	return t.host.Manager().SendKeys(keys)
}

// SendInputViaControlMode sends raw bytes through the existing control mode connection,
// avoiding the subprocess spawn overhead and timeout risk of exec.CommandContext.
func (t Terminal) SendInputViaControlMode(ctx context.Context, data []byte) error {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return fmt.Errorf("cannot send input to instance that has not been started or is paused")
	}
	return t.host.Manager().SendInputViaControlMode(ctx, data)
}

// CanFallBackToTmuxSendKeys reports whether the pane is a real tmux session, so `tmux send-keys`
// against a title-derived session name can reach it. False for tymux and native backends.
func (t Terminal) CanFallBackToTmuxSendKeys() bool {
	_, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](t.host.Manager())
	return ok
}

// GetPanePID returns the PID of the foreground process in the tmux pane.
// The DoesSessionExist guard is omitted here: TmuxSession.GetPanePID already uses
// the CM fast path (no subprocess) and falls back to display-message which returns
// an error if the session is gone. Avoiding a separate list-sessions call per instance
// keeps this cheap for HistoryLinker.ScanAll, which calls this sequentially (not
// fanned out) per session anyway -- and the display-message subprocess fallback is
// itself gated (session/tmux's exec gate), so there's no need for a second guard
// here even if that ever changes.
func (t Terminal) GetPanePID() (int32, error) {
	return t.host.Manager().GetPanePID()
}
