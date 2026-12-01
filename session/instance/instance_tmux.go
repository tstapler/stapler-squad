package instance

// instance_tmux.go contains tmux session creation, terminal I/O, PTY access, and
// control-mode delegation methods. All methods delegate to i.processManager.

import (
	"context"
	"fmt"
	"os"
	"time"

	ptyPkg "github.com/creack/pty"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/internal/termlat"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/streamhub"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
	"github.com/tstapler/stapler-squad/session/writelease"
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

// currentPM reads the process manager under pmMu, without pm()'s lazy creation, for capability
// probes that must not create one. A Restart migrating backends swaps the field under pmMu.
func (i *Instance) currentPM() proccontract.ProcessManager {
	i.pmMu.Lock()
	defer i.pmMu.Unlock()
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
		return session
	}
	i.processManager.WireLaunch(proccontract.LaunchSpec{Program: program, Command: command, NewTmuxSession: newTmuxSession})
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

	i.mu.Lock()
	i.Backend = backendOverride
	snap := BuildSnapshot(i)
	i.mu.Unlock()
	i.snapshot.Store(snap)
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

// initTmuxSession creates (or reuses) the tmux.TmuxSession object without starting it.
// Reuse needs HasSession() AND (cached IsAlive() OR IsBackendProcessAlive()): the pointer
// stays non-nil after the tmux server dies, which once skipped the --resume rebuild (#791).
func (i *Instance) initTmuxSession() {
	if i.pm().HasSession() && (i.pm().IsAlive() || i.IsBackendProcessAlive()) {
		log.Info("reusing existing tmux session", "session", i.Title)
		return
	}
	var claudeSessionID string
	if i.claudeSession != nil {
		claudeSessionID = i.claudeSession.ConversationUUID
	}
	command := i.launchCommand(claudeSessionID)
	enrichedProgram := command.ShellString()
	i.LaunchCommand = enrichedProgram
	log.Info("creating session", "session", i.Title, "program", enrichedProgram, "backend", string(proccontract.ProcessManagerBackendKey(i.currentPM())))

	// Single choke point: every Start path funnels through here.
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

// HasUpdated reports whether terminal content has changed since the last check.
// Returns (updated, hasPrompt) and side-effects terminal timestamps on change.
func (i *Instance) HasUpdated() (updated bool, hasPrompt bool) {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return false, false
	}

	// Check if the tmux session is still alive
	if !i.TmuxAlive() {
		return false, false
	}

	var content string
	updated, hasPrompt, content = i.pm().HasUpdated()

	// Update timestamps when content has actually changed.
	// HasUpdated returns the already-captured content, so no second CapturePaneContent call needed.
	if updated && content != "" {
		i.UpdateTerminalTimestamps(content, false)
	}

	return updated, hasPrompt
}

// TapEnter sends an enter key press to the tmux session if AutoYes is enabled.
func (i *Instance) TapEnter() {
	if !i.started.Load() || !i.AutoYes {
		return
	}
	if err := i.pm().TapEnter(); err != nil {
		log.Error("error tapping enter", "err", err)
	}
}

// Attach attaches to the tmux session and returns a done channel.
func (i *Instance) Attach() (chan struct{}, error) {
	if !i.started.Load() {
		return nil, fmt.Errorf("cannot attach instance that has not been started")
	}
	return i.pm().Attach()
}

// SetPreviewSize sets the detached terminal dimensions for preview rendering.
func (i *Instance) SetPreviewSize(width, height int) error {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return fmt.Errorf("cannot set preview size for instance that has not been started or " +
			"is paused")
	}
	return i.pm().SetDetachedSize(width, height, i.Title)
}

// TmuxSessionExists reports whether the underlying tmux session is currently alive.
// Used at startup to reconcile stale Stopped status against live tmux sessions.
func (i *Instance) TmuxSessionExists() bool {
	return i.pm().IsAlive()
}

// TmuxAlive returns true if the tmux session is alive. This is a sanity check before attaching.
// TmuxAlive intentionally does not special-case Hibernated or Crashed here (unlike
// Paused/Stopped): both rely on their tmux session having actually been killed
// (Hibernate()/MarkCrashed) to make !i.pm().HasSession() true. If that kill ever
// fails, TmuxAlive() can still report true for either status -- ReviewQueuePoller's
// reconcileSessions Hibernated-but-alive and Crashed-but-alive cases exist as the
// safety net for exactly that scenario.
func (i *Instance) TmuxAlive() bool {
	if status := i.gateStatus(); status == domain.Paused || status == domain.Stopped || !i.started.Load() || !i.pm().HasSession() {
		return false
	}
	return i.pm().IsAlive()
}

