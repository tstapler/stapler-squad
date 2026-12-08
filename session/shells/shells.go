// Package shells runs the custom shells of one session: spawn, stop, restart, reconcile and the
// per-shell exit watcher. session/instance holds a State by value and hands out a Shells view.
//
// Each shell is an independent sibling tmux session named {parentSessionName}_shell_{shellUUID},
// not a window inside the parent, so killing the parent does not affect shells and each shell gets
// its own PTY through a separate attach-session call.
//
// Synchronization:
//   - the registry is a *ShellRegistry (xsync.Map): bucket-level lock, never held across I/O.
//   - State.spawnMu serializes SpawnShell calls to prevent concurrent spawn races.
//   - the per-shell exitCh is closed (not sent) on exit, fanning out to any number of subscribers.
package shells

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/linkdata/deadlock"
	"github.com/tstapler/stapler-squad/executor"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Host is what shells read from the session that owns them. Each value is read at the moment of
// use, so a rename or workspace change is seen by later calls.
type Host interface {
	Title() string
	// SessionUUID identifies the session across a rename or a same-title re-creation.
	SessionUUID() string
	// ActiveDir is where the session works: its worktree, or the repository root.
	ActiveDir() string
	WorkingDir() string
	TmuxServerSocket() string
	TmuxSessionName() string
}

// State is one session's shell state, held by value on the session. The zero value works: until
// Init (or AddShellInMemory) there is no registry, and registry writes are no-ops.
type State struct {
	registry *ShellRegistry
	// spawnMu serializes concurrent SpawnShell calls.
	spawnMu deadlock.Mutex
	// repo persists shells; nil disables persistence (tests, external instances).
	repo ShellRepository
	// closed is set by StopAll so no shell starts for a destroyed session; guarded by spawnMu.
	closed bool
	// allStopped is set once StopAll has finished, so a repeat call returns at once; guarded by spawnMu.
	allStopped bool
	// epoch counts committed Reopens (under spawnMu). A StopAll that began before one belongs to the kill it undid, and
	// must not close the revived session's shells when it finally gets spawnMu.
	epoch atomic.Uint64
	// listLock guards stopRows and stopListed: StopAll's one listing of the persisted running
	// shells, taken before spawnMu so that waiting for it cannot lose them. Never waited for under spawnMu.
	listLock   ctxLock
	listGen    atomic.Uint64 // bumped by a committed reopen: a listing from an earlier generation is stale
	stopRows   []domain.ShellData
	stopListed bool
	stopGen    uint64 // the listGen the cached stopRows belong to
	// hooks, set only by tests, run at fixed points so a test can order interleavings.
	hooks testHooks
	// ptyFactory and cmdExec run tmux; nil means the real ones (tests substitute them).
	ptyFactory tmux.PtyFactory
	cmdExec    executor.Executor
}

// errSessionDestroyed is returned when a shell is started for a destroyed session.
var errSessionDestroyed = errors.New("session was destroyed")

func (c Shells) newHandle(sessionName string) *tmux.ShellTmuxHandle {
	ptyFactory, cmdExec := c.state.ptyFactory, c.state.cmdExec
	if ptyFactory == nil {
		ptyFactory = tmux.MakePtyFactory()
	}
	if cmdExec == nil {
		cmdExec = executor.Exec{}
	}
	return tmux.NewShellTmuxHandle(sessionName, c.host.TmuxServerSocket(), ptyFactory, cmdExec)
}

// Init installs an empty registry, replacing any earlier one.
func (s *State) Init() {
	s.registry = newShellRegistry()
}

// View binds s to the session it belongs to.
func (s *State) View(host Host) Shells {
	return Shells{state: s, host: host}
}

// wgAdd and wgDone are nil-safe so a State without a registry can still call them.
func (s *State) wgAdd(n int) {
	if s.registry != nil {
		s.registry.wg.Add(n)
	}
}

func (s *State) wgDone() {
	if s.registry != nil {
		s.registry.wg.Done()
	}
}

