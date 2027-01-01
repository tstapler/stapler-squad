package instance

// instance_controller.go contains claudectl.ClaudeController lifecycle methods and
// rate limit delegation for Instance. The programExtension contract and its
// runtime registry live in instance_program_extension.go.

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/analytics"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/detection/ratelimit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// StartController creates and starts a claudectl.ClaudeController for this instance,
// UNLESS a programExtension (currently: a pi-support-enabled pi session) is
// supported, in which case it starts that extension instead (Epic 5.2) — pi
// has no PTY output for claudectl.ClaudeController's regex-based detector to scrape,
// so the two are mutually exclusive per instance, not layered.
// The controller enables automated idle detection and queue management.
func (i *Instance) StartController() error {
	for _, ext := range i.controllerExtensions() {
		if ext.Supported(i) {
			return ext.StartController(i)
		}
	}

	// The controller reads a local PTY; a remote session streams through its remote PTY factory and
	// has none, so starting one only fails with "PTY not initialized".
	if i.executionTarget().IsRemote() {
		log.Debug("remote session has no local PTY, skipping controller", "session", i.Title)
		return nil
	}

	// Check preconditions under lock
	i.mu().Lock()

	// Only start if we have a status manager
	if i.controllerManager.GetStatusManager() == nil {
		i.mu().Unlock()
		log.Debug("no status manager set for instance, skipping controller", "session", i.Title)
		return nil
	}

	// Don't create controller if instance isn't started
	if !i.started().Load() {
		i.mu().Unlock()
		log.Debug("instance not started yet, skipping controller", "session", i.Title)
		return nil
	}

	// Don't recreate if already exists
	if i.controllerManager.HasController() {
		i.mu().Unlock()
		log.Debug("controller already exists for instance", "session", i.Title)
		return nil
	}

	// Release lock before creating/starting controller
	// This prevents deadlock when Start() calls GetPTYReader() which acquires read lock
	i.mu().Unlock()

	// Bail out if the instance was destroyed before we got here. This closes the
	// same TOCTOU window the driver slot's destroyed mark closes for StartSessionDriver
	// (see the doc comment on mu in driverrun.State): CreateSession's async
	// init goroutine can call StartController well after the RPC returned, racing
	// a fast-following DeleteSession's Destroy(). Destroy() sets i.destroyed
	// before calling StopController, so if it's already set here Destroy() either
	// already ran StopController (finding nothing to stop) or is about to — either
	// way this instance is being torn down and must not register a new controller.
	if i.destroyed.Load() {
		log.Debug("instance destroyed, refusing to start controller", "session", i.Title)
		return nil
	}

	// Create new controller (no lock needed - claudectl.NewClaudeController doesn't access mutex-protected fields)
	controller, err := claudectl.NewClaudeController(i)
	if err != nil {
		return fmt.Errorf("failed to create controller: %w", err)
	}

	// Wire PTY-EOF callback: when the ResponseStream detects PTY exit without an
	// explicit Stop(), transition the instance to Stopped and notify listeners.
	// If the exit tail contains a stale --resume error, auto-recover by clearing
	// the UUID and restarting fresh (no --resume on the next attempt).
	// Route through the actor mailbox to prevent TOCTOU races on i.Status.
	controller.SetOnEOFCallback(func() {
		log.Info("pty eof received from response stream", "session", i.Title)
		exitContent := controller.GetExitContent()
		if _, running := i.runningTmux(); running {
			go i.reattachDetachedPTY(controller, exitContent)
			return
		}
		i.handlePTYExit(exitContent)
	})

	// Wire status-change listener before Start() so no events are lost.
	i.wireStatusChangeCallback(controller)

	// Start the controller - this initializes all components and begins background operations
	// Single call replaces the old Initialize() + Start() pattern
	if err := controller.Start(context.Background()); err != nil {
		return fmt.Errorf("failed to start controller: %w", err)
	}

	// Wire rate limit callbacks BEFORE re-acquiring mu.
	// controller.Start() can launch goroutines that hold ctrl.mu and call back into
	// Instance methods (which acquire stateMutex). wireRateLimitCallbacks acquires
	// ctrl.mu.RLock(). Calling it inside stateMutex would create a lock-order cycle.
	i.wireRateLimitCallbacks(controller)

	// Re-acquire lock to update instance state
	i.mu().Lock()

	// Double-check controller hasn't been set by another goroutine (defensive)
	if i.controllerManager.HasController() {
		i.mu().Unlock()
		log.Debug("controller already exists for instance (race detected)", "session", i.Title)
		return nil
	}

	// Destroy() may have run StopController while controller.Start() (above) was
	// still executing; since nothing was registered yet at that point, StopController
	// no-op'd and the controller we just started would otherwise leak forever with
	// no one left to stop it. Discard it instead of registering.
	if i.destroyed.Load() {
		i.mu().Unlock()
		log.Debug("instance destroyed while controller was starting; stopping newly started controller", "session", i.Title)
		if stopErr := controller.Stop(); stopErr != nil {
			log.Warn("failed to stop discarded controller after concurrent destroy", "session", i.Title, "err", stopErr)
		}
		return nil
	}

	// Register with status manager and store controller
	i.controllerManager.RegisterController(i.Title, controller)
	i.mu().Unlock()

	log.Info("started claudecontroller for instance", "session", i.Title)
	return nil
}

