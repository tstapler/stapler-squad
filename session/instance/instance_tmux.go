package instance

// instance_tmux.go contains tmux session creation, restart and kill methods over
// i.processManager. Terminal I/O lives in session/pane.

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/internal/termlat"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// pm returns the process manager, lazy-initializing with the default TmuxBackend if nil.
// This mirrors the old embedded-struct behaviour where a zero-value TmuxProcessManager
// was always valid for method calls (session == nil → IsAlive()/HasSession() return false).
// Tests that create bare &Instance{} structs rely on this guarantee.
//
// pm() itself has no error return (its ~80 call sites across the package all
// assume a non-nil ProcessManager, matching the zero-value-friendly guarantee
// above), so an unrecognized i.Backend here — which should never happen in
// practice; i.Backend is only ever set to a known constant — is logged
// loudly via log.Error (not silently swallowed) and then recovered by
// constructing the guaranteed-valid BackendTmux explicitly, preserving the
// non-nil contract every caller of pm() depends on. Construction paths that
// DO have an error return (NewInstance, instanceFromData) propagate
// NewProcessManager's error directly instead of going through this
// fallback — see backend_factory.go's ErrUnrecognizedBackend.
func (i *Instance) pm() proccontract.ProcessManager {
	if !i.pmMu.TryLock() {
		waitStart := time.Now()
		i.pmMu.Lock()
		termlat.Default.Record(termlat.StagePMLockWait, termlat.Labels{}, time.Since(waitStart))
	}
	defer i.pmMu.Unlock()
	if i.processManager == nil {
		mgr, err := proccontract.NewFromFactory(context.Background(), domain.BackendTmux, proccontract.ProcessManagerOptions{Backend: i.Backend, SessionName: i.Title})
		if err != nil {
			log.Error("unrecognized process manager backend; falling back to BackendTmux", "session", i.Title, "backend", i.Backend, "err", err)
			mgr, _ = proccontract.NewFromFactory(context.Background(), domain.BackendTmux, proccontract.ProcessManagerOptions{})
		}
		i.processManager = mgr
	}
	return i.processManager
}

// GetTmuxSessionName returns the sanitized tmux session name for reconciliation.
// Returns empty string for external or uninitialized sessions.
func (i *Instance) GetTmuxSessionName() string {
	return i.pm().GetSessionIdentifier()
}

// applyLaunchEnv forwards the VNC display and CDP env to the backend before Start.
func (i *Instance) applyLaunchEnv() {
	if displayEnv := i.Display().VNCDisplayEnv(); displayEnv != "" {
		i.pm().AppendLaunchEnv(displayEnv)
	}
	if cdpEnvs := i.Display().CDPDisplayEnv(); len(cdpEnvs) > 0 {
		i.pm().AppendLaunchEnv(cdpEnvs...)
	}
}

// wireTmuxSession constructs the tmux.TmuxSession object with full environment configuration
// and sets it on the instance's process manager.
func (i *Instance) wireTmuxSession(command launchcmd.LaunchCommand) {
	program := proccontract.ShellString(command)
	snap := i.Snapshot()
	tmuxPrefix := snap.TmuxPrefix
	if tmuxPrefix == "" {
		tmuxPrefix = "staplersquad_"
	}

	runner := i.executionTarget().Runner()
	newTmuxSession := func(extra ...tmux.TmuxSessionOption) *tmux.TmuxSession {
		opts := append([]tmux.TmuxSessionOption{tmux.WithCommandRunner(runner), tmux.WithProgramProvider(i.currentLaunchCommand), tmux.WithLaunchCommand(command)}, extra...)
		var session *tmux.TmuxSession
		if snap.TmuxServerSocket != "" {
			// nil registry: a reconnect loop on isolated sockets causes intermittent "exit status 1".
			session = tmux.NewTmuxSessionWithServerSocket(snap.TmuxNameTitle(), program, tmuxPrefix, snap.TmuxServerSocket,
				append([]tmux.TmuxSessionOption{tmux.WithRegistry(nil)}, opts...)...)
		} else {
			session = tmux.NewTmuxSessionWithPrefix(snap.TmuxNameTitle(), program, tmuxPrefix, opts...)
		}
		if extraEnv := i.buildExtraEnv(); len(extraEnv) > 0 {
			session.SetExtraEnv(extraEnv)
		}
		// Every handle needs its own registration: a first start and a rebuild replace
		// whatever handle startLocked registered on.
		session.SetOnExitCallback(instanceOnExitCallback(i))
		return session
	}
	i.processManager.WireLaunch(proccontract.LaunchSpec{Program: program, Command: command, NewTmuxSession: newTmuxSession, SessionEnv: launch.SessionEnv(snap.UUID)})
}

