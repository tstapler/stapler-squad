package procbackend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// tymuxColdStartTimeout bounds how long TymuxBackend.Start/RestoreWithWorkDir
// wait on tymux.EnsureDaemonRunning before giving up. 15s sits comfortably
// above session/tymux/supervise.go's ~9.1s worst-case spawn-and-retry budget
// (daemonStartAttempts/daemonStartBackoffStart/daemonStartBackoffMax), so a
// healthy cold start always completes inside the deadline while a genuinely
// wedged daemon fails this specific call (and therefore this session's async
// creation) at a bounded ~15s instead of hanging the async goroutine
// forever. See ADR-004 for why this lives here and not in NewProcessManager.
const tymuxColdStartTimeout = 15 * time.Second

// ensureDaemonRunningFn is the injection seam for tymux.EnsureDaemonRunning,
// mirroring session/tymux/supervise.go's own checkDaemonHealthyFn-style
// package-level function-var injection: tests substitute a deterministic
// fake here instead of spawning a real tymuxd subprocess.
var ensureDaemonRunningFn = tymux.EnsureDaemonRunning

// TymuxBackend implements ProcessManager by delegating to a tymux.TymuxManager.
// It is the tymux-backed alternative to TmuxBackend, mirroring TmuxBackend's exact
// one-line-forward shape. Selected per session via ProcessManagerOptions.Backend, or
// process-wide via RegisterBackendProvider(BackendTymux) — see backend_factory.go.
type TymuxBackend struct {
	mgr tymux.TymuxManager
}

// NewTymuxBackend creates a TymuxBackend wrapping the given TymuxManager.
func NewTymuxBackend(mgr tymux.TymuxManager) *TymuxBackend {
	return &TymuxBackend{mgr: mgr}
}

// TymuxManager returns the underlying TymuxManager, e.g. for tymux-specific
// reconciliation paths that need it directly.
func (b *TymuxBackend) TymuxManager() tymux.TymuxManager { return b.mgr }

// WireLaunch records the program tymuxd must spawn; without it tymuxd runs a bare $SHELL (BUG-113).
func (b *TymuxBackend) WireLaunch(spec proccontract.LaunchSpec) {
	b.mgr.SetCommand(spec.Command)
	b.mgr.AppendEnv(spec.SessionEnv...)
}

// AppendLaunchEnv forwards KEY=VALUE env to tymuxd's CreateSessionRequest.Env.
// tymuxd persists it in plaintext session records, so never pass secrets.
func (b *TymuxBackend) AppendLaunchEnv(env ...string) { b.mgr.AppendEnv(env...) }

// --- Lifecycle ---

// EnsureDaemonReady calls tymux.EnsureDaemonRunning under tymuxColdStartTimeout,
// shared by Start and RestoreWithWorkDir (both need the identical
// daemon-check-before-delegate contract; see Start's doc comment for why it
// lives here and not in NewProcessManager). Wrapped in its own span/metric
// (BUG-108) so a slow Start/RestoreWithWorkDir can be attributed to daemon
// cold-start specifically, distinct from mgr.Start's own steady-state work.
func (b *TymuxBackend) EnsureDaemonReady() error {
	ctx, cancel := context.WithTimeout(context.Background(), tymuxColdStartTimeout)
	defer cancel()
	return withBackendOperationSpan(ctx, backendLabelTymux, "session.backend.tymux_daemon_ready", func() error {
		if _, err := ensureDaemonRunningFn(ctx, tymux.ResolveDaemonConfig()); err != nil {
			return fmt.Errorf("tymux backend requested but daemon unavailable: %w", err)
		}
		return nil
	})
}

// Start calls tymux.EnsureDaemonRunning before delegating to the wrapped
// TymuxManager's Start, so a per-session BackendTymux override set at
// runtime (SetTymuxSessionOverride, no process restart) actually starts
// tymuxd on this session's first async start if it isn't already running
// (Story 2.1.3). This method is only ever reached from inside the async
// goroutine session_service.go's CreateSession already uses to absorb
// "starting tmux/the process" for every backend (ADR-004) — never on the
// synchronous CreateSession RPC path — so the bounded wait here does not
// regress RPC latency.
func (b *TymuxBackend) Start(dir string) error {
	return withBackendOperationSpan(context.Background(), backendLabelTymux, "session.backend.start", func() error {
		if err := b.EnsureDaemonReady(); err != nil {
			return fmt.Errorf("start: %w", err)
		}
		return b.mgr.Start(dir)
	})
}

// RestoreWithWorkDir mirrors Start's daemon-check-before-delegate contract
// for the restore path.
func (b *TymuxBackend) RestoreWithWorkDir(w string) error {
	return withBackendOperationSpan(context.Background(), backendLabelTymux, "session.backend.restore", func() error {
		if err := b.EnsureDaemonReady(); err != nil {
			return fmt.Errorf("restore: %w", err)
		}
		return b.mgr.RestoreWithWorkDir(w)
	})
}