// RegisterLifecycleListener adds a listener that will receive EventStarted,
// EventExited, and EventStopped notifications for this instance.
// The listener is called synchronously on the goroutine that fires the event;
// implementations must return quickly (no long blocking operations).
func (i *Instance) RegisterLifecycleListener(l domain.LifecycleListener) {
	i.lifecycleListenersMu.Lock()
	defer i.lifecycleListenersMu.Unlock()
	i.lifecycleListeners = append(i.lifecycleListeners, l)
}

// hasLifecycleListeners reports whether any listener is currently registered
// for this instance. Used to skip paying for expensive event-only work (e.g.
// UpdateDiffStats' subprocess git-diff call in instanceOnExitCallback/Destroy)
// when nothing is wired to consume it — e.g. deployments where
// SessionSummaryGenerator is nil and no listener was ever registered.
func (i *Instance) hasLifecycleListeners() bool {
	i.lifecycleListenersMu.Lock()
	defer i.lifecycleListenersMu.Unlock()
	return len(i.lifecycleListeners) > 0
}

// LifecycleListenerCount returns how many lifecycle listeners are registered.
func (i *Instance) LifecycleListenerCount() int {
	i.lifecycleListenersMu.Lock()
	defer i.lifecycleListenersMu.Unlock()
	return len(i.lifecycleListeners)
}

// fireLifecycleEvent notifies all registered listeners of a lifecycle event.
func (i *Instance) FireLifecycleEvent(event domain.LifecycleEvent, reason string) {
	switch event {
	case domain.EventStarted:
		i.exitAnnounced.Store(false)
	case domain.EventExited:
		i.exitAnnounced.Store(true)
	}
	for _, l := range i.listenerSnapshot() {
		l.OnLifecycleEvent(event, reason)
	}
}

// announceExit fires EventExited unless the current process's exit was already
// announced: a transport that ends leaves its watcher behind to report it again.
func (i *Instance) announceExit(reason string) {
	if i.exitAnnounced.CompareAndSwap(false, true) {
		i.FireLifecycleEvent(domain.EventExited, reason)
	}
}

// HasRunningController reports whether a claude controller or a program
// extension's status source (pi) is watching this instance.
func (i *Instance) HasRunningController() bool {
	for _, ext := range i.controllerExtensions() {
		if ext.Running() {
			return true
		}
	}
	return i.controllerManager.HasController()
}

// Relaunched reports whether a previously run instance was given a new process in this
// server process (cold restore or resume), so any turn the old process had is gone.
func (i *Instance) Relaunched() bool { return i.relaunchedAt.Load() != 0 }

// RelaunchedAt is when that process was launched; zero if Relaunched is false.
func (i *Instance) RelaunchedAt() time.Time {
	if ns := i.relaunchedAt.Load(); ns != 0 {
		return time.Unix(0, ns)
	}
	return time.Time{}
}

// fireRelaunched tells every domain.RelaunchListener that a new process was
// launched at at for this previously run instance.
func (i *Instance) fireRelaunched(at time.Time) {
	i.exitAnnounced.Store(false)
	i.relaunchedAt.Store(at.UnixNano())
	for _, l := range i.listenerSnapshot() {
		if r, ok := l.(domain.RelaunchListener); ok {
			r.OnRelaunch(at)
		}
	}
}

