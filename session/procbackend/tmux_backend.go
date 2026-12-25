package procbackend

import (
	"context"
	"errors"
	"os"

	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// TmuxBackend implements ProcessManager by delegating to tmux.TmuxManager.
// It is the default backend used when process_manager_backend = "tmux" (or empty).
type TmuxBackend struct {
	mgr tmux.TmuxManager
}

// NewTmuxBackend creates a TmuxBackend wrapping the given tmux.TmuxManager.
func NewTmuxBackend(mgr tmux.TmuxManager) *TmuxBackend {
	return &TmuxBackend{mgr: mgr}
}

// TmuxManager returns the underlying tmux.TmuxManager for type assertions in
// reconciliation paths that need tmux-specific operations (e.g. Session(), SetSession()).
func (b *TmuxBackend) TmuxManager() tmux.TmuxManager { return b.mgr }

// WireLaunch builds the tmux session for spec.Program and installs it on the manager.
func (b *TmuxBackend) WireLaunch(spec proccontract.LaunchSpec) {
	var opts []tmux.TmuxSessionOption
	if mgr, ok := b.mgr.(*TmuxProcessManager); ok {
		// Kills a leftover pane process before a restart so it can't race the new one.
		opts = append(opts, tmux.WithOrphanProcessGuard(mgr.CachedPanePIDStillAlive, mgr.TerminateCachedPanePID))
	}
	b.mgr.SetSession(spec.NewTmuxSession(opts...))
}

// Closed reports whether the current tmux handle was closed.
func (b *TmuxBackend) Closed() bool {
	s := b.mgr.Session()
	return s != nil && s.Closed()
}

// PaneStillRunning reports whether tmux still has a live pane for the current handle.
func (b *TmuxBackend) PaneStillRunning() bool {
	s := b.mgr.Session()
	return s != nil && s.PaneStillRunning()
}

// AppendLaunchEnv adds env to the tmux session's launch environment.
func (b *TmuxBackend) AppendLaunchEnv(env ...string) {
	if s := b.mgr.Session(); s != nil {
		s.ExtraEnv = append(s.ExtraEnv, env...)
	}
}

// --- Capabilities (see process_capabilities.go) ---

var (
	_ proccontract.ClosedReporter       = (*TmuxBackend)(nil)
	_ proccontract.LivePaneProber       = (*TmuxBackend)(nil)
	_ proccontract.ExitStatusReporter   = (*TmuxBackend)(nil)
	_ proccontract.OrphanProber         = (*TmuxBackend)(nil)
	_ proccontract.PriorityCapturer     = (*TmuxBackend)(nil)
	_ proccontract.ContextCapturer      = (*TmuxBackend)(nil)
	_ proccontract.AltScreenQuerier     = (*TmuxBackend)(nil)
	_ proccontract.CachedScreenCapturer = (*TmuxBackend)(nil)
	_ proccontract.PaneCwdReporter      = (*TmuxBackend)(nil)
	_ proccontract.RemoteSessionEnsurer = (*TmuxBackend)(nil)
	_ proccontract.TmuxSessionAccessor  = (*TmuxBackend)(nil)
)

var errNoTmuxProcessManager = errors.New("session: backend has no tmux process manager")

func (b *TmuxBackend) PaneExitStatus() (code int, signal string, dead bool) {
	if b.mgr == nil {
		return 0, "", false
	}
	return b.mgr.PaneExitStatus()
}

func (b *TmuxBackend) PanePIDStillAlive() bool {
	mgr, ok := b.mgr.(*TmuxProcessManager)
	return ok && mgr.CachedPanePIDStillAlive()
}

func (b *TmuxBackend) CapturePaneContentPriority() (string, error) {
	return b.mgr.CapturePaneContentPriority()
}

func (b *TmuxBackend) CapturePaneContentRawPriority(ctx context.Context) (string, error) {
	return b.mgr.CapturePaneContentRawPriority(ctx)
}

func (b *TmuxBackend) RefreshClientPriority(ctx context.Context) error {
	return b.mgr.RefreshClientPriority(ctx)
}

func (b *TmuxBackend) GetPaneDimensionsPriority(ctx context.Context) (width, height int, err error) {
	return b.mgr.GetPaneDimensionsPriority(ctx)
}

func (b *TmuxBackend) CapturePaneContentContext(ctx context.Context) (string, error) {
	mgr, ok := b.mgr.(*TmuxProcessManager)
	if !ok {
		return "", errNoTmuxProcessManager
	}
	return mgr.CapturePaneContentContext(ctx)
}

func (b *TmuxBackend) IsAlternateScreenActive() (bool, error) {
	mgr, ok := b.mgr.(*TmuxProcessManager)
	if !ok {
		return false, errNoTmuxProcessManager
	}
	return mgr.IsAlternateScreenActive()
}

func (*TmuxBackend) CapturesAreCached() {}

func (b *TmuxBackend) PaneCurrentPath() (string, error) {
	s := b.mgr.Session()
	if s == nil {
		return "", nil
	}
	return s.GetPaneCurrentPath()
}

func (b *TmuxBackend) EnsureRemoteSession(ctx context.Context, path string) error {
	s := b.mgr.Session()
	if s == nil {
		return errors.New("remote tmux session was not initialized")
	}
	return s.EnsureRemoteSession(ctx, path)
}

func (b *TmuxBackend) TmuxSession() *tmux.TmuxSession { return b.mgr.Session() }

func (b *TmuxBackend) SetTmuxSession(s *tmux.TmuxSession) { b.mgr.SetSession(s) }

// GetSessionIdentifier implements ProcessManager by delegating to GetTmuxSessionName.
// This is the name-mapping method: backend-agnostic callers use GetSessionIdentifier,
// but the value is identical to what GetTmuxSessionName returns for the tmux backend.
func (b *TmuxBackend) GetSessionIdentifier() string { return b.mgr.GetTmuxSessionName() }

// GetCurrentWorkingDirectory returns the current working directory of the pane.
// Delegates to the underlying Session().GetPaneCurrentPath() via type assertion.
func (b *TmuxBackend) GetCurrentWorkingDirectory() (string, error) {
	tb, ok := b.mgr.(*TmuxProcessManager)
	if !ok {
		// For mock/test implementations that don't have a real TmuxSession
		return "", nil
	}
	sess := tb.Session()
	if sess == nil {
		return "", nil
	}
	return sess.GetPaneCurrentPath()
}

// --- Lifecycle ---

func (b *TmuxBackend) Start(dir string) error {
	return withBackendOperationSpan(context.Background(), backendLabelTmux, "session.backend.start", func() error {
		return b.mgr.Start(dir)
	})
}

func (b *TmuxBackend) RestoreWithWorkDir(w string) error {
	return withBackendOperationSpan(context.Background(), backendLabelTmux, "session.backend.restore", func() error {
		return b.mgr.RestoreWithWorkDir(w)
	})
}

func (b *TmuxBackend) Close() error                { return b.mgr.Close() }
func (b *TmuxBackend) IsAlive() bool               { return b.mgr.IsAlive() }
func (b *TmuxBackend) HasLiveSessionNoCache() bool { return b.mgr.DoesSessionExistNoCache() }
func (b *TmuxBackend) HasSession() bool            { return b.mgr.HasSession() }

// --- Terminal I/O ---

func (b *TmuxBackend) GetPTY() (*os.File, error) { return b.mgr.GetPTY() }
func (b *TmuxBackend) SendKeys(keys string) (int, error) {
	return timeBackendOp(tmuxIOOps.sendKeys.with(b), func() (int, error) { return b.mgr.SendKeys(keys) })
}
func (b *TmuxBackend) TapEnter() error                    { return b.mgr.TapEnter() }
func (b *TmuxBackend) SendPromptWithEnter(p string) error { return b.mgr.SendPromptWithEnter(p) }
func (b *TmuxBackend) SendInputViaControlMode(ctx context.Context, data []byte) error {
	return timeBackendOpErrCtx(ctx, tmuxIOOps.writeStdin.with(b), func() error { return b.mgr.SendInputViaControlMode(ctx, data) })
}

// --- Terminal state ---

func (b *TmuxBackend) CapturePaneContent() (string, error) {
	return timeBackendOp(tmuxIOOps.capturePane.with(b), b.mgr.CapturePaneContent)
}
func (b *TmuxBackend) CapturePaneContentRaw() (string, error) {
	return timeBackendOp(tmuxIOOps.capturePane.with(b), b.mgr.CapturePaneContentRaw)
}
func (b *TmuxBackend) CapturePaneContentWithOptions(start, end string) (string, error) {
	return timeBackendOp(tmuxIOOps.capturePane.with(b), func() (string, error) {
		return b.mgr.CapturePaneContentWithOptions(start, end)
	})
}
func (b *TmuxBackend) CaptureViewport(lines int) (string, error) {
	return timeBackendOp(tmuxIOOps.capturePane.with(b), func() (string, error) { return b.mgr.CaptureViewport(lines) })
}
func (b *TmuxBackend) GetCursorPosition() (x, y int, err error) {
	return b.mgr.GetCursorPosition()
}
func (b *TmuxBackend) GetPaneDimensions() (width, height int, err error) {
	return b.mgr.GetPaneDimensions()
}
func (b *TmuxBackend) SetWindowSize(cols, rows int) error {
	return timeBackendOpErr(tmuxIOOps.resize.with(b), func() error { return b.mgr.SetWindowSize(cols, rows) })
}
func (b *TmuxBackend) SetDetachedSize(w, h int, title string) error {
	return timeBackendOpErr(tmuxIOOps.resize.with(b), func() error { return b.mgr.SetDetachedSize(w, h, title) })
}
func (b *TmuxBackend) RefreshClient() error { return b.mgr.RefreshClient() }

// --- Process metadata ---

func (b *TmuxBackend) GetPanePID() (int32, error) { return b.mgr.GetPanePID() }

// --- Content helpers ---

func (b *TmuxBackend) HasUpdated() (updated bool, hasPrompt bool, content string) {
	return b.mgr.HasUpdated()
}
func (b *TmuxBackend) FilterBanners(content string) (string, int) {
	return b.mgr.FilterBanners(content)
}
func (b *TmuxBackend) HasMeaningfulContent(content string) bool {
	return b.mgr.HasMeaningfulContent(content)
}

// --- Streaming (control mode) ---

func (b *TmuxBackend) StartControlMode() error { return b.mgr.StartControlMode() }
func (b *TmuxBackend) StopControlMode() error  { return b.mgr.StopControlMode() }
func (b *TmuxBackend) SubscribeToControlModeUpdates() (string, chan []byte) {
	return b.mgr.SubscribeToControlModeUpdates()
}
func (b *TmuxBackend) UnsubscribeFromControlModeUpdates(id string) {
	b.mgr.UnsubscribeFromControlModeUpdates(id)
}

// --- Attach ---

func (b *TmuxBackend) Attach() (chan struct{}, error) {
	var ch chan struct{}
	err := withBackendOperationSpan(context.Background(), backendLabelTmux, "session.backend.attach", func() error {
		var attachErr error
		ch, attachErr = b.mgr.Attach()
		return attachErr
	})
	return ch, err
}

func (b *TmuxBackend) DetachSafely() error { return b.mgr.DetachSafely() }

// --- Exit notifications ---

func (b *TmuxBackend) SetOnExitCallback(fn func(string)) { b.mgr.SetOnExitCallback(fn) }
func (b *TmuxBackend) ResetExitOnce()                    { b.mgr.ResetExitOnce() }

// compile-time check that *TmuxBackend satisfies ProcessManager.
var _ proccontract.ProcessManager = (*TmuxBackend)(nil)