// AdoptForViewing never starts the daemon or restores a missing session.
func (b *TymuxBackend) AdoptForViewing(ctx context.Context) error {
	p, ok := b.mgr.(interface{ AdoptForViewing(context.Context) error })
	if !ok {
		return fmt.Errorf("tymux manager cannot adopt a retained pane")
	}
	return p.AdoptForViewing(ctx)
}

func (b *TymuxBackend) Close() error  { return b.mgr.Close() }
func (b *TymuxBackend) IsAlive() bool { return b.mgr.IsAlive() }

// HasLiveSessionNoCache is just IsAlive(): tymux's IsAlive() already does a
// live CapturePane RPC on every call (session/tymux/session.go), falling
// back to a cached flag only when tymuxd itself is unreachable — there is
// no separate cached fast path to bypass the way tmux's DoesSessionExist()
// has one.
func (b *TymuxBackend) HasLiveSessionNoCache() bool { return b.mgr.IsAlive() }

func (b *TymuxBackend) HasSession() bool { return b.mgr.HasSession() }

// DaemonSessionID implements DaemonSessionIDReporter.
func (b *TymuxBackend) DaemonSessionID() string { return b.mgr.PersistedSessionID() }

// StoredSessionLive implements StoredSessionProber when the manager can probe by id.
func (b *TymuxBackend) StoredSessionLive() bool {
	p, ok := b.mgr.(proccontract.StoredSessionProber)
	return ok && p.StoredSessionLive()
}

// ReleaseAdoptedSession implements AdoptedSessionReleaser when the manager can.
func (b *TymuxBackend) ReleaseAdoptedSession() bool {
	r, ok := b.mgr.(proccontract.AdoptedSessionReleaser)
	return ok && r.ReleaseAdoptedSession()
}

// SetSessionLabel implements SessionLabeler.
func (b *TymuxBackend) SetSessionLabel(label string) { b.mgr.SetSessionLabel(label) }

// GetSessionIdentifier implements ProcessManager by delegating to the underlying
// TymuxManager's own identifier.
func (b *TymuxBackend) GetSessionIdentifier() string { return b.mgr.GetSessionIdentifier() }

// GetCurrentWorkingDirectory returns the current working directory of the pane.
func (b *TymuxBackend) GetCurrentWorkingDirectory() (string, error) {
	return b.mgr.GetCurrentWorkingDirectory()
}

// --- Terminal I/O ---

func (b *TymuxBackend) GetPTY() (*os.File, error) { return b.mgr.GetPTY() }
func (b *TymuxBackend) SendKeys(keys string) (int, error) {
	return timeBackendOp(tymuxIOOps.sendKeys.with(b.mgr), func() (int, error) { return b.mgr.SendKeys(keys) })
}
func (b *TymuxBackend) TapEnter() error                    { return b.mgr.TapEnter() }
func (b *TymuxBackend) SendPromptWithEnter(p string) error { return b.mgr.SendPromptWithEnter(p) }
func (b *TymuxBackend) SendInputViaControlMode(ctx context.Context, data []byte) error {
	return timeBackendOpErrCtx(ctx, tymuxIOOps.writeStdin.with(b.mgr), func() error { return b.mgr.SendInputViaControlMode(ctx, data) })
}

// --- Terminal state ---

func (b *TymuxBackend) CapturePaneContent() (string, error) {
	return timeBackendOp(tymuxIOOps.capturePane.with(b.mgr), b.mgr.CapturePaneContent)
}
func (b *TymuxBackend) CapturePaneContentRaw() (string, error) {
	return timeBackendOp(tymuxIOOps.capturePane.with(b.mgr), b.mgr.CapturePaneContentRaw)
}
func (b *TymuxBackend) CapturePaneContentWithOptions(start, end string) (string, error) {
	return timeBackendOp(tymuxIOOps.capturePane.with(b.mgr), func() (string, error) {
		return b.mgr.CapturePaneContentWithOptions(start, end)
	})
}

// SetPaneActivity makes TymuxBackend a PaneActivityHinter. It no-ops when the manager cannot send
// the hint (older daemon or client), so callers never branch on backend or version.
func (b *TymuxBackend) SetPaneActivity(ctx context.Context, activity qos.Activity) error {
	h, ok := b.mgr.(proccontract.PaneActivityHinter)
	if !ok {
		return nil
	}
	return h.SetPaneActivity(ctx, activity)
}

// CapturePaneRedraw makes TymuxBackend a RedrawCapturer: the daemon's emulator holds the pane's
// real terminal state, which a text capture would drop. Timed with the other capture_pane calls.
func (b *TymuxBackend) CapturePaneRedraw(ctx context.Context) (data string, altScreen, ok bool, err error) {
	type redraw struct {
		data          string
		altScreen, ok bool
	}
	r, err := timeBackendOpCtx(ctx, tymuxIOOps.capturePane.with(b.mgr), func() (redraw, error) {
		data, altScreen, ok, err := b.mgr.CapturePaneRedraw(ctx)
		return redraw{data, altScreen, ok}, err
	})
	return r.data, r.altScreen, r.ok, err
}