// updateProcessManagerForRestart swaps i.processManager and persists
// i.Backend when migrating to a different backend, or reconfigures the
// existing manager in place otherwise. Holds i.pmMu across all branches so a
// concurrent Restart's pointer swap can never be observed mid-assignment by
// this call's type assertions. Nests i.mu *inside* i.pmMu for the Backend
// write below -- no call site anywhere else in the package nests the other
// way (mu-then-pmMu), so keep that ordering if this ever changes.
func (i *Instance) updateProcessManagerForRestart(migrating bool, backendOverride domain.ProcessManagerBackend, command launchcmd.LaunchCommand) error {
	i.pmMu.Lock()
	defer i.pmMu.Unlock()

	if !migrating {
		// Same choke point initTmuxSession uses -- handles both TmuxBackend
		// (SetSession, with the orphan-process guard and extra env) and
		// TymuxBackend (SetCommand) dispatch internally.
		i.wireTmuxSession(command)
		return nil
	}

	tmuxPrefix := i.TmuxPrefix
	if tmuxPrefix == "" {
		tmuxPrefix = "staplersquad_"
	}
	// A different backend means a different daemon entirely (tmux vs.
	// tymuxd) -- no live hand-off is possible, so build a brand-new
	// ProcessManager via the same factory CreateSession uses.
	newPM, err := proccontract.NewFromFactory(context.Background(), domain.BackendTmux, proccontract.ProcessManagerOptions{
		Backend:      backendOverride,
		SessionName:  i.Snapshot().TmuxNameTitle(),
		Program:      proccontract.ShellString(command),
		Command:      command,
		Prefix:       tmuxPrefix,
		ServerSocket: i.TmuxServerSocket,
	})
	if err != nil {
		return fmt.Errorf("failed to construct %q process manager for migration: %w", backendOverride, err)
	}
	i.processManager = newPM
	i.wireTmuxSession(command)
	if backendOverride == domain.BackendTymux {
		newPM.AppendLaunchEnv(i.buildExtraEnv()...)
	}
	newPM.ResetExitOnce()
	newPM.SetOnExitCallback(instanceOnExitCallback(i))

	i.mu().Lock()
	i.Backend = backendOverride
	snap := BuildSnapshot(i)
	i.mu().Unlock()
	i.snapshot().Store(snap)
	return nil
}

// validateBackendOverride rejects an unrecognized backendOverride before
// Restart tears down the live session -- NewProcessManager's own validation
// runs too late for this call path, after KillSession has already run.
func validateBackendOverride(backendOverride domain.ProcessManagerBackend) error {
	if backendOverride == "" {
		return nil
	}
	if !domain.KnownBackend(backendOverride) {
		return fmt.Errorf("%w: %q", proccontract.ErrUnrecognizedBackend, backendOverride)
	}
	return nil
}

// handleRetired reports a handle Close() has retired: no PTY can be installed on it again.
func (i *Instance) handleRetired() bool {
	closed, ok := proccontract.CapabilityOf[proccontract.ClosedReporter](i.pm())
	return ok && closed.Closed()
}