// Shells is the shell operations of one session. It is a view: copies share the same State.
type Shells struct {
	state *State
	host  Host
}

// SetShellRepository injects the shell persistence backend. Called after loading or creating a
// session. Pass nil to disable persistence (e.g., in tests).
func (c Shells) SetShellRepository(repo ShellRepository) {
	c.state.repo = repo
}

// shellTmuxSessionName computes the sibling tmux session name for a given shell.
// Format: "{parentSessionName}_shell_{shellID}"
func (c Shells) shellTmuxSessionName(shellID string) string {
	parentName := c.host.TmuxSessionName()
	// An adopted parent's exact name may hold "." or ":", which the shell handle replaces.
	return tmux.SafeSessionName(fmt.Sprintf("%s_shell_%s", parentName, shellID))
}

// GetShellTmuxSessionName returns the sibling tmux session name for a running shell,
// for callers (e.g. the WebSocket streaming handler) that need to target the shell's
// isolated PTY instead of the parent session's.
func (c Shells) GetShellTmuxSessionName(shellID string) (string, bool) {
	shell, ok := c.state.registry.Get(shellID)
	if !ok {
		return "", false
	}
	return shell.TmuxSessionName, true
}

// workingDirFor picks a shell's directory (SEC-2): the requested one when it is a
// directory inside the session's active directory (its worktree, if it has one),
// otherwise that directory. A relative path is relative to it. The result has
// symlinks resolved. A session without a directory gets "" (tmux's default).
func (c Shells) workingDirFor(requested string) (string, error) {
	active := c.host.ActiveDir()
	if active == "" {
		return "", nil
	}
	workspace, ok := resolvedDir(active)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrWorkspaceUnavailable, active)
	}
	workDir := requested
	if workDir == "" {
		workDir = c.host.WorkingDir()
	}
	if workDir == "" {
		return workspace, nil
	}
	if !filepath.IsAbs(workDir) {
		workDir = workspace + string(filepath.Separator) + workDir
	}
	resolved, ok := resolvedDir(workDir)
	if !ok || !within(workspace, resolved) {
		log.Warn("shell working_dir is not a directory in the session workspace; using the workspace",
			"session", c.host.Title(), "requested", workDir, "workspace", workspace)
		return workspace, nil
	}
	return resolved, nil
}

// resolvedDir resolves symlinks in path and reports whether it names a directory.
func resolvedDir(path string) (string, bool) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(target)
	return target, err == nil && info.IsDir()
}

// within reports whether path is dir or below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// SpawnShell creates and starts a new shell as an independent sibling tmux session.
// It persists the shell to the ent repository, registers it in memory, and launches
// the watchShellExit goroutine.
func (c Shells) SpawnShell(ctx context.Context, req SpawnShellRequest) (*Shell, error) {
	// Serialize spawn calls to prevent concurrent tmux new-session races.
	c.state.spawnMu.Lock()
	defer c.state.spawnMu.Unlock()
	if c.state.closed {
		return nil, fmt.Errorf("SpawnShell: %w", errSessionDestroyed)
	}

	workDir, err := c.workingDirFor(req.WorkingDir)
	if err != nil {
		return nil, fmt.Errorf("SpawnShell: %w", err)
	}

	// Resolve command.
	command := req.Command
	if command == "" {
		command = os.Getenv("SHELL")
		if command == "" {
			command = "/bin/sh"
		}
	}

	// Resolve name.
	name := req.Name
	if name == "" {
		name = filepath.Base(command)
	}

	// Assign shell ID.
	shellID := uuid.New().String()
	sessionName := c.shellTmuxSessionName(shellID)

	orderIndex := c.state.registry.Len()

	handle := c.newHandle(sessionName)

	// Spawn the sibling tmux session.
	if err := handle.Spawn(workDir, command); err != nil {
		return nil, fmt.Errorf("SpawnShell: %w", err)
	}

	// Build the in-memory Shell.
	shell := &Shell{
		ID:              shellID,
		Name:            name,
		Command:         command,
		WorkingDir:      workDir,
		TmuxSessionName: sessionName,
		Status:          ShellStatusRunning,
		OrderIndex:      orderIndex,
		StartedAt:       time.Now(),
		exitCh:          make(chan struct{}),
		watcherDone:     make(chan struct{}),
	}

	c.state.registry.Add(shell, handle)

	// Persist to database (best-effort; non-fatal on error).
	if c.state.repo != nil {
		data := domain.ShellData{
			ID:              shellID,
			Name:            name,
			Command:         command,
			WorkingDir:      workDir,
			TmuxSessionName: sessionName,
			OrderIndex:      orderIndex,
		}
		if err := c.state.repo.CreateShell(ctx, c.host.Title(), data); err != nil {
			log.Warn("SpawnShell: failed to persist shell", "session", c.host.Title(), "shell", shellID, "err", err)
		}
	}

	// Watch for exit in background. The watcher outlives the request that spawned the shell.
	c.state.wgAdd(1)
	go c.watchShellExit(context.WithoutCancel(ctx), shellID, handle, shell.exitCh, shell.watcherDone)

	log.Info("shell spawned", "session", c.host.Title(), "shell", shellID, "name", name, "command", command)
	return shell, nil
}

