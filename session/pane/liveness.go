package pane

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// HasUpdated reports whether terminal content has changed since the last check.
// Returns (updated, hasPrompt) and side-effects terminal timestamps on change.
func (t Terminal) HasUpdated() (updated bool, hasPrompt bool) {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return false, false
	}

	// Check if the tmux session is still alive
	if !t.TmuxAlive() {
		return false, false
	}

	var content string
	updated, hasPrompt, content = t.host.Manager().HasUpdated()

	// Update timestamps when content has actually changed.
	// HasUpdated returns the already-captured content, so no second CapturePaneContent call needed.
	if updated && content != "" {
		t.host.RecordOutput(content)
	}

	return updated, hasPrompt
}

// TapEnter sends an enter key press to the tmux session if AutoYes is enabled.
func (t Terminal) TapEnter() {
	if !t.host.Started() || !t.host.AutoYes() {
		return
	}
	if err := t.host.Manager().TapEnter(); err != nil {
		log.Error("error tapping enter", "err", err)
	}
}

// Attach attaches to the tmux session and returns a done channel.
func (t Terminal) Attach() (chan struct{}, error) {
	if !t.host.Started() {
		return nil, fmt.Errorf("cannot attach instance that has not been started")
	}
	return t.host.Manager().Attach()
}

// SetPreviewSize sets the detached terminal dimensions for preview rendering.
func (t Terminal) SetPreviewSize(width, height int) error {
	if !t.host.Started() || t.host.Gate() == domain.Paused {
		return fmt.Errorf("cannot set preview size for instance that has not been started or " +
			"is paused")
	}
	return t.host.Manager().SetDetachedSize(width, height, t.host.Title())
}

// TmuxSessionExists reports whether the underlying tmux session is currently alive.
// Used at startup to reconcile stale Stopped status against live tmux sessions.
func (t Terminal) TmuxSessionExists() bool {
	return t.host.Manager().IsAlive()
}

// TmuxAlive returns true if the tmux session is alive. This is a sanity check before attaching.
// TmuxAlive intentionally does not special-case Hibernated or Crashed here (unlike
// Paused/Stopped): both rely on their tmux session having actually been killed
// (Hibernate()/MarkCrashed) to make !HasSession() true. If that kill ever
// fails, TmuxAlive() can still report true for either status -- ReviewQueuePoller's
// reconcileSessions Hibernated-but-alive and Crashed-but-alive cases exist as the
// safety net for exactly that scenario.
func (t Terminal) TmuxAlive() bool {
	if status := t.host.Gate(); status == domain.Paused || status == domain.Stopped || !t.host.Started() || !t.host.Manager().HasSession() {
		return false
	}
	return t.host.Manager().IsAlive()
}

// IsBackendProcessAlive is the canonical, direct-to-OS/tmux liveness-truth
// check for this instance — no Status/started gating (unlike TmuxAlive()), no
// cached flag, no reliance on a pointer/map merely being non-nil. It is the
// single primitive initTmuxSession (session/instance), RestoreWithWorkDir's orphan guard
// (session/tmux, via CachedPanePIDStillAlive), and
// SessionService.findConfirmedLiveInstance all bottom out in — three
// independent liveness bugs (#791, #799, and the backlog-layer one this
// comment was added for) each shipped their own incomplete proxy before this
// existed.
//
// Checks two signals because either alone has a false negative:
// HasLiveSessionNoCache() (fresh backend round trip) misses a process that
// outlived a killed/restarted tmux server; CachedPanePIDStillAlive() (OS PID +
// creation-time, tmux backend only) catches that case but is only meaningful
// once a pane PID has actually been cached.
func (t Terminal) IsBackendProcessAlive() bool {
	if !t.host.Manager().HasSession() {
		return false
	}
	if t.host.Manager().HasLiveSessionNoCache() {
		return true
	}
	if p, ok := proccontract.CapabilityOf[proccontract.OrphanProber](t.host.WiredManager()); ok {
		return p.PanePIDStillAlive()
	}
	return false
}

// HasLivePaneNoCache is a fresh backend round trip for pane liveness (no cached flag),
// for the driver's stall check, which stays outside this package.
func (t Terminal) HasLivePaneNoCache() bool { return t.host.Manager().HasLiveSessionNoCache() }