// initTmuxSession creates (or reuses) the tmux.TmuxSession object without starting it.
// Reuse needs HasSession() AND (cached IsAlive() OR IsBackendProcessAlive()): the pointer
// stays non-nil after the tmux server dies, which once skipped the --resume rebuild (#791).
// A closed handle is never reused: the pane-PID fallback stays "alive" until the old process exits.
func (i *Instance) initTmuxSession() {
	if !i.handleRetired() && i.pm().HasSession() && (i.pm().IsAlive() || i.Terminal().IsBackendProcessAlive()) {
		log.Info("reusing existing tmux session", "session", i.Title)
		return
	}
	command := i.launchCommand(i.GetConversationUUID())
	enrichedProgram := command.ShellString()
	i.recordLaunchCommand(enrichedProgram)
	log.Info("creating session", "session", i.Title, "program", enrichedProgram, "backend", string(proccontract.ProcessManagerBackendKey(i.wiredManager())))

	// Start paths funnel through here; Resume and Restart relaunch on their own and call
	// markWorkingDirTrusted themselves.
	i.markWorkingDirTrusted()

	i.wireTmuxSession(command)
}

// KillSession terminates the tmux session only (leaves worktree intact).
func (i *Instance) KillSession() error {
	// An unrestored tymux record has no pane yet but still owns a daemon session.
	return i.killSession(i.tymuxSessionID() != "")
}

// killSession closes the process session when a pane is attached, and also when
// includeUnrestored is set and the record only stores a daemon session id.
func (i *Instance) killSession(includeUnrestored bool) error {
	if i.pm().HasSession() || includeUnrestored {
		// Our own kill: closing the pane under a live controller reads as a PTY EOF exit.
		i.StopController()
		if err := i.pm().Close(); err != nil {
			return fmt.Errorf("failed to close tmux session: %w", err)
		}
	}
	return nil
}

// killSessionAttachedByThisAttempt is KillSession for a failed Start's cleanup: it never
// closes a stored daemon session the failed attempt did not attach or create, which a
// transient create/list error must not turn into killing a running agent.
func (i *Instance) killSessionAttachedByThisAttempt() error {
	return i.killSession(false)
}

// KillSessionAs is KillSession for a deliberate end that lifecycle listeners must
// hear about: an Active or still-watched session moves to Stopped and, unless its
// exit was already announced, fires EventExited with reason.
func (i *Instance) KillSessionAs(reason string) error {
	watched := i.HasRunningController() || i.Snapshot().Status == domain.Active
	if err := i.KillSession(); err != nil {
		return err
	}
	if !watched {
		return nil
	}
	if err := i.sendSyncErr(func(s *instanceState) error {
		if s.inst.liveStatus() != domain.Active {
			return nil
		}
		return transitionToLocked(s, context.Background(), domain.Stopped)
	}); err != nil {
		log.Warn("kill: status transition did not land", "session", i.Snapshot().Title, "err", err)
	}
	i.announceExit(reason)
	return nil
}

// KillSessionKeepWorktree terminates tmux session but preserves worktree for recovery scenarios.
func (i *Instance) KillSessionKeepWorktree() error {
	return i.KillSession()
}

// KillExternalSession terminates an external mux session by killing its tmux session.
// This only works for external sessions that were started via ssq-mux with tmux integration.
// Returns an error if this is not an external instance or lacks tmux session name.
func (i *Instance) KillExternalSession() error {
	if i.InstanceType != domain.InstanceTypeExternal {
		return fmt.Errorf("not an external instance")
	}
	if i.ExternalMetadata == nil || i.ExternalMetadata.TmuxSessionName == "" {
		return fmt.Errorf("no tmux session name available (session may not support destroy)")
	}

	// Stop the controller if running
	i.StopController()

	// Kill the tmux session
	killCtx, killCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer killCancel()
	//nolint:tmuxsocketscope targets a user-created external session; no isolated variant exists to target
	cmd := safeexec.CommandContext(killCtx, tmux.Binary(), "kill-session", "-t", i.ExternalMetadata.TmuxSessionName)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to kill tmux session '%s': %w", i.ExternalMetadata.TmuxSessionName, err)
	}

	return nil
}