// watchShellExit blocks reading from the shell's PTY until EOF or context cancellation.
// On exit it updates shell status, persists to ent, and closes exitCh to notify subscribers.
// watcherDone is closed after shellWg.Done() so DeleteShell can wait on this specific goroutine.
func (c Shells) watchShellExit(ctx context.Context, shellID string, handle *tmux.ShellTmuxHandle, exitCh chan struct{}, watcherDone chan struct{}) {
	defer close(watcherDone) // registered first → runs last (after Done)
	defer c.state.wgDone()
	defer func() {
		defer func() { recover() }() //nolint:errcheck
		close(exitCh)
	}()

	// Attach the PTY so we can detect EOF.
	if err := handle.Attach(); err != nil {
		log.Warn("watchShellExit: attach failed", "session", c.host.Title(), "shell", shellID, "err", err)
		c.markErrorUnlessStopped(ctx, shellID)
		return
	}

	pty, err := handle.GetPTY()
	if err != nil {
		log.Warn("watchShellExit: GetPTY failed", "session", c.host.Title(), "shell", shellID, "err", err)
		c.markErrorUnlessStopped(ctx, shellID)
		return
	}

	// Drain PTY until EOF or context cancellation.
	buf := make([]byte, 4096)
	for {
		select {
		case <-ctx.Done():
			log.Info("watchShellExit: context cancelled", "session", c.host.Title(), "shell", shellID)
			return
		default:
		}
		_, readErr := pty.Read(buf)
		if readErr != nil {
			break
		}
	}

	// Check if shell was intentionally stopped (stop-while-streaming guard, adversarial Challenge 3).
	sh, exists := c.state.registry.Get(shellID)
	if exists && sh.Status == ShellStatusStopped {
		return
	}

	// Determine exit code and final status.
	exitCode, ok := handle.ExitCode()
	var finalStatus ShellStatus
	if ok && exitCode == 0 {
		finalStatus = ShellStatusStopped
	} else if ok && exitCode != 0 {
		finalStatus = ShellStatusError
	} else {
		finalStatus = ShellStatusStopped
	}

	log.Info("shell exited", "session", c.host.Title(), "shell", shellID, "exitCode", exitCode, "status", finalStatus)
	var exitCodePtr *int
	if ok {
		code := exitCode
		exitCodePtr = &code
	}
	c.setShellStatus(ctx, shellID, finalStatus, exitCodePtr)
}