// IsLiveOrStoredSessionLive is IsBackendProcessAlive plus, for a view with no
// pane (a liveness shadow or a not-yet-restored record), the record's persisted
// daemon session. Only for "is some session still running" lookups: stream
// paths must keep using IsBackendProcessAlive, since a true answer there means
// a pane is attached and skips RestoreProcess.
func (t Terminal) IsLiveOrStoredSessionLive() bool {
	if t.IsBackendProcessAlive() {
		return true
	}
	if t.host.Manager().HasSession() {
		return false
	}
	if p, ok := proccontract.CapabilityOf[proccontract.StoredSessionProber](t.host.Manager()); ok {
		return p.StoredSessionLive()
	}
	return false
}

// GetCurrentWorkingDirectory returns the actual runtime working directory of
// the instance's live pane/process (via pane or process introspection) — as
// opposed to GetPath()/GetEffectiveRootDir(), which report the persisted
// repo-root/worktree path and can diverge from where the process is really
// running. Used by worktree-deletion safety checks that must know whether
// some OTHER session's real cwd sits inside a worktree about to be removed.
func (t Terminal) GetCurrentWorkingDirectory() (string, error) {
	return t.host.Manager().GetCurrentWorkingDirectory()
}

// PrepareRetainedTerminalView adopts an existing pane for inactive-session viewing.
// handled distinguishes this read-only path from normal active-session restoration.
func (t Terminal) PrepareRetainedTerminalView(ctx context.Context) (handled bool, err error) {
	snap := t.host.Snapshot()
	if snap.ArchivedAt == nil && (snap.Status == domain.Active || snap.Status == domain.Creating || snap.Status == domain.Restoring) {
		return false, nil
	}
	p, ok := t.host.Manager().(interface{ AdoptForViewing(context.Context) error })
	if !ok {
		if snap.ArchivedAt != nil {
			return true, nil // An archived view must never enter the mutating restore path.
		}
		return false, nil
	}
	return true, p.AdoptForViewing(ctx)
}

// terminalScreenReady separates retained-screen reads from process/input readiness.
func (t Terminal) terminalScreenReady() bool {
	if t.host.Gate() == domain.Paused {
		return false
	}
	if t.host.Started() {
		return true
	}
	_, retained := t.host.Manager().(interface{ AdoptForViewing(context.Context) error })
	return retained && t.host.Manager().HasSession()
}

// PaneProcessDead reports whether tmux is alive but the wrapped program has
// exited. remain-on-exit leaves a dead-pane placeholder after the program is
// killed or crashes rather than tearing the session down, so TmuxAlive()
// alone can't detect that failure mode. False for non-tmux backends.
func (t Terminal) PaneProcessDead() bool {
	// code/signal aren't errors -- PaneProcessDead only needs liveness.
	dead, _, _ := t.PaneExitInfo()
	return dead
}

// PaneExitInfo reports whether the wrapped program's pane has exited
// (PaneProcessDead), along with its exit code and signal (empty string if
// none) when available, to distinguish a normal completion (exit code 0, no
// signal) from a genuine crash. code/signal are zero-valued when dead is
// false.
func (t Terminal) PaneExitInfo() (dead bool, code int, signal string) {
	if !t.TmuxAlive() {
		return false, 0, ""
	}
	return t.PaneExitInfoIgnoringStatus()
}

// PaneExitInfoIgnoringStatus is PaneExitInfo's tmux-backend lookup without
// the TmuxAlive() gate (which itself refuses to answer for Status ==
// Stopped/Paused). ReviewQueuePoller.reconcileSessions' Stopped-but-alive
// revival path needs exactly this: it runs BECAUSE Status is Stopped, to
// decide whether "alive" here means a real live process or just a
// remain-on-exit dead-pane placeholder tmux never tore down (see
// PaneProcessDead's doc comment) -- PaneExitInfo's own gate would report
// "not dead" unconditionally in that exact state, defeating the check.
func (t Terminal) PaneExitInfoIgnoringStatus() (dead bool, code int, signal string) {
	if !t.host.Started() || !t.host.Manager().HasSession() || !t.host.Manager().IsAlive() {
		return false, 0, ""
	}
	r, ok := proccontract.CapabilityOf[proccontract.ExitStatusReporter](t.host.Manager())
	if !ok {
		return false, 0, ""
	}
	code, signal, dead = r.PaneExitStatus()
	return dead, code, signal
}

// GetTmuxSession returns the underlying tmux session for direct access.
// Returns nil if the session hasn't been started yet or if the backend is not tmux.
func (t Terminal) GetTmuxSession() *tmux.TmuxSession {
	if a, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](t.host.Manager()); ok {
		return a.TmuxSession()
	}
	return nil
}