func (i *Instance) listenerSnapshot() []domain.LifecycleListener {
	i.lifecycleListenersMu.Lock()
	defer i.lifecycleListenersMu.Unlock()
	return append([]domain.LifecycleListener(nil), i.lifecycleListeners...)
}

// FireLifecycleEventForTest is the exported version of fireLifecycleEvent, used
// exclusively in cross-package tests that need to simulate an unexpected exit.
func (i *Instance) FireLifecycleEventForTest(event domain.LifecycleEvent, reason string) {
	i.FireLifecycleEvent(event, reason)
}

// SetControllerForTest wires c as this instance's controller, bypassing
// StartController's normal preconditions (status manager wiring, a live PTY
// subprocess). Exported exclusively for cross-package tests (e.g.
// server/services' steerInstance autonomous-branch error/timeout tests) that
// need a real, pipe-backed *claudectl.ClaudeController (session.NewClaudeController +
// Start against an os.Pipe()-backed claudectl.InstanceContext, mirroring
// TestClaudeController_Start_TagsEscapeAnalyticsWithStableID's approach)
// without spinning up a full session. Mirrors FireLifecycleEventForTest's
// "exported for test" pattern.
func (i *Instance) SetControllerForTest(c *claudectl.ClaudeController) {
	i.controllerManager.SetController(c)
}

// StopController stops and cleans up the claudectl.ClaudeController for this
// instance, or the running programExtension (currently: the PiStatusSource
// for a pi-support-enabled pi session) — see StartController's doc comment.
//
// Routing is gated on actual live registration state (ext.Running()), not on
// re-evaluating ext.Supported() (Bug 2 fix): the pi-support feature flag is
// mutable at runtime (Story 2.1.2's disable-warning dialog), and
// Supported() re-checks it live. If a user disables the flag while a pi
// session's PiStatusSource is still running, re-checking the flag here
// would route to the Claude-controller branch instead and never call
// Stop() on the still-live PiStatusSource — a goroutine/subprocess leak that
// keeps writing the pi session ID. The flag should only gate whether a NEW
// PiStatusSource gets started (StartController); an already-running one must
// always be stoppable regardless of the flag's current value.
func (i *Instance) StopController() {
	for _, ext := range i.controllerExtensions() {
		if ext.Running() {
			ext.StopController(i)
			return
		}
	}

	// HasController is lock-free (atomic.Pointer read) — skip i.mu.Lock()
	// entirely on the common no-controller-to-stop path, mirroring
	// GetController's doc comment above about avoiding needless i.mu
	// contention. Re-checked below once the lock is actually held, since a
	// concurrent StartController could register one between this check and
	// the Lock() call.
	if !i.controllerManager.HasController() {
		return
	}

	i.mu().Lock()
	defer i.mu().Unlock()

	if !i.controllerManager.HasController() {
		return
	}

	i.controllerManager.UnregisterController(i.Title)

	log.Info("stopped claudecontroller for instance", "session", i.Title)
}

// stopControllerLocked stops the claudectl.ClaudeController (or the running
// programExtension, e.g. PiStatusSource for a pi-support-enabled pi
// session — see StartController's doc comment) from within an actor
// command. See StopController's doc comment for why routing is gated on
// ext.Running() (live registration state) rather than ext.Supported()
// (Bug 2 fix).
func stopControllerLocked(s *instanceState) {
	i := s.inst
	for _, ext := range i.controllerExtensions() {
		if ext.Running() {
			ext.StopController(i)
			return
		}
	}
	if !i.controllerManager.HasController() {
		return
	}
	i.controllerManager.UnregisterController(i.Title)
	log.Info("stopped claudecontroller for instance", "session", i.Title)
}

// GetController returns the claudectl.ClaudeController if one exists.
//
// Deliberately does not take i.mu: controllerManager stores the controller in an
// atomic.Pointer specifically so reads never need to serialize with the mutex-guarded
// Register/Unregister paths (StartController/StopController) — see ControllerManager's
// doc comment. Profiling on 2026-09-02 showed StopController's i.mu.Lock() blocking a
// large fraction of concurrent GetController callers (status polling, streaming) even
// though GetController never touched any i.mu-protected field.
func (i *Instance) GetController() *claudectl.ClaudeController {
	return i.controllerManager.GetController()
}