// markErrorUnlessStopped records a failed attach as an error, except for a shell that was
// stopped on purpose: closing the handle first is what makes the attach fail.
func (c Shells) markErrorUnlessStopped(ctx context.Context, shellID string) {
	if sh, ok := c.state.registry.Get(shellID); ok && sh.Status == ShellStatusStopped {
		return
	}
	c.setShellStatus(ctx, shellID, ShellStatusError, nil)
}

// setShellStatus updates in-memory Shell.Status and persists to ent.
func (c Shells) setShellStatus(ctx context.Context, shellID string, status ShellStatus, exitCode *int) {
	c.state.registry.UpdateStatus(shellID, status, exitCode)

	if c.state.repo != nil {
		if err := c.state.repo.UpdateShellStatus(ctx, shellID, string(status), exitCode); err != nil {
			log.Warn("setShellStatus: failed to persist", "shell", shellID, "err", err)
		}
	}
}

// StopShell stops a running shell by setting status first (stop-while-streaming guard),
// then closing the handle.
func (c Shells) StopShell(ctx context.Context, shellID string) error {
	// Atomically mark stopped before closing PTY so watchShellExit treats the
	// read error as a clean stop (not a crash).
	updated := c.state.registry.UpdateStatus(shellID, ShellStatusStopped, nil)
	if !updated {
		return fmt.Errorf("StopShell: shell %q not found", shellID)
	}

	_, handle, _ := c.state.registry.GetBoth(shellID)
	if handle != nil {
		if err := handle.Close(); err != nil {
			log.Warn("StopShell: handle.Close error", "shell", shellID, "err", err)
		}
	}

	if c.state.repo != nil {
		if err := c.state.repo.UpdateShellStatus(ctx, shellID, string(ShellStatusStopped), nil); err != nil {
			log.Warn("StopShell: failed to persist status", "shell", shellID, "err", err)
		}
	}
	return nil
}

// RestartShell stops a shell (if running) and relaunches it with the same command and workdir.
func (c Shells) RestartShell(ctx context.Context, shellID string) error {
	c.state.spawnMu.Lock()
	defer c.state.spawnMu.Unlock()
	if c.state.closed {
		return fmt.Errorf("RestartShell: %w", errSessionDestroyed)
	}
	sh, ok := c.state.registry.Get(shellID)
	if !ok {
		return fmt.Errorf("RestartShell: shell %q not found", shellID)
	}
	command := sh.Command
	// Checked again: the stored directory may predate this rule or no longer qualify.
	// Done before stopping, so a refused restart leaves the running shell alone.
	workDir, err := c.workingDirFor(sh.WorkingDir)
	if err != nil {
		return fmt.Errorf("RestartShell: %w", err)
	}
	exitCh := make(chan struct{})
	watcherDone := make(chan struct{})

	// Stop if currently running.
	if err := c.StopShell(ctx, shellID); err != nil {
		log.Warn("RestartShell: StopShell failed (may already be stopped)", "shell", shellID, "err", err)
	}
	// The old watcher must finish first, or it reports its EOF against the new shell.
	waitForWatcher(shellID, sh.watcherDone, restartWatcherWait)

	// Build a new sibling session name (reuse same shell ID so ent FK survives).
	newSessionName := c.shellTmuxSessionName(shellID)
	handle := c.newHandle(newSessionName)
	if err := handle.Spawn(workDir, command); err != nil {
		return fmt.Errorf("RestartShell: spawn failed: %w", err)
	}

	c.state.registry.UpdateForRestart(shellID, handle, newSessionName, exitCh, watcherDone)

	// Persist restart.
	if c.state.repo != nil {
		if err := c.state.repo.UpdateShellStatus(ctx, shellID, string(ShellStatusRunning), nil); err != nil {
			log.Warn("RestartShell: failed to persist running status", "shell", shellID, "err", err)
		}
	}

	// Launch new exit watcher, detached from the request like SpawnShell's.
	c.state.wgAdd(1)
	go c.watchShellExit(context.WithoutCancel(ctx), shellID, handle, exitCh, watcherDone)

	return nil
}