// IsBackendProcessAlive is the canonical, direct-to-OS/tmux liveness-truth
// check for this instance — no Status/started gating (unlike TmuxAlive()), no
// cached flag, no reliance on a pointer/map merely being non-nil. It is the
// single primitive initTmuxSession (below), RestoreWithWorkDir's orphan guard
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
func (i *Instance) IsBackendProcessAlive() bool {
	if !i.pm().HasSession() {
		return false
	}
	if i.pm().HasLiveSessionNoCache() {
		return true
	}
	if p, ok := proccontract.CapabilityOf[proccontract.OrphanProber](i.currentPM()); ok {
		return p.PanePIDStillAlive()
	}
	return false
}

// HasLivePaneNoCache is a fresh backend round trip for pane liveness (no cached flag),
// for the driver's stall check, which stays outside the Instance package.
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

func (i *Instance) HasLivePaneNoCache() bool { return i.pm().HasLiveSessionNoCache() }

// IsLiveOrStoredSessionLive is IsBackendProcessAlive plus, for a view with no
// pane (a liveness shadow or a not-yet-restored record), the record's persisted
// daemon session. Only for "is some session still running" lookups: stream
// paths must keep using IsBackendProcessAlive, since a true answer there means
// a pane is attached and skips RestoreProcess.
func (i *Instance) IsLiveOrStoredSessionLive() bool {
	if i.IsBackendProcessAlive() {
		return true
	}
	if i.pm().HasSession() {
		return false
	}
	if p, ok := proccontract.CapabilityOf[proccontract.StoredSessionProber](i.pm()); ok {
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
func (i *Instance) GetCurrentWorkingDirectory() (string, error) {
	return i.pm().GetCurrentWorkingDirectory()
}

// PrepareRetainedTerminalView adopts an existing pane for inactive-session viewing.
// handled distinguishes this read-only path from normal active-session restoration.
func (i *Instance) PrepareRetainedTerminalView(ctx context.Context) (handled bool, err error) {
	snap := i.Snapshot()
	if snap.ArchivedAt == nil && (snap.Status == domain.Active || snap.Status == domain.Creating || snap.Status == domain.Restoring) {
		return false, nil
	}
	p, ok := i.pm().(interface{ AdoptForViewing(context.Context) error })
	if !ok {
		if snap.ArchivedAt != nil {
			return true, nil // An archived view must never enter the mutating restore path.
		}
		return false, nil
	}
	return true, p.AdoptForViewing(ctx)
}

// terminalScreenReady separates retained-screen reads from process/input readiness.
func (i *Instance) terminalScreenReady() bool {
	if i.gateStatus() == domain.Paused {
		return false
	}
	if i.started.Load() {
		return true
	}
	_, retained := i.pm().(interface{ AdoptForViewing(context.Context) error })
	return retained && i.pm().HasSession()
}

// RestoreProcess is the backend-agnostic replacement for reaching into a
// concrete *tmux.TmuxSession's RestoreWithWorkDir().
func (i *Instance) RestoreProcess(workDir string) error {
	return i.pm().RestoreWithWorkDir(workDir)
}

// PaneProcessDead reports whether tmux is alive but the wrapped program has
// exited. remain-on-exit leaves a dead-pane placeholder after the program is
// killed or crashes rather than tearing the session down, so TmuxAlive()
// alone can't detect that failure mode. False for non-tmux backends.
func (i *Instance) PaneProcessDead() bool {
	// code/signal aren't errors -- PaneProcessDead only needs liveness.
	dead, _, _ := i.PaneExitInfo()
	return dead
}

// PaneExitInfo reports whether the wrapped program's pane has exited
// (PaneProcessDead), along with its exit code and signal (empty string if
// none) when available, to distinguish a normal completion (exit code 0, no
// signal) from a genuine crash. code/signal are zero-valued when dead is
// false.
func (i *Instance) PaneExitInfo() (dead bool, code int, signal string) {
	if !i.TmuxAlive() {
		return false, 0, ""
	}
	return i.PaneExitInfoIgnoringStatus()
}

// PaneExitInfoIgnoringStatus is PaneExitInfo's tmux-backend lookup without
// the TmuxAlive() gate (which itself refuses to answer for Status ==
// Stopped/Paused). ReviewQueuePoller.reconcileSessions' Stopped-but-alive
// revival path needs exactly this: it runs BECAUSE Status is Stopped, to
// decide whether "alive" here means a real live process or just a
// remain-on-exit dead-pane placeholder tmux never tore down (see
// PaneProcessDead's doc comment) -- PaneExitInfo's own gate would report
// "not dead" unconditionally in that exact state, defeating the check.
func (i *Instance) PaneExitInfoIgnoringStatus() (dead bool, code int, signal string) {
	if !i.started.Load() || !i.pm().HasSession() || !i.pm().IsAlive() {
		return false, 0, ""
	}
	r, ok := proccontract.CapabilityOf[proccontract.ExitStatusReporter](i.pm())
	if !ok {
		return false, 0, ""
	}
	code, signal, dead = r.PaneExitStatus()
	return dead, code, signal
}

// GetPTYReader returns the PTY file handle for the tmux session.
func (i *Instance) GetPTYReader() (*os.File, error) {
	if !i.started.Load() {
		return nil, fmt.Errorf("session not started")
	}
	return i.pm().GetPTY()
}

// RestoredPTY returns the PTY of a pane RestoreProcess just attached. Unlike GetPTYReader it
// has no started gate: a boot-loaded instance is not started until its first lazy restore.
func (i *Instance) RestoredPTY() (*os.File, error) {
	return i.pm().GetPTY()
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
func (i *Instance) GetPTYSession(ctx context.Context, cols, rows int) (tmux.PtySession, error) {
	if !i.executionTarget().IsRemote() {
		ptyFile, err := i.GetPTYReader()
		if err != nil {
			return nil, fmt.Errorf("failed to get PTY reader: %w", err)
		}
		return &localPTYSession{File: ptyFile}, nil
	}

	remote, ok := i.executionTarget().(proccontract.RemoteExecutionTarget)
	if !ok {
		return nil, fmt.Errorf("session: IsRemote() true but ExecutionTarget is %T, not RemoteExecutionTarget", i.executionTarget())
	}
	sshRunner, ok := remote.Runner().(*sshtransport.SSHRunner)
	if !ok {
		return nil, fmt.Errorf("session: remote target's CommandRunner is %T, not *sshtransport.SSHRunner", remote.Runner())
	}
	tmuxSession := i.GetTmuxSession()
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
func (i *Instance) WriteToPTY(data []byte) (int, error) {
	if !i.started.Load() {
		return 0, fmt.Errorf("session not started")
	}
	return i.pm().SendKeys(string(data))
}

// ResizePTY resizes the terminal dimensions.
// This is used when clients resize their terminal windows.
func (i *Instance) ResizePTY(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("invalid terminal size %dx%d", cols, rows)
	}
	if !i.started.Load() {
		return fmt.Errorf("session not started")
	}
	if err := i.pm().SetWindowSize(cols, rows); err != nil {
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
func (i *Instance) ResizePTYContext(ctx context.Context, cols, rows int) error {
	done := make(chan error, 1)
	go func() { done <- i.ResizePTY(cols, rows) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CapturePaneContent captures the current visible tmux pane content.
// This is a simple wrapper around TmuxSession.CapturePaneContent() for compatibility
// with the terminal WebSocket handlers.
func (i *Instance) CapturePaneContent() (string, error) {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return "", streamhub.ErrSessionNotStarted
	}
	return i.pm().CapturePaneContent()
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
func (i *Instance) CapturePaneContentPriority() (string, error) {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return "", streamhub.ErrSessionNotStarted
	}
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](i.currentPM()); ok {
		return p.CapturePaneContentPriority()
	}
	i.logFastLaneAssertionFailure("CapturePaneContentPriority")
	// Scroll-forward and resync read an exited pane's final grid, so don't surface the exit.
	return tymux.FinalScreen(i.pm().CapturePaneContent())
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
func (i *Instance) CapturePaneContentRawPriority(ctx context.Context) (streamhub.RawPaneContent, error) {
	if !i.terminalScreenReady() {
		return "", streamhub.ErrSessionNotStarted
	}
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](i.currentPM()); ok {
		content, err := p.CapturePaneContentRawPriority(ctx)
		return streamhub.RawPaneContent(content), err
	}
	i.logFastLaneAssertionFailure("CapturePaneContentRawPriority")
	content, err := i.pm().CapturePaneContentRaw()
	return streamhub.RawPaneContent(content), err
}

// RefreshTmuxClientPriority forces the tmux client to refresh via the resync
// exec-gate fast lane (Epic 4.2) when the instance is tmux-backed, falling
// back to the plain RefreshTmuxClient() call otherwise. See
// CapturePaneContentPriority's doc comment for the fallback rationale, and
// CapturePaneContentRawPriority's for why ctx is caller-supplied.
func (i *Instance) RefreshTmuxClientPriority(ctx context.Context) error {
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](i.currentPM()); ok {
		return p.RefreshClientPriority(ctx)
	}
	i.logFastLaneAssertionFailure("RefreshTmuxClientPriority")
	return i.pm().RefreshClient()
}

// GetPaneDimensionsPriority mirrors GetPaneDimensions but routes its
// subprocess fallback through the resync exec-gate fast lane when the
// instance is tmux-backed — see TmuxSession.GetPaneDimensionsPriority's doc
// comment. ctx is caller-supplied, for the same shared-deadline reason as
// CapturePaneContentRawPriority.
func (i *Instance) GetPaneDimensionsPriority(ctx context.Context) (width, height int, err error) {
	if p, ok := proccontract.CapabilityOf[proccontract.PriorityCapturer](i.currentPM()); ok {
		return p.GetPaneDimensionsPriority(ctx)
	}
	i.logFastLaneAssertionFailure("GetPaneDimensionsPriority")
	return i.pm().GetPaneDimensions()
}

// logFastLaneAssertionFailure logs, at debug level, that a Priority() call
// fell back to its non-priority sibling because i.processManager wasn't a
// *TmuxBackend. It's a no-op unless terminal:resync-exec-gate-fast-lane is
// on: with the flag off, falling back is the expected no-op path and would
// just be noise. With the flag on, this distinguishes "flag on but this
// instance genuinely can't reach the fast lane" (e.g. a non-tmux backend)
// from "flag off, fast lane never attempted" — see pre-mortem.md P2 #4: a
// silent fallback here would otherwise mask a broken type assertion behind
// an unmoved top-line metric.
func (i *Instance) logFastLaneAssertionFailure(method string) {
	if !config.LoadConfig().GetFeatureFlag(terminalResyncExecGateFastLaneFlagName) {
		return
	}
	log.Debug("fast-lane priority call fell back to non-priority path: instance is not tmux-backed",
		"method", method, "instanceID", i.UUID, "title", i.Title)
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
func (i *Instance) IsAlternateScreenActiveBootstrap() bool {
	q, ok := proccontract.CapabilityOf[proccontract.AltScreenQuerier](i.currentPM())
	if !ok {
		return false
	}
	active, err := q.IsAlternateScreenActive()
	if err != nil {
		log.ForSession(i.Title).Debug("IsAlternateScreenActiveBootstrap query failed", "err", err)
		return false
	}
	i.SetAltScreenActiveBootstrap(active)
	return active
}

// CapturePaneContentRaw captures pane content with ANSI codes preserved (no line joining).
// Essential for hybrid streaming where cursor positioning codes must be preserved.
func (i *Instance) CapturePaneContentRaw() (streamhub.RawPaneContent, error) {
	if !i.terminalScreenReady() {
		return "", streamhub.ErrSessionNotStarted
	}

	content, err := i.pm().CapturePaneContentRaw()
	return streamhub.RawPaneContent(content), err
}

// CapturePaneContentRawContext mirrors CapturePaneContentRaw but honors ctx:
// it delegates to CapturePaneContentRawPriority, which already races the
// underlying capture against ctx.Done() via the resync exec-gate fast lane
// (session/tmux/exec_gate.go's runFastLaneSubprocess) for tmux-backed
// instances. Satisfies streamhub.SessionController for
// StreamHub.applyNegotiatedSize.
func (i *Instance) CapturePaneContentRawContext(ctx context.Context) (streamhub.RawPaneContent, error) {
	return i.CapturePaneContentRawPriority(ctx)
}

// CapturePaneRedraw captures a first paint that restores terminal state (modes, title, alt
// screen, scroll region, cursor) when the backend can produce one, so an attaching client's keys,
// paste and mouse work immediately. ok is false for backends that only have a text capture (tmux)
// and for a daemon too old to report terminal state, leaving callers on CapturePaneContentRaw's
// legacy paint; the no-capability case never touches the pane.
// Satisfies streamhub.FullStateSnapshotter.
func (i *Instance) CapturePaneRedraw(ctx context.Context) (streamhub.FullStateSnapshot, bool, error) {
	c, ok := proccontract.CapabilityOf[proccontract.RedrawCapturer](i.pm())
	if !ok {
		return streamhub.FullStateSnapshot{}, false, nil
	}
	if !i.terminalScreenReady() {
		return streamhub.FullStateSnapshot{}, false, streamhub.ErrSessionNotStarted
	}
	data, altScreen, ok, err := c.CapturePaneRedraw(ctx)
	if err != nil || !ok {
		return streamhub.FullStateSnapshot{}, false, err
	}
	// The daemon's emulator is the authority on alt screen; keep the live-tracked flag that
	// AppScrollGate reads in step, as IsAlternateScreenActiveBootstrap does for tmux.
	if !i.GetAltScreenBootstrapped() || i.GetAltScreenActive() != altScreen {
		i.SetAltScreenActiveBootstrap(altScreen)
	}
	return streamhub.FullStateSnapshot{Data: data, AltScreen: altScreen}, true, nil
}

// SetPaneActivity forwards the hub's per-session priority class to the backend daemon when it
// takes hints; otherwise it is a no-op. Satisfies streamhub.ActivityHinter.
func (i *Instance) SetPaneActivity(ctx context.Context, activity qos.Activity) error {
	h, ok := proccontract.CapabilityOf[proccontract.PaneActivityHinter](i.pm())
	if !ok {
		return nil
	}
	return h.SetPaneActivity(ctx, activity)
}

// SupportsInStreamResync reports whether ResyncInStream can splice by sequence number right now.
// Satisfies streamhub.InStreamResyncer.
func (i *Instance) SupportsInStreamResync() bool {
	c, ok := proccontract.CapabilityOf[proccontract.InStreamResyncer](i.pm())
	return ok && i.terminalScreenReady() && c.SupportsInStreamResync()
}

// ResyncInStream captures the pane and splices a redraw plus all later output into every raw
// output subscriber's stream, in order. Satisfies streamhub.InStreamResyncer.
func (i *Instance) ResyncInStream(ctx context.Context) error {
	c, ok := proccontract.CapabilityOf[proccontract.InStreamResyncer](i.pm())
	if !ok {
		return streamhub.ErrSessionNotStarted
	}
	if !i.terminalScreenReady() {
		return streamhub.ErrSessionNotStarted
	}
	return c.ResyncInStream(ctx)
}

// GetCurrentPaneContent captures the current visible tmux pane content.
// Delegates to processManager.CaptureViewport.
func (i *Instance) GetCurrentPaneContent(lines int) (string, error) {
	content, err := i.pm().CaptureViewport(lines)
	if err != nil {
		return "", fmt.Errorf("failed to capture current pane content: %w", err)
	}
	return content, nil
}

// GetPaneCursorPosition gets the current cursor position in the tmux pane.
// Returns cursor X (column) and Y (row) coordinates, both 0-based.
func (i *Instance) GetPaneCursorPosition() (x, y int, err error) {
	return i.pm().GetCursorPosition()
}

// GetPaneDimensions gets the current dimensions of the tmux pane.
// Returns width (columns) and height (rows).
func (i *Instance) GetPaneDimensions() (width, height int, err error) {
	return i.pm().GetPaneDimensions()
}

// GetScrollbackHistory captures scrollback history from tmux using line ranges.
// Uses tmux's native scrollback capabilities instead of stored sequences.
// startLine and endLine follow tmux conventions: negative numbers go back from current position,
// use "-" for the start/end of history.
func (i *Instance) GetScrollbackHistory(startLine, endLine string) (string, error) {
	return i.pm().CapturePaneContentWithOptions(startLine, endLine)
}

// SendPrompt sends a prompt to the tmux session. Delegates to processManager.SendPromptWithEnter.
func (i *Instance) SendPrompt(prompt string) error {
	if !i.started.Load() {
		return fmt.Errorf("instance not started")
	}
	return i.pm().SendPromptWithEnter(prompt)
}

// GetTmuxSession returns the underlying tmux session for direct access.
// Returns nil if the session hasn't been started yet or if the backend is not tmux.
func (i *Instance) GetTmuxSession() *tmux.TmuxSession {
	if a, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](i.pm()); ok {
		return a.TmuxSession()
	}
	return nil
}

// ---- SessionStreamer delegation methods ----
// These methods satisfy the services.SessionStreamer interface without exposing
// the concrete *tmux.TmuxSession type to the server layer.

// StartControlMode starts the control mode stream on the underlying tmux
// session. This is the actual point where control-mode ownership is
// acquired, so every caller -- RPC handlers today, any future direct caller
// -- is protected even without calling streamhub.AcquireOwnershipLock
// itself. It doesn't assert an expected StreamPath because both the legacy
// and hub-owned paths call it unconditionally (the underlying subprocess
// start is refcounted either way); running inside AcquireAndResolve's
// critical section still makes a concurrent HubRegistry.GetOrCreate for the
// same session block on it rather than race.
func (i *Instance) StartControlMode() error {
	name := i.GetTmuxSessionName()
	if name == "" {
		// No session name (uninitialized instance, or non-tmux backend) means
		// no key to lock on -- every such instance would otherwise serialize
		// against each other under the same "" key for no reason.
		return i.pm().StartControlMode()
	}
	return streamhub.AcquireOwnershipLock(name).AcquireAndResolve(effectiveStreamHubFlag(), func(streamhub.StreamPath) error {
		return i.pm().StartControlMode()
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
func (i *Instance) StopControlMode() error {
	return i.pm().StopControlMode()
}

// SubscribeControlModeUpdates returns a subscriber ID and a read-only output channel.
// Returns a pre-closed channel if the tmux session is not available.
func (i *Instance) SubscribeControlModeUpdates() (string, <-chan []byte) {
	return i.pm().SubscribeToControlModeUpdates()
}

// UnsubscribeControlModeUpdates removes a subscriber by ID.
func (i *Instance) UnsubscribeControlModeUpdates(id string) {
	i.pm().UnsubscribeFromControlModeUpdates(id)
}

// SetTmuxSession sets the tmux session for testing purposes.
func (i *Instance) SetTmuxSession(session *tmux.TmuxSession) {
	if a, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](i.currentPM()); ok {
		a.SetTmuxSession(session)
	}
	i.started.Store(session != nil)
}

// SetWindowSize propagates window size changes to the tmux session.
// This enables proper terminal resizing in environments like IntelliJ where SIGWINCH doesn't work.
//
// Guards on i.started/i.Status the same way CapturePaneContent and its
// siblings do, returning streamhub.ErrSessionNotStarted instead of falling
// through to i.pm().SetWindowSize. HasSession() alone is not a readiness
// signal: LoadInstances()'s reconciliation wires the *tmux.TmuxSession object
// (instance_serialization.go) synchronously, well before the async
// Start()/RestoreWithWorkDir() call that actually installs the PTY, so a
// resize landing in that window used to reach tmux.TmuxSession.SetWindowSize
// and fail with a raw "PTY is not initialized" error that
// StreamHub.applyNegotiatedSize's errors.Is(err, ErrSessionNotStarted)
// skip-and-retry branch (hub.go) couldn't recognize, plus logged a spurious
// WARN on every restart.
func (i *Instance) SetWindowSize(cols, rows int) error {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return streamhub.ErrSessionNotStarted
	}
	if i.pm().HasSession() {
		return i.pm().SetWindowSize(cols, rows)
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
func (i *Instance) SetWindowSizeContext(ctx context.Context, cols, rows int) error {
	done := make(chan error, 1)
	go func() { done <- i.SetWindowSize(cols, rows) }()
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
func (i *Instance) RefreshTmuxClient() error {
	return i.pm().RefreshClient()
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
func (i *Instance) SendKeys(keys string) error {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return fmt.Errorf("cannot send keys to instance that has not been started or is paused")
	}
	_, err := i.pm().SendKeys(keys)
	return err
}

// SendKeysN is SendKeys that keeps the byte count, so a caller can tell a write
// that provably wrote nothing (0, err) from one that may have written. Its only
// caller is SubmitReplyOnce.
func (i *Instance) SendKeysN(keys string) (int, error) {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return 0, fmt.Errorf("cannot send keys to instance that has not been started or is paused")
	}
	return i.pm().SendKeys(keys)
}

// SendInputViaControlMode sends raw bytes through the existing control mode connection,
// avoiding the subprocess spawn overhead and timeout risk of exec.CommandContext.
func (i *Instance) SendInputViaControlMode(ctx context.Context, data []byte) error {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return fmt.Errorf("cannot send input to instance that has not been started or is paused")
	}
	return i.pm().SendInputViaControlMode(ctx, data)
}

// CanFallBackToTmuxSendKeys reports whether the pane is a real tmux session, so `tmux send-keys`
// against a title-derived session name can reach it. False for tymux and native backends.
func (i *Instance) CanFallBackToTmuxSendKeys() bool {
	_, ok := proccontract.CapabilityOf[proccontract.TmuxSessionAccessor](i.pm())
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
func (i *Instance) GetPanePID() (int32, error) {
	return i.pm().GetPanePID()
}
