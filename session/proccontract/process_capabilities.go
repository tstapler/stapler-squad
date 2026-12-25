package proccontract

import (
	"context"

	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Backend behaviour splits in two:
//   - Anything that decides what the launched program sees (WireLaunch,
//     AppendLaunchEnv) is a required ProcessManager method, so a new backend
//     cannot compile without choosing.
//   - Optional, backend-specific behaviour is a capability below. Instance asks for
//     one via CapabilityOf and degrades when absent; it never names a concrete backend.

// CapabilityOf returns pm as capability T when its backend provides it.
func CapabilityOf[T any](pm ProcessManager) (T, bool) {
	c, ok := pm.(T)
	return c, ok
}

// ExitStatusReporter reports that the wrapped program exited while the session
// object lives on (tmux remain-on-exit).
type ExitStatusReporter interface {
	PaneExitStatus() (code int, signal string, dead bool)
}

// OrphanProber checks the cached pane PID, catching a program that died without
// the session noticing.
type OrphanProber interface {
	PanePIDStillAlive() bool
}

// PriorityCapturer routes pane reads through the resync exec-gate fast lane.
type PriorityCapturer interface {
	CapturePaneContentPriority() (string, error)
	CapturePaneContentRawPriority(ctx context.Context) (string, error)
	RefreshClientPriority(ctx context.Context) error
	GetPaneDimensionsPriority(ctx context.Context) (width, height int, err error)
}

// ContextCapturer captures pane content with a cancellable subprocess.
type ContextCapturer interface {
	CapturePaneContentContext(ctx context.Context) (string, error)
}

// RedrawCapturer captures a first paint that restores terminal state, not just cells: the byte
// stream makes a fresh client show the pane with its input/mouse modes, title, alt screen, scroll
// region and cursor intact. Backends without it (tmux) leave Instance on its text-capture paint.
type RedrawCapturer interface {
	CapturePaneRedraw(ctx context.Context) (data string, altScreen, ok bool, err error)
}

// PaneActivityHinter lets a backend tell its supervising daemon how latency-sensitive the pane
// is (tymuxd's SetPaneActivity). Backends without it (tmux) simply never get hints.
type PaneActivityHinter interface {
	SetPaneActivity(ctx context.Context, activity qos.Activity) error
}

// InStreamResyncer repairs every raw-output subscriber's stream by sequence number: a capture is
// spliced into the stream as a redraw followed by exactly the output after it. Only backends
// whose output carries sequence numbers (tymux, against a daemon that reports them) have it.
type InStreamResyncer interface {
	SupportsInStreamResync() bool
	ResyncInStream(ctx context.Context) error
}

// DaemonReadiness confirms a backend's supervised daemon is reachable (tymuxd). Instance asks
// before a backend migration tears down the old session, so an unreachable daemon cannot make
// termination unconfirmable.
type DaemonReadiness interface {
	EnsureDaemonReady() error
}

// ClosedReporter reports that the backend's session handle was closed, so it
// cannot be reused even if the backend still answers that a session is alive.
type ClosedReporter interface {
	Closed() bool
}

// LivePaneProber asks, uncached, whether the session's program is still running.
type LivePaneProber interface {
	PaneStillRunning() bool
}

// AltScreenQuerier asks the backend whether the pane shows its alternate screen.
type AltScreenQuerier interface {
	IsAlternateScreenActive() (bool, error)
}

// CachedScreenCapturer marks backends whose CapturePaneContent is TTL-cached,
// so polling it every tick costs no extra subprocess.
type CachedScreenCapturer interface {
	CapturesAreCached()
}

// DaemonSessionIDReporter exposes the daemon-side session id a backend owns, so
// it can be persisted and adopted again after a restart (tymux only).
type DaemonSessionIDReporter interface {
	DaemonSessionID() string
}

// StoredSessionProber answers "is the record's persisted daemon session live"
// for a view that was never started in this process (a liveness shadow), where
// HasSession is false by construction.
type StoredSessionProber interface {
	StoredSessionLive() bool
}

// AdoptedSessionReleaser lets a failed Start release a session it adopted (one that ran before
// the attempt) instead of killing it. False means nothing was adopted.
type AdoptedSessionReleaser interface {
	ReleaseAdoptedSession() bool
}

// SessionLabeler follows an Instance rename: tymux identifies a record by its label.
type SessionLabeler interface {
	SetSessionLabel(label string)
}

// PaneCwdReporter reports the pane's live working directory (not a cached start dir).
type PaneCwdReporter interface {
	PaneCurrentPath() (string, error)
}

// RemoteSessionEnsurer re-confirms a remote session is up instead of Start,
// which validates paths locally.
type RemoteSessionEnsurer interface {
	EnsureRemoteSession(ctx context.Context, path string) error
}

// TmuxSessionAccessor exposes the tmux session object for the few callers that need it.
type TmuxSessionAccessor interface {
	TmuxSession() *tmux.TmuxSession
	SetTmuxSession(*tmux.TmuxSession)
}