// GetExitContent returns the last terminal bytes captured before the PTY exited.
// Returns nil if the controller is not running or no exit content was recorded.
func (i *Instance) GetExitContent() []byte {
	ctrl := i.GetController()
	if ctrl == nil {
		return nil
	}
	return ctrl.GetExitContent()
}

// GetEscapeParser returns the escape code parser from the session's response stream.
// Returns nil if the controller is not running or has no response stream.
func (i *Instance) GetEscapeParser() *analytics.EscapeCodeParser {
	ctrl := i.GetController()
	if ctrl == nil {
		return nil
	}
	return ctrl.GetEscapeParser()
}

// GetTotalBytesWritten returns the monotonic PTY byte offset from the session's
// circular buffer. This is the same counter used by Stage 1 analytics so Stage
// 2 session_seq values remain stable across WebSocket reconnections.
// Returns 0 if no controller is active or the buffer is unavailable.
func (i *Instance) GetTotalBytesWritten() int64 {
	ctrl := i.GetController()
	if ctrl == nil {
		return 0
	}
	return ctrl.GetTotalBytesWritten()
}

// GetRateLimitState returns the current rate limit detection state.
func (i *Instance) GetRateLimitState() int {
	ctrl := i.GetController()
	if ctrl == nil {
		return 0
	}
	return int(ctrl.GetRateLimitState())
}

// GetRateLimitResetTime returns the time when the rate limit is expected to reset.
// Returns zero time if no controller is active or no reset time is known.
func (i *Instance) GetRateLimitResetTime() time.Time {
	ctrl := i.GetController()
	if ctrl == nil {
		return time.Time{}
	}
	return ctrl.GetRateLimitResetTime()
}

// SetRateLimitEnabled enables or disables rate limit auto-resume.
// The setting is persisted in RateLimitAutoResume so it survives restarts,
// and is applied immediately to the running controller if one exists.
func (i *Instance) SetRateLimitEnabled(enabled bool) {
	i.RateLimitAutoResume = &enabled
	ctrl := i.GetController()
	if ctrl != nil {
		ctrl.SetRateLimitEnabled(enabled)
	}
}

// SetStatusChangeCallback registers fn to be called on every terminal status change
// detected by the claudectl.ClaudeController. Safe to call before or after the controller is
// started; the callback is wired at controller start time via wireStatusChangeCallback.
func (i *Instance) SetStatusChangeCallback(fn func(detection.DetectedStatus, string)) {
	i.onStatusChange.Write(func(f *func(detection.DetectedStatus, string)) {
		*f = fn
	})

	// If a controller is already running, wire immediately.
	i.wireStatusChangeCallback(i.GetController())
}

// wireStatusChangeCallback wires the instance-level status-change callback to the
// claudectl.ClaudeController's fan-out listener set. Called both from SetStatusChangeCallback
// and from StartController before controller.Start().
func (i *Instance) wireStatusChangeCallback(ctrl *claudectl.ClaudeController) {
	if ctrl == nil {
		return
	}
	var fn func(detection.DetectedStatus, string)
	i.onStatusChange.Read(func(f func(detection.DetectedStatus, string)) {
		fn = f
	})
	if fn == nil {
		return
	}
	ctrl.AddStatusChangeListener(fn)
}

// RegisterStatusChangeCallback appends fn to the controller's fan-out listener set.
// Unlike SetStatusChangeCallback, it does not replace existing listeners.
// Safe to call before or after the controller is started.
func (i *Instance) RegisterStatusChangeCallback(fn func(detection.DetectedStatus, string)) {
	ctrl := i.GetController()
	if ctrl != nil {
		ctrl.AddStatusChangeListener(fn)
	}
}

// SetRateLimitCallbacks registers server-layer callbacks for rate limit events.
// onDetected is called when a rate limit is detected; onRecovery is called when
// recovery completes. Both are invoked from goroutines in the ratelimit package.
// Safe to call before or after the controller is started; callbacks are wired at
// controller start time via wireRateLimitCallbacks.
func (i *Instance) SetRateLimitCallbacks(
	onDetected func(sessionID string, resetTime time.Time),
	onRecovery func(sessionID string, success bool, errMsg string),
) {
	i.rateLimitCallbacksMu.Lock()
	i.onRateLimitDetected = onDetected
	i.onRateLimitRecovery = onRecovery
	i.rateLimitCallbacksMu.Unlock()

	// If a controller is already running, wire immediately.
	i.wireRateLimitCallbacks(i.GetController())
}