// SupportsInStreamResync and ResyncInStream make TymuxBackend an InStreamResyncer when its
// session manager can splice by sequence number (the real session; test fakes cannot).
func (b *TymuxBackend) SupportsInStreamResync() bool {
	r, ok := b.mgr.(proccontract.InStreamResyncer)
	return ok && r.SupportsInStreamResync()
}

func (b *TymuxBackend) ResyncInStream(ctx context.Context) error {
	r, ok := b.mgr.(proccontract.InStreamResyncer)
	if !ok {
		return errors.New("tymux backend: session manager cannot resync in-stream")
	}
	return timeBackendOpErr(tymuxIOOps.capturePane, func() error { return r.ResyncInStream(ctx) })
}

func (b *TymuxBackend) CaptureViewport(lines int) (string, error) {
	return timeBackendOp(tymuxIOOps.capturePane.with(b.mgr), func() (string, error) { return b.mgr.CaptureViewport(lines) })
}
func (b *TymuxBackend) GetCursorPosition() (x, y int, err error) {
	return b.mgr.GetCursorPosition()
}
func (b *TymuxBackend) GetPaneDimensions() (width, height int, err error) {
	return b.mgr.GetPaneDimensions()
}
func (b *TymuxBackend) SetWindowSize(cols, rows int) error {
	return timeBackendOpErr(tymuxIOOps.resize.with(b.mgr), func() error { return b.mgr.SetWindowSize(cols, rows) })
}
func (b *TymuxBackend) SetDetachedSize(w, h int, title string) error {
	return timeBackendOpErr(tymuxIOOps.resize.with(b.mgr), func() error { return b.mgr.SetDetachedSize(w, h, title) })
}
func (b *TymuxBackend) RefreshClient() error { return b.mgr.RefreshClient() }

// --- Process metadata ---

func (b *TymuxBackend) GetPanePID() (int32, error) { return b.mgr.GetPanePID() }

// --- Content helpers ---

func (b *TymuxBackend) HasUpdated() (updated bool, hasPrompt bool, content string) {
	return b.mgr.HasUpdated()
}
func (b *TymuxBackend) FilterBanners(content string) (string, int) {
	return b.mgr.FilterBanners(content)
}
func (b *TymuxBackend) HasMeaningfulContent(content string) bool {
	return b.mgr.HasMeaningfulContent(content)
}

// --- Streaming (control mode) ---

func (b *TymuxBackend) StartControlMode() error { return b.mgr.StartControlMode() }
func (b *TymuxBackend) StopControlMode() error  { return b.mgr.StopControlMode() }
func (b *TymuxBackend) SubscribeToControlModeUpdates() (string, chan []byte) {
	return b.mgr.SubscribeToControlModeUpdates()
}
func (b *TymuxBackend) UnsubscribeFromControlModeUpdates(id string) {
	b.mgr.UnsubscribeFromControlModeUpdates(id)
}

// --- Attach ---

func (b *TymuxBackend) Attach() (chan struct{}, error) {
	var ch chan struct{}
	err := withBackendOperationSpan(context.Background(), backendLabelTymux, "session.backend.attach", func() error {
		var attachErr error
		ch, attachErr = b.mgr.Attach()
		return attachErr
	})
	return ch, err
}

func (b *TymuxBackend) DetachSafely() error { return b.mgr.DetachSafely() }

// --- Exit notifications ---

func (b *TymuxBackend) SetOnExitCallback(fn func(string)) { b.mgr.SetOnExitCallback(fn) }
func (b *TymuxBackend) ResetExitOnce()                    { b.mgr.ResetExitOnce() }

// --- Reconnect / restart observability (Task 2.5.2e, Story 2.5.3) ---
//
// These two are deliberate additions beyond ProcessManager's mirrored method
// set (requirements.md's constraint keeps ProcessManager itself untouched),
// forwarded here so a real caller holding a *TymuxBackend (or the
// tymux.TymuxManager it wraps) can observe reconnect/restart state, not just
// a test asserting on the unexported tymuxGRPCSession concrete type.

// ReconnectState reports whether the standing Attach stream is currently
// reconnecting, which attempt it's on, and what triggered it.
func (b *TymuxBackend) ReconnectState() (reconnecting bool, attempt int, cause string) {
	return b.mgr.ReconnectState()
}

// BackendRestarted reports whether tymuxd was detected to have restarted out
// from under this session (Story 2.5.3's daemon-restart contract) — the
// pane's original process is orphaned, not reattached.
func (b *TymuxBackend) BackendRestarted() (restarted bool, since time.Time) {
	return b.mgr.BackendRestarted()
}

// compile-time check that *TymuxBackend satisfies ProcessManager.
var _ proccontract.ProcessManager = (*TymuxBackend)(nil)