// restartWatcherWait bounds RestartShell's wait for the old watcher, which it spends holding
// spawnMu; Destroy's shell stop queues behind that mutex within a 5s chain budget.
const restartWatcherWait = 2 * time.Second

// deleteWatcherWait bounds DeleteShell's wait; it holds no lock meanwhile.
const deleteWatcherWait = 6 * time.Second

// waitForWatcher waits, up to timeout, for a shell's exit watcher; nil means it has none.
func waitForWatcher(shellID string, done <-chan struct{}, timeout time.Duration) {
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
		log.Warn("timeout waiting for shell watcher to drain", "shell", shellID)
	}
}

// StopAll stops every shell of the session and refuses later spawns. It is for destroying the
// session; it also closes persisted running shells that were never reconciled into memory. It is
// single-flight and idempotent: concurrent calls queue on spawnMu, and once one has finished
// the rest return at once, until Reopen. The persisted rows are read before anything is
// stopped, so a caller that deletes the session's row soon after still finds them.
func (c Shells) StopAll(ctx context.Context) {
	// Read before waiting for spawnMu, which a RestartShell can hold for seconds: a caller that
	// stops waiting and deletes the rows must still have them stopped.
	epoch := c.state.epoch.Load()
	if h := c.state.hooks.afterStopAllEpoch; h != nil {
		h()
	}
	persisted := c.persistedForStop(ctx)
	c.state.spawnMu.Lock()
	defer c.state.spawnMu.Unlock()
	if c.state.allStopped || c.state.epoch.Load() != epoch {
		return
	}
	c.state.closed = true

	inMemory := map[string]bool{}
	for _, sh := range c.state.registry.List() {
		inMemory[sh.ID] = true
		if sh.Status == ShellStatusRunning {
			if err := c.StopShell(ctx, sh.ID); err != nil {
				log.Warn("StopAll: failed to stop shell", "session", c.host.Title(), "shell", sh.ID, "err", err)
			}
		} else if handle, ok := c.state.registry.GetHandle(sh.ID); ok && handle != nil {
			// An exited shell can leave its tmux session behind; usually it is already gone.
			if err := handle.Close(); err != nil {
				log.Debug("StopAll: closing exited shell", "session", c.host.Title(), "shell", sh.ID, "err", err)
			}
		}
	}
	c.closePersisted(ctx, persisted, inMemory)
	c.state.allStopped = true
}

// CloseIf refuses new shells without stopping the running ones, for undoing a reopen whose
// restart failed. commit runs under spawnMu first and decides: it returns false to leave the shells
// as they are. It reports whether the shells were closed.
func (c Shells) CloseIf(commit func() bool) bool {
	c.state.spawnMu.Lock()
	defer c.state.spawnMu.Unlock()
	if !commit() {
		return false
	}
	c.state.closed = true
	c.state.allStopped = false
	return true
}

// Reopen lets a session that StopAll closed run shells again.
func (c Shells) Reopen() {
	c.ReopenIf(func() bool { return true })
}

// ReopenIf is Reopen for a record that was killed but kept and is restarted on purpose. commit
// runs under spawnMu and decides, so the lifecycle check and the shells' state change are one
// step that a Destroy (whose StopAll also takes spawnMu) cannot interleave with: it returns false
// to refuse. It reports whether the shells were reopened.
func (c Shells) ReopenIf(commit func() bool) bool {
	c.state.spawnMu.Lock()
	defer c.state.spawnMu.Unlock()
	if h := c.state.hooks.afterReopenLock; h != nil {
		h()
	}
	if !commit() {
		return false
	}
	c.state.closed = false
	c.state.allStopped = false
	c.state.epoch.Add(1)   // a StopAll already waiting for spawnMu belongs to the kill this undid
	c.state.listGen.Add(1) // the cached listing (if any) now belongs to an older generation and is ignored
	return true
}