// SetProcessManager installs the pane backend on an Instance built from a struct
// literal (external_discovery.go wraps a discovered tmux session this way).
func (i *Instance) SetProcessManager(pm proccontract.ProcessManager) {
	i.pmMu.Lock()
	defer i.pmMu.Unlock()
	i.processManager = pm
}

// LiveInstance returns the actor handle NewLiveInstance attached, or nil; the
// registry uses it to adopt an existing actor instead of building a second one.
func (i *Instance) LiveInstance() *LiveInstance { return i.liveInstance.Load() }

// RestoreProcess is the backend-agnostic replacement for reaching into a
// concrete *tmux.TmuxSession's RestoreWithWorkDir().
//
// A destroyed or deleted record is refused: the backend would recreate a pane the delete just
// killed, and nothing would destroy it again. A retired handle is replaced first, except for a
// session that only an explicit resume may relaunch. It waits out a Restart, which is between
// killing one pane and starting the next.
func (i *Instance) RestoreProcess(workDir string) error {
	i.restartMu.RLock()
	defer i.restartMu.RUnlock()
	return i.restoreProcessLocked(workDir)
}

// restoreProcessLocked is RestoreProcess for a caller already holding restartMu.
func (i *Instance) restoreProcessLocked(workDir string) error {
	if i.IsDestroyed() || i.IsDeleted() {
		return ErrSessionDeleted
	}
	// A record loaded from storage has a fresh handle, so the retired check below misses it.
	if i.relaunchRefused() && !i.Terminal().IsBackendProcessAlive() {
		return ErrSessionRetired
	}
	if i.handleRetired() {
		// On the actor, so it cannot interleave with a Start or Pause.
		if err := i.sendSyncErr(func(s *instanceState) error { return replaceRetiredHandleLocked(s) }); err != nil {
			return err
		}
	}
	return i.pm().RestoreWithWorkDir(workDir)
}

func replaceRetiredHandleLocked(s *instanceState) error {
	i := s.inst
	if i.IsDestroyed() || i.IsDeleted() {
		return ErrSessionDeleted // both can land while this waits in the mailbox
	}
	if !i.handleRetired() {
		return nil // a concurrent restore replaced it while this one waited
	}
	if i.relaunchRefused() {
		return ErrSessionRetired
	}
	i.initTmuxSession()
	return nil
}

// relaunchRefused reports a session that only an explicit resume may relaunch.
func (i *Instance) relaunchRefused() bool {
	switch i.Snapshot().Status {
	case domain.Paused, domain.Hibernated, domain.Crashed:
		return true
	}
	return i.IsArchived()
}

// IsRemote reports whether this instance's tmux session runs on a remote
// host (ssh-remote-workspaces Phase 4 Epic 4.2's ExecutionTarget), exposed
// for server/services call sites (a different package, so the unexported
// executionTarget() accessor isn't reachable there) that need to branch on
// remoteness -- e.g. StreamTerminal's raw-PTY fallback (Task 4.4.1d). This
// is the same single mechanism (IsRemote()) every in-package branch already
// uses; server/services must never type-switch on ExecutionTarget/Instance
// fields instead (architecture-review.md Blocker 1).
func (i *Instance) IsRemote() bool {
	return i.executionTarget().IsRemote()
}

// ---- SessionStreamer delegation methods ----
// These methods satisfy the services.SessionStreamer interface without exposing
// the concrete *tmux.TmuxSession type to the server layer.

// SetTmuxSession sets the tmux session for testing purposes.
func (i *Instance) SetTmuxSession(session *tmux.TmuxSession) {
	if a, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](i.wiredManager()); ok {
		a.SetTmuxSession(session)
	}
	i.started().Store(session != nil)
}