// wireRateLimitCallbacks wires the instance-level callbacks to the rate limit manager
// inside the controller. Called both from SetRateLimitCallbacks and from controller startup.
func (i *Instance) wireRateLimitCallbacks(ctrl *claudectl.ClaudeController) {
	if ctrl == nil {
		return
	}
	handler := ctrl.GetRateLimitHandler()
	if handler == nil {
		return
	}
	mgr := handler.GetManager()
	if mgr == nil {
		return
	}

	i.rateLimitCallbacksMu.Lock()
	onDetected := i.onRateLimitDetected
	onRecovery := i.onRateLimitRecovery
	i.rateLimitCallbacksMu.Unlock()

	sessionID := i.GetStableID()
	if onDetected != nil {
		mgr.SetDetectionCallback(func(det ratelimit.Detection) {
			onDetected(sessionID, det.ResetTime)
		})
	}
	if onRecovery != nil {
		mgr.SetRecoveryCallback(func(success bool, _ ratelimit.Detection) {
			var errMsg string
			if !success {
				errMsg = "recovery input failed"
			}
			onRecovery(sessionID, success, errMsg)
		})
	}
}

const ptyReattachInterval = 5 * time.Second

// runningTmux returns the tmux handle of a program that is still running, asked of the server
// uncached: the pane-PID fallback would call a just-killed session alive.
func (i *Instance) runningTmux() (*tmux.TmuxSession, bool) {
	acc, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](i.pm())
	if !ok {
		return nil, false
	}
	session := acc.TmuxSession()
	return session, session != nil && session.ProgramRunning()
}

// reattachDetachedPTY reconnects a PTY client that was detached (`tmux attach -d`). Paced, so a
// client that cannot stay attached is retried rather than spun on.
func (i *Instance) reattachDetachedPTY(dead *claudectl.ClaudeController, exitContent []byte) {
	for {
		time.Sleep(time.Until(time.Unix(0, i.lastPTYReattach.Load()).Add(ptyReattachInterval)))
		i.lastPTYReattach.Store(time.Now().UnixNano())
		done, exited := i.tryReattachPTY(dead)
		if exited {
			i.handlePTYExit(exitContent) // outside restartMu: a listener may restart
		}
		if done {
			return
		}
	}
}

func (i *Instance) tryReattachPTY(dead *claudectl.ClaudeController) (done, exited bool) {
	i.restartMu.RLock()
	defer i.restartMu.RUnlock()
	if i.destroyed.Load() || i.GetController() != dead || i.Snapshot().Status != domain.Active {
		return true, false // stopped, replaced or ended meanwhile
	}
	session, running := i.runningTmux()
	if !running {
		return true, true
	}
	log.Info("pty client detached from a running session; reattaching", "session", i.Title)
	if err := session.ReattachPTY(); err != nil {
		log.Warn("pty reattach failed, retrying", "session", i.Title, "err", err)
		return false, false
	}
	i.StopController()
	if err := i.StartController(); err != nil {
		log.Warn("pty reattach: controller did not start", "session", i.Title, "err", err)
	}
	// Pause does not take restartMu. Asking on the actor queues behind a running Pause, so a
	// controller registered behind its back is dropped.
	i.send(func(s *instanceState) {
		if s.inst.liveStatus() != domain.Active {
			stopControllerLocked(s)
		}
	})
	return true, false
}

// handlePTYExit records that the program behind the PTY is gone.
func (i *Instance) handlePTYExit(exitContent []byte) {
	i.send(func(s *instanceState) {
		if s.inst.liveStatus() == domain.Active {
			if err := transitionToLocked(s, context.Background(), domain.Stopped); err != nil {
				log.Warn("exit callback transition failed", "session", i.Title, "err", err)
			}
		}
	})
	i.announceExit("pty-eof")

	if claudeproc.IsStaleResumeExit(i.Program, exitContent) {
		go i.recoverFromStaleResume()
	}
}