// persistedForStop returns the running persisted shells for StopAll, listing them once until
// Reopen: concurrent and repeat calls reuse the first listing, and a failed listing is retried.
// Waiting for a listing in flight honours ctx.
func (c Shells) persistedForStop(ctx context.Context) []domain.ShellData {
	if err := c.state.listLock.lock(ctx); err != nil {
		return nil
	}
	defer c.state.listLock.unlock()
	gen := c.state.listGen.Load()
	if c.state.stopListed && c.state.stopGen == gen {
		return c.state.stopRows
	}
	rows, ok := c.runningPersisted(ctx)
	if ok && c.state.listGen.Load() == gen {
		c.state.stopRows, c.state.stopListed, c.state.stopGen = rows, true, gen
	}
	return rows
}

// PrepareStop reads the persisted running shells that the next StopAll will stop. A caller that
// bounds StopAll and then deletes the session's row calls it first and waits for it, because the
// rows are found through that row.
func (c Shells) PrepareStop(ctx context.Context) {
	c.persistedForStop(ctx)
}

// UseListedForStop makes StopAll stop these rows (the session's running shells, read earlier,
// while the session row still existed) instead of listing them itself.
//
// gen is the reopen generation the rows were read in (FreshGeneration for a session that has never
// been reopened, such as one just rebuilt from its record). Rows from before a committed reopen are
// not handed over: they describe a session that no longer exists.
func (c Shells) UseListedForStop(ctx context.Context, rows []domain.ShellData, gen uint64) {
	if c.state.listLock.lock(ctx) != nil {
		return
	}
	defer c.state.listLock.unlock()
	c.state.stopRows, c.state.stopListed, c.state.stopGen = rows, true, gen
}

// FreshGeneration is the reopen generation of shells that have never been reopened.
const FreshGeneration uint64 = 0

// ctxLock is a mutex whose wait can be abandoned. The zero value is ready to use.
type ctxLock struct {
	once sync.Once
	ch   chan struct{}
}

func (l *ctxLock) sem() chan struct{} {
	l.once.Do(func() { l.ch = make(chan struct{}, 1) })
	return l.ch
}

func (l *ctxLock) lock(ctx context.Context) error {
	select {
	case l.sem() <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *ctxLock) unlock() { <-l.sem() }

// runningPersisted lists the repository's running shells of this session; ok is false when the
// listing failed. Rows are matched on the session's UUID as well as its title, so a same-title
// session created later keeps its own.
func (c Shells) runningPersisted(ctx context.Context) (running []domain.ShellData, ok bool) {
	if c.state.repo == nil {
		return nil, true
	}
	rows, err := c.state.repo.ListShellsForSession(ctx, c.host.Title(), c.host.SessionUUID())
	if err != nil {
		log.Warn("StopAll: failed to list shells", "session", c.host.Title(), "err", err)
		return nil, false
	}
	for _, row := range rows {
		if row.Status == string(ShellStatusRunning) {
			running = append(running, row)
		}
	}
	return running, true
}

// closePersisted closes the persisted running shells that are not already in memory.
func (c Shells) closePersisted(ctx context.Context, rows []domain.ShellData, skip map[string]bool) {
	for _, row := range rows {
		if skip[row.ID] {
			continue
		}
		if err := c.newHandle(row.TmuxSessionName).Close(); err != nil {
			log.Warn("StopAll: failed to close shell", "shell", row.ID, "err", err)
		}
		if err := c.state.repo.UpdateShellStatus(ctx, row.ID, string(ShellStatusStopped), nil); err != nil {
			log.Warn("StopAll: failed to persist status", "shell", row.ID, "err", err)
		}
	}
}

// GetShellPTYReader returns the PTY for streaming shell output.
// Lazily attaches if not yet attached (ADR-3: lazy PTY attach).
func (c Shells) GetShellPTYReader(shellID string) (*os.File, error) {
	sh, handle, ok := c.state.registry.GetBoth(shellID)
	if !ok {
		return nil, fmt.Errorf("GetShellPTYReader: shell %q not found", shellID)
	}
	if sh.Status == ShellStatusStopped || sh.Status == ShellStatusError {
		return nil, ErrShellStopped
	}
	if handle == nil {
		return nil, fmt.Errorf("GetShellPTYReader: no handle for shell %q", shellID)
	}

	// Lazily attach if not yet attached.
	if err := handle.Attach(); err != nil {
		return nil, fmt.Errorf("GetShellPTYReader: attach failed: %w", err)
	}
	return handle.GetPTY()
}

// GetShellExitCh returns a channel that is closed when the shell exits.
// Multiple callers can select on it without coordination (closed-channel fan-out).
func (c Shells) GetShellExitCh(shellID string) (<-chan struct{}, bool) {
	sh, ok := c.state.registry.Get(shellID)
	if !ok {
		return nil, false
	}
	return sh.exitCh, true
}

// AddShellInMemory registers a pre-built Shell directly into the in-memory registry without
// spawning a tmux process. Used by ReconcileShells and by tests that need to inject shells
// into a session without going through the full SpawnShell / tmux path.
func (c Shells) AddShellInMemory(sh *Shell) {
	if sh == nil {
		return
	}
	if c.state.registry == nil {
		c.state.registry = newShellRegistry()
	}
	c.state.registry.AddStopped(sh)
}

// ListShellsInMemory returns in-memory shells sorted by OrderIndex.
func (c Shells) ListShellsInMemory() []*Shell {
	return c.state.registry.List()
}

// DeleteShell stops a shell (if running), waits for active handlers to drain, then
// removes it from memory and the database.
func (c Shells) DeleteShell(ctx context.Context, shellID string) error {
	// Snapshot watcherDone before stopping so we can wait on this shell's goroutine only.
	sh, _ := c.state.registry.Get(shellID)

	// Stop first to trigger PTY EOF and allow watchShellExit to return.
	_ = c.StopShell(ctx, shellID)

	// Wait for this shell's watcher goroutine to finish before removing from the map.
	if sh != nil {
		waitForWatcher(shellID, sh.watcherDone, deleteWatcherWait)
	}

	c.state.registry.Remove(shellID)

	if c.state.repo != nil {
		if err := c.state.repo.DeleteShell(ctx, shellID); err != nil {
			log.Warn("DeleteShell: failed to delete from db", "shell", shellID, "err", err)
		}
	}
	return nil
}

// ReconcileShells is called after a session is loaded from ent on startup.
// It queries ent for shells marked "running" and checks whether their sibling tmux
// sessions still exist. Live sessions are rebuilt in memory (without PTY attach — lazy).
// Dead sessions are marked stopped in ent.
//
// The map lock is never held during I/O: all subprocess calls and DB writes happen
// outside any map operation; each final map insert is an independent Store call that
// holds only the bucket lock for nanoseconds.
func (c Shells) ReconcileShells(ctx context.Context) {
	if c.state.repo == nil {
		return
	}
	dbShells, err := c.state.repo.ListShells(ctx, c.host.Title())
	if err != nil {
		log.Warn("ReconcileShells: failed to list shells", "session", c.host.Title(), "err", err)
		return
	}
	if len(dbShells) == 0 {
		return
	}

	// preparedShell holds all pre-computed state for one reconcile entry.
	type preparedShell struct {
		dbShell     domain.ShellData
		handle      *tmux.ShellTmuxHandle
		alive       bool // DoesSessionExist result; only meaningful when status=Running
		exitCh      chan struct{}
		watcherDone chan struct{}
	}

	// Phase 1 (no lock): create handles and probe subprocess existence for running shells.
	prepared := make([]preparedShell, len(dbShells))
	for idx, dbShell := range dbShells {
		handle := c.newHandle(dbShell.TmuxSessionName)
		exitCh := make(chan struct{})
		watcherDone := make(chan struct{})
		var alive bool
		if dbShell.Status == string(ShellStatusRunning) {
			alive = handle.DoesSessionExist()
		}
		prepared[idx] = preparedShell{dbShell, handle, alive, exitCh, watcherDone}
	}

	// Phase 2 (no lock): persist stopped status for running shells whose tmux session vanished.
	for _, e := range prepared {
		if e.dbShell.Status == string(ShellStatusRunning) && !e.alive {
			log.Info("ReconcileShells: shell tmux session missing, marking stopped", "session", c.host.Title(), "shell", e.dbShell.ID)
			close(e.exitCh)
			if updateErr := c.state.repo.UpdateShellStatus(ctx, e.dbShell.ID, string(ShellStatusStopped), nil); updateErr != nil {
				log.Warn("ReconcileShells: failed to update status", "shell", e.dbShell.ID, "err", updateErr)
			}
		}
	}

	// Phase 3: register shells in the concurrent map. Each Store holds only a single
	// bucket lock for nanoseconds — no I/O, no goroutines launched yet.
	type watcherLaunch struct {
		shellID     string
		handle      *tmux.ShellTmuxHandle
		exitCh      chan struct{}
		watcherDone chan struct{}
	}
	var watchers []watcherLaunch

	for _, e := range prepared {
		if e.dbShell.Status == string(ShellStatusRunning) {
			if e.alive {
				sh := &Shell{
					ID:              e.dbShell.ID,
					Name:            e.dbShell.Name,
					Command:         e.dbShell.Command,
					WorkingDir:      e.dbShell.WorkingDir,
					TmuxSessionName: e.dbShell.TmuxSessionName,
					Status:          ShellStatusRunning,
					OrderIndex:      e.dbShell.OrderIndex,
					StartedAt:       e.dbShell.StartedAt,
					exitCh:          e.exitCh,
					watcherDone:     e.watcherDone,
				}
				c.state.registry.Add(sh, e.handle)
				watchers = append(watchers, watcherLaunch{e.dbShell.ID, e.handle, e.exitCh, e.watcherDone})
				log.Info("ReconcileShells: restored running shell", "session", c.host.Title(), "shell", e.dbShell.ID)
			}
			// dead case: exitCh already closed and DB already updated in Phase 2; no map entry.
		} else {
			// Already stopped/error: rebuild read-only in-memory entry with closed exitCh.
			close(e.exitCh)
			exitCode := 0
			if e.dbShell.ExitCode != nil {
				exitCode = *e.dbShell.ExitCode
			}
			sh := &Shell{
				ID:              e.dbShell.ID,
				Name:            e.dbShell.Name,
				Command:         e.dbShell.Command,
				WorkingDir:      e.dbShell.WorkingDir,
				TmuxSessionName: e.dbShell.TmuxSessionName,
				Status:          ShellStatus(e.dbShell.Status),
				ExitCode:        exitCode,
				OrderIndex:      e.dbShell.OrderIndex,
				StartedAt:       e.dbShell.StartedAt,
				exitCh:          e.exitCh,
			}
			c.state.registry.AddStopped(sh)
		}
	}

	// Phase 4 (post-map): launch watcher goroutines for restored running shells.
	for _, w := range watchers {
		c.state.wgAdd(1)
		go c.watchShellExit(context.WithoutCancel(ctx), w.shellID, w.handle, w.exitCh, w.watcherDone)
	}
}

// testHooks are run at fixed points of StopAll and ReopenIf so tests can order their interleavings.
type testHooks struct {
	afterStopAllEpoch func() // StopAll, right after it read the epoch
	afterReopenLock   func() // ReopenIf, holding spawnMu, before its commit
}

// SetHooksForTest installs hooks that run in StopAll after it reads the reopen epoch and in
// ReopenIf after it takes spawnMu (before its commit). Call before any concurrent use. Test-only.
func (s *State) SetHooksForTest(afterStopAllEpoch, afterReopenLock func()) {
	s.hooks = testHooks{afterStopAllEpoch: afterStopAllEpoch, afterReopenLock: afterReopenLock}
}
