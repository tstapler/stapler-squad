package tmux

import "github.com/linkdata/deadlock"

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"golang.org/x/sync/singleflight"
)

const ProgramClaude = "claude"

const ProgramAider = "aider"
const ProgramGemini = "gemini"

// defaultAttachCols/Rows are the initial PTY dimensions used before the real browser
// size is known. They are also the fallback if no client has ever connected.
const defaultAttachCols = 220
const defaultAttachRows = 50

// StartDirArg escapes dir for tmux's -c, which expands formats such as #{HOME}.
func StartDirArg(dir string) string { return strings.ReplaceAll(dir, "#", "##") }

// sizedNewSessionArgs builds "new-session ... command ; resize-window ; set-option -u window-size".
// Version-specific: tmux 3.4 sizes a new window from another attached client (possibly 10x6),
// ignoring -x/-y, and the reflow on the first wide attach can erase early output. 3.6a honors
// -x/-y. On 3.4 a program can still read the old size if it starts before the resize reaches it.
// A failure after new-session leaves the session running command (see isDuplicateSession).
func sizedNewSessionArgs(session, workDir string, flags []string, command ...string) []string {
	cols, rows := strconv.Itoa(defaultAttachCols), strconv.Itoa(defaultAttachRows)
	args := append([]string{"new-session", "-d", "-s", session, "-x", cols, "-y", rows}, flags...)
	args = append(append(args, "-c", StartDirArg(workDir)), command...)
	return append(args,
		";", "resize-window", "-t", session, "-x", cols, "-y", rows,
		";", "set-option", "-w", "-t", session, "-u", "window-size")
}

// sessionKnownAbsent runs a has-session command and reports true only when tmux positively says
// there is no such session. A timeout or any other failure is unknown, never "absent".
func sessionKnownAbsent(e executor.Executor, hasSession *exec.Cmd) bool {
	out, err := e.CombinedOutput(hasSession)
	return err != nil && (strings.Contains(string(out), "can't find session") || serverNotRunning(out))
}

// isDuplicateSession reports that new-session refused the name, so the session is not ours to kill.
func isDuplicateSession(stderr string) bool {
	return strings.Contains(stderr, "duplicate session")
}

// runCapturingStderr runs cmd with stderr in a scratch file, not a pipe: "new-session -d" forks a
// server that inherits the fds, so a buffer capture would wait forever for EOF.
func runCapturingStderr(cmd *exec.Cmd, run func() error) (string, error) {
	file, tmpErr := os.CreateTemp("", "tmux-new-session-stderr-*")
	if tmpErr != nil {
		return "", run()
	}
	defer os.Remove(file.Name())
	defer file.Close()
	cmd.Stderr = file
	err := run()
	data, _ := os.ReadFile(file.Name())
	return strings.TrimSpace(string(data)), err
}

// TmuxSession represents a managed tmux session
type TmuxSession struct {
	// Initialized by NewTmuxSession
	//
	// The name of the tmux session and the sanitized name used for tmux commands.
	sanitizedName string
	program       string
	// serverSocket is the tmux server socket name for isolation (used with -L flag)
	// If empty, uses the default tmux server. For complete isolation (e.g., testing),
	// set to a unique value like "test" or "teatest_123" to create separate tmux servers.
	serverSocket string
	// ptyFactory is used to create a PTY for the tmux session.
	ptyFactory PtyFactory
	// cmdExec is used to execute commands in the tmux session.
	cmdExec executor.Executor
	// runner is the CommandRunner execution seam for the direct
	// safeexec.CommandContext call sites in this file that are NOT already
	// routed through cmdExec (see ADR-002). Defaults to LocalRunner{} via
	// commandRunner() below when unset (e.g. a struct literal built directly
	// in a test), so every existing construction path keeps working
	// unchanged. Phase 2 (SSH remote workspaces) swaps this at construction
	// time for a remote-backed implementation.
	runner CommandRunner

	// Initialized by Start or Restore
	//
	// ptmx is a PTY is running the tmux attach command. This can be resized to change the
	// stdout dimensions of the tmux pane. On detach, we close it and set a new one.
	// This should never be nil.
	ptmx *os.File
	// attachCmd is the tmux attach-session process that owns the PTY
	// CRITICAL: Must be killed when closing PTY to prevent orphaned processes
	attachCmd *exec.Cmd
	// attachCmdWaitOnce guards attachCmd.Wait() so it is called exactly once
	// across closePTYAndAttachCmd and the diagnostic goroutine in RestoreWithWorkDir.
	// Reset to a new *sync.Once each time a new attachCmd is assigned.
	attachCmdWaitOnce *sync.Once
	// ptmxMu guards the PTY triple (ptmx, attachCmd, attachCmdWaitOnce) plus the
	// generation/closed fields below that make install races safe. Leaf lock: never
	// acquire while already holding controlModeSubMu, controlModeStartMu, cmdSendMu, or
	// recoveryMu; detachMutex is the only lock ever held across it (outer -> inner, never
	// reversed). Full lock-order proof: ADR-001 (project_plans/tmux-ptmx-race-fix/decisions/ADR-001-deadlock-mutex-for-ptmx-triple.md).
	ptmxMu deadlock.Mutex
	// ptyGen is bumped on every PTY triple change (install or clear). AttachToExisting/
	// RestoreWithWorkDir snapshot it before their blocking Start() call and pass it to
	// tryInstallPTYTriple, so a concurrent installer or Close() is detected instead of
	// silently overwritten. Guarded by ptmxMu.
	ptyGen uint64
	// ptyClosed is set true by Close() and never reset. Once true, tryInstallPTYTriple
	// permanently refuses to install a new PTY triple -- a late-arriving
	// AttachToExisting()/RestoreWithWorkDir() PTY racing a concurrent Close() must be
	// torn down, not installed after teardown already ran. Guarded by ptmxMu.
	ptyClosed bool
	// monitor monitors the tmux pane content and sends signals to the UI when it's status
	// changes. atomic.Pointer, not a plain field: Start/RestoreWithWorkDir/AttachToExisting
	// can now run concurrently for the same session (surfaced by
	// TestAttachToExisting_ConcurrentCalls_ExactlyOnePTYSurvives), so a plain field write
	// here would itself be a data race even with the PTY triple fixed.
	monitor atomic.Pointer[statusMonitor]
	// bannerFilter detects and filters tmux status line banners from terminal output
	bannerFilter *BannerFilter

	// Initialized by Attach
	// Deinitilaized by Detach
	//
	// Channel to be closed at the very end of detaching. Used to signal callers.
	attachCh chan struct{}
	// While attached, we use some goroutines to manage the window size and stdin/stdout. This stuff
	// is used to terminate them on Detach. We don't want them to outlive the attached window.
	ctx    context.Context
	cancel func()
	wg     *sync.WaitGroup
	// External window size channel for IntelliJ terminal compatibility
	externalResizeCh chan windowSize

	// Detach synchronization to prevent race conditions
	detachMutex deadlock.Mutex
	detaching   bool

	// registry is an optional SessionExistenceChecker backed by the server-level
	// control-mode event stream. When healthy, DoesSessionExist queries it directly
	// instead of forking a tmux subprocess. Nil means use the exec fallback.
	registry SessionExistenceChecker
	// registryExplicit is set to true by WithRegistry so that newTmuxSessionWithSocket
	// knows to skip the GetServerRegistry call.  Without this flag, GetServerRegistry
	// would always start a reconnect loop even when the caller intends to use nil.
	registryExplicit bool

	// extraEnv holds KEY=VALUE pairs injected via -e flags in the new-session command.
	extraEnv []string

	// registryKey is the key used to register this session's circuit breaker executor
	// in the global registry. Stored here so Close() can unregister it on teardown.
	registryKey string

	// lastKnownCols/Rows hold the terminal dimensions from the most recent successful
	// resize. Used to pre-size new PTY attach connections (via attach-session -x/-y)
	// so the tmux session immediately reflects the correct browser window size on
	// reconnect rather than starting at the tmux default of 80×24.
	lastKnownCols atomic.Int32
	lastKnownRows atomic.Int32

	// Session existence caching — lock-free via atomic.Value snapshot.
	// existsSF coalesces concurrent subprocess calls so only one list-sessions
	// runs at a time; no lock is held during the subprocess.
	existsCache    atomic.Value       // stores existsCacheState; zero value = cache invalid
	existsSF       singleflight.Group //nolint:exhaustruct
	existsCacheTTL time.Duration      // read-only after construction

	// recreateMu serializes RestoreWithWorkDir's "does the session still
	// exist, and if not, recreate it" decision so two concurrent callers
	// (e.g. ensureHubBackendAlive and ensureControlModeStarted both racing to
	// restore the same instance) can't both observe "session missing" and
	// both spawn a replacement `new-session`. It intentionally guards only
	// that decide-and-maybe-create prefix of RestoreWithWorkDir, not the PTY
	// attach that follows -- that part already has its own concurrency-safe
	// CAS design (see ptyGen/tryInstallPTYTriple) and must keep running
	// concurrently for AttachToExisting/RestoreWithWorkDir callers.
	recreateMu sync.Mutex

	// programProviderFunc, when set, supplies the command RestoreWithWorkDir
	// uses to relaunch a session it has confirmed is truly gone, instead of
	// the `program` field frozen at construction time. A relaunch needs the
	// CURRENT command (e.g. --resume with whatever conversation UUID is now
	// current, not whichever was current when this TmuxSession was first
	// built) -- see launchProgram's doc comment. Nil for every construction
	// site that doesn't opt in via WithProgramProvider, which keeps using
	// the frozen `program` string (pre-fix behavior, unchanged).
	programProviderFunc func() launchcmd.LaunchCommand

	// programKind selects agent-specific prompt detection; fixed at construction.
	programKind ProgramKind

	// priorProcessAliveFunc and killPriorProcessFunc implement the guard
	// RestoreWithWorkDir runs before concluding a fresh `new-session` is
	// safe once it has confirmed tmux itself has no record of this session:
	// that is NOT the same as the process tmux originally launched being
	// dead -- if the tmux server was killed/restarted out from under it, the
	// child process can survive as an orphan and keep running (and keep
	// writing its own transcript) even though `tmux has-session` now fails.
	// Relaunching unconditionally in that case produces two live processes
	// writing two competing transcripts (2026-09-12 incident). Both nil
	// (the default for every construction site that doesn't opt in via
	// WithOrphanProcessGuard) disables the guard entirely.
	priorProcessAliveFunc func() bool
	killPriorProcessFunc  func() error

	// noCacheSF coalesces concurrent DoesSessionExistNoCache callers (health
	// checker, hibernation sweeper, session-create retry loop, bulk restore,
	// etc.) into a single in-flight subprocess. NoCache intentionally skips
	// existsCache/existsSF for freshness, but with no coalescing at all here,
	// every concurrent caller spawned its own tmux subprocess against an
	// already-serialized single-threaded server — this preserves the
	// always-fresh contract (no TTL) while still collapsing duplicates.
	noCacheSF singleflight.Group //nolint:exhaustruct

	// Control mode streaming infrastructure (replaces pipe-pane + FIFO)
	controlModeCmd *exec.Cmd // tmux -C attach process (LOCAL only -- nil for a remote-backed CM connection; existing tests construct fake *exec.Cmd values directly against this field, so its type/zero-value semantics are unchanged by Epic 4.4)
	// controlModeRemoteProc holds SSH-channel-backed teardown state for a
	// remote control-mode connection (StartControlMode's IsRemote() branch,
	// ssh-remote-workspaces Phase 4, Task 4.4.1c). Exactly one of
	// controlModeCmd/controlModeRemoteProc is non-nil while control mode is
	// running; both nil when it is not. Kept as a separate field rather than
	// retyping controlModeCmd so every pre-existing local-only test that
	// pokes controlModeCmd directly (control_mode_refcount_test.go,
	// kill_orphaned_control_mode_clients_test.go) keeps compiling and passing
	// unmodified.
	controlModeRemoteProc *remoteControlModeProc
	controlModeStdout     io.ReadCloser  // stdout pipe for control mode notifications
	controlModeStdin      io.WriteCloser // stdin pipe for control mode commands
	controlModeDone       chan struct{}  // Signal channel for control mode termination
	// controlModeSubscribers holds one record per WebSocket client currently
	// eligible to receive broadcasts (attached or draining), tracking each
	// subscriber's position in the send/teardown lifecycle as a single state
	// machine (BUG-101) -- see controlModeSubscriber and
	// transitionSubscriberLocked in control_mode.go, which owns both this and
	// controlModeClosingSubscribers below. This replaces what used to be
	// three independently-guarded fields (the subscriber map itself, a
	// slowSendInFlight map, and a pendingCloseAfterDrain map), each added by
	// a separate historical fix.
	controlModeSubscribers map[string]*controlModeSubscriber
	// controlModeClosingSubscribers holds the channel for a subscriber whose
	// close was decided while a drainSlowSubscriber goroutine still held a
	// blocking send on it -- see transitionSubscriberLocked's doc comment for
	// why this can't just be a field on controlModeSubscriber's entry.
	controlModeClosingSubscribers map[string]chan []byte
	controlModeSubMu              sync.RWMutex // Protects controlModeSubscribers, controlModeClosingSubscribers, controlModeExited, pendingCmds, controlModeRefCount, controlModeCmd, and controlModeRemoteProc
	controlModeExited             bool         // True after readControlModeOutput exits; new subscribers get pre-closed channel
	controlModeStartMu            sync.Mutex   // Serializes Start/Stop so only one process starts at a time
	controlModeRefCount           int          // Number of active Start/Stop pairs; protected by controlModeSubMu

	// Control mode command dispatch — priority queue
	// A dedicated sender goroutine owns the stdin write path so that high-priority
	// requests (interactive user input) always jump ahead of low-priority ones
	// (background polling, resize, capture-pane). The goroutine drains highPriSendCh
	// before touching normPriSendCh.
	highPriSendCh  highPrioritySendCh   // user send-keys — processed before normPriSendCh
	normPriSendCh  normalPrioritySendCh // background commands (polling, resize, capture-pane)
	cmSenderExited chan struct{}        // closed when runCMSender exits; lets StopControlMode know stdin is safe to close
	cmdSendMu      deadlock.Mutex       // guards stdin-close in StopControlMode vs sender goroutine writes
	pendingCmds    []chan cmdResult     // FIFO of pending response channels; protected by controlModeSubMu
	cmdBodyBuf     strings.Builder      // body accumulator between %begin and %end; reader goroutine only
	curCmdCh       chan cmdResult       // current in-flight response channel; reader goroutine only
	inCmdResp      bool                 // true while inside a %begin/%end block; reader goroutine only

	// Exit detection: fired when the session exits unexpectedly (not via StopControlMode).
	// onExit is called at most once until ResetExitOnce re-arms it (guarded by exitReported).
	// intentionalStop marks a Close(); StopControlMode shows in its closed doneCh instead.
	// Must not be called while mu (on the owning Instance) is held.
	onExit          func(reason string)
	exitReported    atomic.Bool
	intentionalStop atomic.Bool

	// ExtraEnv holds additional KEY=VALUE pairs to pass as -e flags to tmux new-session.
	// Used to inject per-session environment variables such as DISPLAY for VNC support.
	ExtraEnv []string
}

// windowSize represents terminal dimensions from external sources (like BubbleTea)
type windowSize struct {
	cols int
	rows int
}

const TmuxPrefix = "staplersquad_"
const LegacyTmuxPrefix = "claudesquad_"

// Timeout and interval constants for session lifecycle operations.
const (
	sessionExistsTimeout        = 3 * time.Second
	sessionExistsNoCacheTimeout = 5 * time.Second
	existsCacheDefaultTTL       = 5 * time.Second // registry fast-path is push-based; this is only the subprocess fallback
	sessionCreateTimeoutDefault = 10 * time.Second
	// killSessionTimeout bounds Close()'s "tmux kill-session" subprocess so a
	// hung tmux server can't block callers (e.g. Instance.Destroy(), and in
	// turn SessionService.DeleteSession's cleanup goroutine) indefinitely.
	// Matches KillTmuxSessionByTitle's existing 5s cap in server/services.
	killSessionTimeout = 5 * time.Second
	// killSessionConfirmTimeout bounds Close()'s post-kill poll for the
	// tmux server to actually stop reporting the session in `list-sessions`.
	// `tmux kill-session` returning (even with exit code 1, "already gone")
	// is not synchronous with the server's own session-table update -- a
	// `list-sessions` issued immediately after can still report the session
	// for a few milliseconds. Without this wait, TmuxAlive() checked right
	// after KillSession() returns can observe a stale "true" (see
	// session_restart_test.go's HealthCheckerAutoRestart, which failed
	// deterministically until this was added -- confirmed via instrumented
	// runs showing a fresh, uncached list-sessions subprocess still
	// returning the session immediately after kill-session completed).
	killSessionConfirmTimeout = 2 * time.Second
	sessionPollInitialDelay   = 5 * time.Millisecond
	// sessionPollMaxDelay bounds the poll loop's exponential backoff below.
	// Previously capped at 50ms, which -- once ramped up after ~4 doublings
	// (~75ms) -- spawns a real `tmux list-sessions` subprocess (via
	// DoesSessionExistNoCache) roughly every 50ms for the rest of the
	// sessionCreateTimeout window: up to ~600 subprocess forks over a 30s
	// CI-widened timeout. Each of those is itself gated CPU/scheduling work
	// competing with the very tmux-server fork/exec it's waiting on, on the
	// same CPU-starved runner diagnosed as this loop's root timeout cause
	// (see sessionCreateTimeout's doc comment) -- i.e. the poll loop was
	// worsening the exact contention it exists to tolerate. 250ms cuts the
	// worst-case spawn count roughly 5x while staying invisible in the
	// common case, where the session is already visible within the first
	// few (5/10/20/40/80/160ms) low-delay iterations.
	sessionPollMaxDelay = 250 * time.Millisecond
)

// sessionCreateTimeout is sessionCreateTimeoutDefault unless overridden via
// STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS (unset/invalid -> default, no
// production behavior change). Exists for CI specifically: even with a
// per-test isolated tmux -L server (NewTmuxSessionWithServerSocket), a brand
// new server still has to fork and become responsive within this budget, and
// a fully-loaded CI runner (many packages' -race suites competing for CPU)
// can occasionally exceed 10s just on scheduling delay, not lock contention
// -- confirmed via TestCommitImportExternalSession_PersistsAndLinksAndSuspends_
// When_StartAndSuspendSucceed failing deterministically twice in the same CI
// run (Makefile's own coverage-then-verbose-rerun fallback) even after socket
// isolation removed cross-test contention as a cause. A var (not const) so
// it's computed once at package init, ponytail: global var read at init,
// per-process override only -- add a setter if a future caller needs to vary
// it mid-process.
var sessionCreateTimeout = func() time.Duration {
	if raw := os.Getenv("STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS"); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return sessionCreateTimeoutDefault
}()

var whiteSpaceRegex = regexp.MustCompile(`\s+`)

// nonSafeTmuxNameChar matches any character outside the ASCII-safe set for a
// tmux session name: letters, digits, underscore, hyphen. Investigated
// 2026-09-10: a workflow-fired session titled with a " <em dash> " separator
// (e.g. "PR Code Review — 2026-09-10 12:03") deterministically failed to
// start -- `tmux new-session -s <name-with-em-dash>` itself reported success
// and t.sanitizedName kept the em dash throughout, but a `tmux list-sessions`
// moments later, on the same socket, only ever showed the
// underscore-substituted form (confirmed byte-for-byte via a temporary debug
// dump of the raw list-sessions output). The exact transformation point was
// never pinned down -- tmux new-session and list-sessions were each
// independently confirmed, in isolation, to round-trip a raw em dash
// correctly, so something specific to this codebase's fuller invocation
// (many -e flags, -c, the actual program string) is responsible. Every
// ASCII-only session name in this app's history has round-tripped correctly,
// so this strips non-ASCII rather than chasing the exact transformation
// point further. Same normalization tmux session names already get for "."
// and ":" below, just widened to every character outside the safe set.
var nonSafeTmuxNameChar = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// existsCacheState is the immutable snapshot stored in TmuxSession.existsCache.
type existsCacheState struct {
	exists bool
	time   time.Time
}

// recoveryMu and recoveryInFlight guard against concurrent tmux server recovery attempts.
// When the server dies all sessions detect the failure simultaneously; only one should
// run EnsureServerRunning + ResetAll + CreateKeepaliveSession.
var (
	recoveryMu       deadlock.Mutex
	recoveryInFlight bool
)

// ToStaplerSquadTmuxName converts a string to a valid tmux session name with the default prefix
func ToStaplerSquadTmuxName(str string) string {
	return toStaplerSquadTmuxNameWithPrefix(str, TmuxPrefix)
}

func toStaplerSquadTmuxNameWithPrefix(str string, prefix string) string {
	str = whiteSpaceRegex.ReplaceAllString(str, "")
	str = SafeSessionName(str) // one "_" each, before the next pass collapses runs
	str = nonSafeTmuxNameChar.ReplaceAllString(str, "_")
	return SafeSessionName(prefix) + str
}

var tmuxTargetSyntax = strings.NewReplacer(".", "_", ":", "_")

// SafeSessionName replaces "." and ":", which tmux either renames (3.4, 3.6a) or keeps but
// cannot target (3.8), so the name asked for is the name later commands can address.
func SafeSessionName(name string) string {
	return tmuxTargetSyntax.Replace(name)
}

// SessionName is a sanitized tmux session identifier — the only string form that is
// safe to pass to tmux's "-t" flag. The field is unexported so the only way to obtain
// one outside this package is NewSessionName: holding a SessionName proves the raw
// title has already been through sanitization, so callers never need to re-derive or
// re-sanitize it themselves.
//
// This exists because tmux session names were historically re-derived ad hoc at each
// call site (creation, streaming, approval matching) using slightly different logic,
// which silently drifted out of sync whenever a title contained whitespace (see #162:
// a session was created as "staplersquad_CareerGrowth" but addressed as
// "staplersquad_Career Growth", making it permanently uncontrollable).
type SessionName struct{ value string }

// NewSessionName sanitizes a raw instance title into the tmux session name that was
// (or will be) used to create the session. Always call this instead of concatenating
// prefix+title — it is the single source of truth for the sanitization rules.
func NewSessionName(title, prefix string) SessionName {
	return SessionName{value: toStaplerSquadTmuxNameWithPrefix(title, prefix)}
}

func (n SessionName) String() string { return n.value }

// serverNotRunning returns true if the combined output of a failed tmux command
// indicates the tmux server process is not running (as opposed to a session not found).
// "server exited unexpectedly" is produced by tmux when the client connects to a stale
// socket whose server process is already dead — this is a server-level failure, not a
// per-session one. recoverFromServerFailure re-verifies with a fresh list-sessions before
// restarting, so a transient false positive on a single session won't trigger a restart.
func serverNotRunning(output []byte) bool {
	s := strings.ToLower(string(output))
	return strings.Contains(s, "no server running") ||
		strings.Contains(s, "error connecting to") ||
		strings.Contains(s, "server exited unexpectedly")
}

// SetOnExitCallback registers a function called when the session exits unexpectedly.
// The callback fires at most once per TmuxSession lifetime (guarded by exitReported).
// It is NOT called when StopControlMode() is the cause of the exit.
// The callback must not be called while the owning Instance's mu is held.
func (t *TmuxSession) SetOnExitCallback(fn func(reason string)) {
	t.onExit = fn
}

// reportExit fires onExit once. Not a sync.Once: the callback waits on the instance actor,
// which may call ResetExitOnce meanwhile, and replacing a Once inside its Do is fatal.
// An ignored report leaves the guard armed for the real exit.
func (t *TmuxSession) reportExit(reason string) {
	if t.onExit == nil || t.exitReported.Load() || t.paneStillRunning() {
		return
	}
	if t.exitReported.CompareAndSwap(false, true) {
		t.onExit(reason)
	}
}

// ProgramRunning asks tmux, uncached, whether the program may still be running.
func (t *TmuxSession) ProgramRunning() bool { return t.paneStillRunning() }

// ReattachPTY replaces a PTY client that ended while the program runs. It only ever attaches,
// so a session that has gone stays gone.
func (t *TmuxSession) ReattachPTY() error {
	if err := t.attachPTYAfterRestore(); err != nil {
		return err
	}
	if t.lockedPTMX() == nil {
		return fmt.Errorf("no PTY attached to session '%s'", t.sanitizedName)
	}
	return nil
}

// paneStillRunning asks tmux, uncached, whether the program may still be running: a control
// client can end (detach-client, an SSH drop) while it runs on.
func (t *TmuxSession) paneStillRunning() bool {
	if runner := t.commandRunner(); runner.IsRemote() {
		ctx, cancel := context.WithTimeout(context.Background(), ExistenceCheckTimeout)
		defer cancel()
		exists, err := t.remoteSessionState(ctx, runner)
		return exists || err != nil // an unreachable host is no evidence of an exit
	}
	if t.cmdExec == nil {
		return false // struct-literal sessions, as commandRunner allows for
	}
	cmd := t.buildTmuxCommand("list-panes", "-t", "="+t.sanitizedName+":", "-F", "#{pane_dead}")
	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	return err == nil && slices.Contains(strings.Fields(string(output)), "0")
}

// GetSanitizedName returns the tmux session name as it appears in `tmux list-sessions`.
// Used for bulk reconciliation against ListAllSessions output.
func (t *TmuxSession) GetSanitizedName() string {
	return t.sanitizedName
}

// commandRunner returns t.runner, defaulting to LocalRunner{} when unset.
// The public constructors all set runner explicitly (see newTmuxSessionWithSocket
// and NewTmuxSessionFromExistingWithServerSocket), but this lazy default also
// covers TmuxSession values built via a direct struct literal (as several
// existing tests do) so they keep today's local-subprocess behavior without
// needing to know about this seam.
func (t *TmuxSession) commandRunner() CommandRunner {
	if t.runner == nil {
		return LocalRunner{}
	}
	return t.runner
}

// ResetExitOnce resets the exit callback so it can fire again after a session restart.
// Also clears intentionalStop, which a reused handle would otherwise keep from a Close().
// Resets control mode refcount/cmd/exited so a stale dead process left by a prior crash
// does not corrupt the next Start/Stop cycle.
// Call this before reusing a TmuxSession object for a restarted session.
func (t *TmuxSession) ResetExitOnce() {
	t.exitReported.Store(false)
	t.intentionalStop.Store(false)
	t.controlModeSubMu.Lock()
	t.controlModeRefCount = 0
	t.controlModeCmd = nil
	t.dropRemoteProcLocked()
	t.controlModeExited = false
	t.controlModeSubMu.Unlock()
}

// IsServerDown returns true if the tmux server is not running for the given socket.
// Returns false if the server state cannot be determined (treats unknown as up to
// avoid false-positive zombie recovery suppression).
func IsServerDown(serverSocket string) bool {
	return checkServerNotRunning(serverSocket)
}

// ErrServerDown is returned by ListAllSessions when the tmux server is not running.
// Callers should treat this as "no sessions are alive" without attempting recovery.
var ErrServerDown = errors.New("tmux server not running")

// ErrSessionNotFound is returned by capture/query methods that short-circuit
// on DoesSessionExist() returning false, instead of forking a tmux subprocess
// that would just fail with "can't find pane"/"can't find session".
var ErrSessionNotFound = errors.New("tmux session not found")

// ListAllSessions returns the set of all currently live tmux session names.
// Uses serverSocket for isolation if non-empty (same -L flag semantics as TmuxSession).
// Does NOT go through the per-session existence cache - intended for bulk reconciliation.
// Returns ErrServerDown when the tmux server is not running.
func ListAllSessions(serverSocket string) (map[string]bool, error) {
	args := prependSocket(serverSocket, []string{"list-sessions", "-F", "#{session_name}"})
	listCtx, listCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer listCancel()
	out, err := runGated(listCtx, serverSocket, func() ([]byte, error) {
		return (LocalRunner{}).Run(listCtx, "", ResolveClientForSocket(serverSocket), args...)
	})
	if err != nil {
		// Collect output for server-down detection. Run() returns combined
		// stdout+stderr (unlike the .Output() call this replaced, whose
		// stderr surfaced separately via err.(*exec.ExitError).Stderr), so
		// `out` here already carries what that Stderr field used to.
		combinedOutput := append([]byte(err.Error()), out...)
		if serverNotRunning(combinedOutput) {
			return nil, ErrServerDown
		}
		return nil, fmt.Errorf("ListAllSessions: %w", err)
	}

	sessions := make(map[string]bool)
	for _, name := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if name != "" {
			sessions[name] = true
		}
	}
	return sessions, nil
}

// FormatSep separates fields in tmux -F formats whose output we parse. Never use a
// tab: tmux 3.8 prints it as "_" when no UTF-8 locale is set (the launchd service has
// none), silently fusing fields. '|' is printable ASCII and cannot occur in a session
// name (see nonSafeTmuxNameChar), so splitting on it is unambiguous.
const FormatSep = "|"

// UTF8Env returns env with a UTF-8 LC_ALL appended so tmux does not mangle
// control characters in its output when the process has no locale. Only the exec
// path is affected (control-mode replies are not locale-filtered); callers must
// still use FormatSep rather than rely on it. C.UTF-8 was verified on macOS tmux 3.8.
func UTF8Env(env []string) []string {
	return append(env, "LC_ALL=C.UTF-8")
}

// PaneDeadStatus reports whether a pane's wrapped program has exited
// (remain-on-exit placeholder), and its exit code/signal when it has.
type PaneDeadStatus struct {
	Dead   bool
	Code   int
	Signal string
}

// BatchPaneDeadStatus returns pane-dead status for every session on
// serverSocket in a single tmux invocation, keyed by session name. Intended
// for bulk health checks (SessionHealthChecker) that would otherwise issue
// one `display-message` subprocess call per session per tick -- see
// session/autonomous/health.go's checkInstances, which groups instances by socket and
// calls this once per socket per tick instead of once per session.
// Returns ErrServerDown when the tmux server is not running.
func BatchPaneDeadStatus(serverSocket string) (map[string]PaneDeadStatus, error) {
	args := prependSocket(serverSocket, []string{"list-panes", "-a", "-F",
		"#{session_name}" + FormatSep + "#{pane_dead}" + FormatSep + "#{pane_dead_status}" + FormatSep + "#{pane_dead_signal}"})
	listCtx, listCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer listCancel()
	out, err := runGated(listCtx, serverSocket, func() ([]byte, error) {
		return safeexec.CommandContext(listCtx, ResolveClientForSocket(serverSocket), args...).Output()
	})
	if err != nil {
		combinedOutput := []byte(err.Error())
		if exitErr, ok := err.(*exec.ExitError); ok {
			combinedOutput = append(combinedOutput, exitErr.Stderr...)
		}
		if serverNotRunning(combinedOutput) {
			return nil, ErrServerDown
		}
		return nil, fmt.Errorf("BatchPaneDeadStatus: %w", err)
	}

	return parsePaneDeadStatuses(string(out)), nil
}

// parsePaneDeadStatuses parses BatchPaneDeadStatus's list-panes output, keyed by session name.
func parsePaneDeadStatuses(out string) map[string]PaneDeadStatus {
	statuses := make(map[string]PaneDeadStatus)
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		// Split from the right so a name containing the separator stays intact.
		fields := strings.Split(line, FormatSep)
		if len(fields) < 4 {
			continue
		}
		n := len(fields)
		fields = []string{strings.Join(fields[:n-3], FormatSep), fields[n-3], fields[n-2], fields[n-1]}
		name := fields[0]
		dead := fields[1] == "1"
		// A session's window can have multiple panes; a session counts as
		// pane-dead if any of its panes are. Once true for a session, later
		// panes for that session must not overwrite it back to false.
		if existing, ok := statuses[name]; ok && existing.Dead {
			continue
		}
		status := PaneDeadStatus{Dead: dead}
		if dead {
			if code, convErr := strconv.Atoi(strings.TrimSpace(fields[2])); convErr == nil {
				status.Code = code
			}
			status.Signal = strings.TrimSpace(fields[3])
		}
		statuses[name] = status
	}
	return statuses
}

// checkServerNotRunning runs tmux list-sessions directly (bypassing any circuit breaker)
// and returns true if the server is not running.
func checkServerNotRunning(serverSocket string) bool {
	args := prependSocket(serverSocket, []string{"list-sessions"})
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer checkCancel()
	out, err := runGated(checkCtx, serverSocket, func() ([]byte, error) {
		return (LocalRunner{}).Run(checkCtx, "", ResolveClientForSocket(serverSocket), args...)
	})
	return err != nil && serverNotRunning(out)
}

// testSocketOnce lazily computes the per-process isolated socket name for test
// binaries, computed once and reused for the lifetime of the process so that all
// isolated tmux calls within one `go test` binary land on the same server.
var testSocketOnce = sync.OnceValue(func() string {
	return fmt.Sprintf("test-isolated-%d", os.Getpid())
})

// Socket identifies which tmux server a command targets. The zero value ("")
// means the real, shared default server. The only way to obtain a non-trivial
// Socket is through ResolveSocket -- holding one proves resolution (including
// test-mode isolation) already happened, so callers building tmux argv via
// Args never need to re-derive or re-check isolation themselves.
//
// This is a plain newtype, not an opaque struct: many callers legitimately
// need the socket name as a string too (struct fields for UI display, log
// lines, equality checks against ""), and forcing a conversion at every one
// of those sites would fight the pattern instead of guiding it. Args is the
// one sanctioned way to turn a Socket into a tmux command's argv; see the
// tmuxsocketscope lint pass for the structural check that every tmux
// invocation's args flow through it (or ResolveSocket/prependSocket) instead
// of a hand-rolled "-L" literal.
type Socket string

// Args prepends "-L <socket>" to args when s is a non-default socket, and
// returns args unchanged for the default server (matching production
// behavior: an unscoped call targets the real shared socket, exactly as
// before this isolation mechanism existed).
func (s Socket) Args(args ...string) []string {
	if s == "" {
		return args
	}
	return append([]string{"-L", string(s)}, args...)
}

// String returns the socket name, or "" for the default server.
func (s Socket) String() string { return string(s) }

// ResolveSocket is the single choke point between "the socket a caller asked for"
// and "the socket a tmux command actually targets." An explicit non-empty socket
// always passes through unchanged (real per-worktree/per-test isolation, or a
// caller intentionally targeting a specific server, is always honored). An empty
// socket -- historically "the real shared default socket" everywhere in this
// package, including in code that enumerates or kills ALL sessions on it
// (ReconcileOrphanedTmuxSessions, BatchWindowActivity, health checks) -- resolves to
// a per-process isolated socket inside a `go test` binary instead.
//
// Before this existed, "empty string" meant the real default socket unconditionally,
// so ANY test that ended up calling a tmux-touching code path (not just tests that
// intentionally exercise tmux) could enumerate and kill every real session on a
// developer's machine, including sessions from an entirely separate, currently
// running production stapler-squad process. That happened repeatedly in production
// incidents traced to nothing more than a `go test ./server/...` run elsewhere on
// the same machine. Every function below that builds a tmux invocation from a raw
// socket string must resolve it through here first -- there is intentionally no
// second, competing way to decide "which socket does this command target."
//
// This is deliberately NOT gated behind an explicit opt-in flag on the destructive
// functions themselves (the previous fix for this class of bug): a flag can be
// forgotten at any new call site. Resolving centrally, once, at the boundary where a
// caller-supplied socket turns into a real tmux invocation means every existing and
// future caller is isolated automatically, with no per-call-site action required.
//
// Precedence: explicit argument > STAPLER_SQUAD_TMUX_SOCKET > test-mode private
// socket > default. The env var lets a production binary (e.g. a manual dev
// instance) use its own `-L` server instead of the live service's; an invalid
// value is ignored here (ResolveSocket cannot fail) and rejected at startup by
// LogEnvSocket.
func ResolveSocket(explicit string) Socket {
	return resolveSocket(explicit, os.Getenv, config.IsTestMode())
}

// EnvSocketVar names the env var that selects a private tmux server by -L name.
const EnvSocketVar = "STAPLER_SQUAD_TMUX_SOCKET"

const maxEnvSocketLen = 64

var envSocketPattern = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)

// ValidateSocketName reports whether name is usable as a tmux -L socket name:
// 1-64 chars of [A-Za-z0-9._-], not starting with "-", and not "." or ".." (never a path or a flag).
func ValidateSocketName(name string) error {
	if len(name) == 0 || len(name) > maxEnvSocketLen || !envSocketPattern.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("invalid tmux socket name %q: want 1-%d chars of [A-Za-z0-9._-]", name, maxEnvSocketLen)
	}
	return nil
}

// ValidateEnvSocket is ValidateSocketName for the value of EnvSocketVar.
func ValidateEnvSocket(name string) error {
	if err := ValidateSocketName(name); err != nil {
		return fmt.Errorf("%s: %w", EnvSocketVar, err)
	}
	return nil
}

// LogEnvSocket makes env-var isolation visible at startup. It returns an error
// for an invalid value so the caller can refuse to start rather than silently
// fall back to the live default server.
func LogEnvSocket() error {
	name := os.Getenv(EnvSocketVar)
	if name == "" {
		return nil
	}
	if err := ValidateEnvSocket(name); err != nil {
		return err
	}
	log.Info("Using private tmux socket", "socket", name, "env", EnvSocketVar)
	return nil
}

func resolveSocket(explicit string, getenv func(string) string, testMode bool) Socket {
	if explicit != "" {
		return Socket(explicit)
	}
	if envName := getenv(EnvSocketVar); envName != "" && ValidateEnvSocket(envName) == nil {
		return Socket(envName)
	}
	if testMode {
		return Socket(testSocketOnce())
	}
	return ""
}

// prependSocket prepends "-L <socket>" to args after resolving socket through
// ResolveSocket. This lets package-level tmux functions target an isolated server
// socket (used in tests) without modifying the args slice in place.
func prependSocket(socket string, args []string) []string {
	return ResolveSocket(socket).Args(args...)
}

// TmuxServerReady is a zero-size proof token returned by EnsureServerRunning.
// BuildRuntimeDeps requires it as its first parameter to enforce that the tmux
// server is running before any sessions are loaded — preventing cold-restore of
// processes that are still alive inside tmux.
type TmuxServerReady struct{}

// startServerSucceededDespiteError reports whether a failed start-server attempt
// should be treated as success because a follow-up check shows a server is now
// (or still) actually running -- see EnsureServerRunning's doc comment on the
// check-race this recovers from. isNotRunning is checkServerNotRunning, passed
// in so tests can simulate the race deterministically instead of depending on
// real tmux subprocess timing.
func startServerSucceededDespiteError(isNotRunning func() bool) bool {
	return !isNotRunning()
}

// serverStartAttempts/serverStartBackoffStart/serverStartBackoffMax bound how
// long EnsureServerRunning retries a failed start-server call before
// surfacing the error. A single recheck-after-failure (the original fix)
// assumed the transient "server exited unexpectedly" condition clears in one
// shot; a full `make test` run proved that assumption wrong -- under
// sustained heavy system load (many concurrent tmux servers spawned across
// the whole suite) the condition can outlast a short fixed retry window, and
// the underlying start-server invocation can also genuinely need re-issuing,
// not just re-checked. So each attempt below re-runs start-server itself
// (not just the recheck), with exponential backoff between attempts --
// mirroring exec_gate.go's doubling-backoff pattern for the same class of
// system-load-dependent contention.
//
// A first version of these constants (5 attempts, 50ms-400ms backoff, ~750ms
// total wait) still failed under a real `make build && make test` run:
// isolated/targeted runs of this exact retry path passed repeatedly, but the
// contention window under genuine full-suite load (many packages spawning
// tmux servers concurrently) outlasted 750ms. These wider bounds (8 attempts,
// 100ms-3s backoff, ~9.1s worst-case total wait) trade a longer failure path
// for actually riding out that contention -- this function is only on the
// hot path when a server genuinely isn't running yet, so extra latency here
// is paid rarely and only in the case that used to fail outright.
const (
	serverStartAttempts     = 8
	serverStartBackoffStart = 100 * time.Millisecond
	serverStartBackoffMax   = 3 * time.Second
)

// serverStartAttempt runs one start-server invocation and reports whether the
// server ended up running -- either because the call itself succeeded, or
// because a follow-up check shows the server is now (or still) actually up
// despite a reported error (see EnsureServerRunning's doc comment on the
// check-race this recovers from). startServer and isNotRunning are injected
// so tests can simulate this deterministically instead of depending on real
// tmux subprocess timing.
func serverStartAttempt(startServer func() ([]byte, error), isNotRunning func() bool) (ok bool, out []byte, err error) {
	out, err = startServer()
	if err == nil {
		return true, out, nil
	}
	if startServerSucceededDespiteError(isNotRunning) {
		return true, out, err
	}
	return false, out, err
}

// ensureServerRunningWithRetry retries serverStartAttempt up to attempts
// times with exponential backoff (capped at backoffMax) between tries, to
// ride out a transient start-server failure that outlasts a single retry
// under sustained heavy system load. Returns the last attempt's output/error
// when every attempt fails.
func ensureServerRunningWithRetry(startServer func() ([]byte, error), isNotRunning func() bool, attempts int, backoffStart, backoffMax time.Duration) (out []byte, err error) {
	backoff := backoffStart
	for i := 0; i < attempts; i++ {
		ok, o, e := serverStartAttempt(startServer, isNotRunning)
		out, err = o, e
		if ok {
			return out, nil
		}
		if i < attempts-1 {
			time.Sleep(backoff)
			backoff *= 2
			if backoff > backoffMax {
				backoff = backoffMax
			}
		}
	}
	return out, err
}

// EnsureServerRunning starts the tmux server if it is not already running.
// Uses exec.Command directly so it always runs regardless of circuit breaker state.
// Returns a TmuxServerReady token that callers must pass to BuildRuntimeDeps.
func EnsureServerRunning(serverSocket string) (TmuxServerReady, error) {
	if !checkServerNotRunning(serverSocket) {
		return TmuxServerReady{}, nil // server is already running
	}
	args := prependSocket(serverSocket, []string{"start-server"})
	startServer := func() ([]byte, error) {
		startCtx, startCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer startCancel()
		return runGated(startCtx, serverSocket, func() ([]byte, error) {
			return (LocalRunner{}).Run(startCtx, "", ResolveClientForSocket(serverSocket), args...)
		})
	}
	// Under heavy concurrent tmux usage, the list-sessions check above can itself
	// transiently report "server exited unexpectedly" against a socket that
	// actually has a live server (a racy connect, not a real absence) -- which
	// sends us down this path to start a server that's already running, and the
	// start-server call then hits the same transient failure. Since this
	// function's actual contract is "a server is running when this returns", not
	// "this call is the one that started it", each retry re-checks before
	// surfacing an error: if a server is now (or still) up, that's success.
	out, err := ensureServerRunningWithRetry(startServer, func() bool { return checkServerNotRunning(serverSocket) }, serverStartAttempts, serverStartBackoffStart, serverStartBackoffMax)
	if err != nil {
		return TmuxServerReady{}, fmt.Errorf("tmux start-server failed after %d attempts: %w (output: %s)", serverStartAttempts, err, out)
	}
	log.Info("[tmux] server started successfully")

	// Set the server-wide default so every session created on this server -- including
	// any path that doesn't explicitly set it per-session -- keeps its pane around when
	// the wrapped program exits instead of tmux silently destroying the whole session.
	remainArgs := prependSocket(serverSocket, []string{"set-option", "-g", "remain-on-exit", "on"})
	remainCtx, remainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer remainCancel()
	if out, err := runGated(remainCtx, serverSocket, func() ([]byte, error) {
		return (LocalRunner{}).Run(remainCtx, "", ResolveClientForSocket(serverSocket), remainArgs...)
	}); err != nil {
		log.Warn("[tmux] failed to set global remain-on-exit default", "err", err, "output", string(out))
	}

	return TmuxServerReady{}, nil
}

// KillOrphanedControlModeClients terminates every control-mode ("-C") client already
// attached to the tmux server at the moment this is called. Safe only at process
// startup, before any session has (re)started its own control mode: a freshly-started
// process cannot have spawned a control-mode client yet, so any control-mode client
// already attached is necessarily a leftover from a previous process instance that
// --tmux-keep-server intentionally kept alive across the restart (see
// docs/bugs/open/BUG-042-orphaned-control-mode-clients-overload-tmux-server.md).
// Left unreconciled, these accumulate one per restart and eventually crash the tmux
// server outright. Plain (non-control-mode) attach-session clients are left alone --
// those can be real interactive users and are not this app's to manage.
func KillOrphanedControlModeClients(serverSocket string) (int, error) {
	args := prependSocket(serverSocket, []string{"list-clients", "-F", "#{client_pid} #{client_control_mode}"})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := (LocalRunner{}).Run(ctx, "", ResolveClientForSocket(serverSocket), args...)
	if err != nil {
		// Indistinguishable from "no server yet" without more, so this can't
		// escalate to a hard failure -- but must stay visible, since silently
		// swallowing this is exactly how BUG-042 recurred (a degraded server
		// refusing even this cleanup's own connection, unreconciled for days).
		log.Warn("[tmux] KillOrphanedControlModeClients: list-clients failed (no server yet, or server too degraded to enumerate clients)", "err", err)
		return 0, nil
	}

	killed := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != "1" {
			continue // not a control-mode client
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			continue
		}
		if err := proc.Kill(); err == nil {
			killed++
		}
	}
	if killed > 0 {
		log.Info("[tmux] killed orphaned control-mode clients from a prior process instance", "count", killed)
	}
	return killed, nil
}

// ensureServerRunning is a package-level variable holding the function called by
// recoverFromServerFailure. Tests can replace it to inject a controlled failure
// without depending on real tmux socket behavior.
var ensureServerRunning = EnsureServerRunning

// onServerRecovered is called after a successful tmux server recovery.
// Wired by the server layer to notify connected clients. Safe to leave nil.
var onServerRecovered func()

// SetServerRecoveryCallback registers a function called after successful server recovery.
// Thread-safe: the callback executes outside the recoveryMu lock, in a goroutine.
func SetServerRecoveryCallback(fn func()) {
	onServerRecovered = fn
}

// SetExitEmpty sets the tmux server-level exit-empty option.
// When enabled=false, the server stays alive even when all sessions are closed.
// Requires the server to already be running.
func SetExitEmpty(serverSocket string, enabled bool) error {
	value := "off"
	if enabled {
		value = "on"
	}
	args := prependSocket(serverSocket, []string{"set-option", "-g", "exit-empty", value})
	optCtx, optCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer optCancel()
	out, err := runGated(optCtx, serverSocket, func() ([]byte, error) {
		return (LocalRunner{}).Run(optCtx, "", ResolveClientForSocket(serverSocket), args...)
	})
	if err != nil {
		return fmt.Errorf("tmux set-option exit-empty %s failed: %w (output: %s)", value, err, out)
	}
	return nil
}

// CreateKeepaliveSession creates a hidden tmux session that keeps the server alive.
// The session runs an idle shell and is intentionally never cleaned up by stapler-squad.
// As long as this session exists, the tmux server cannot exit due to having no sessions.
func CreateKeepaliveSession(serverSocket string) error {
	keepaliveName := TmuxPrefix + "keepalive"

	// Check if already exists
	hasArgs := prependSocket(serverSocket, []string{"has-session", "-t", keepaliveName})
	hasCtx, hasCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer hasCancel()
	hasErr := runGatedErr(hasCtx, serverSocket, func() error {
		_, err := (LocalRunner{}).Run(hasCtx, "", ResolveClientForSocket(serverSocket), hasArgs...)
		return err
	})
	if hasErr == nil {
		return nil // already exists
	}

	// Create a detached session with an idle shell
	newArgs := prependSocket(serverSocket, []string{"new-session", "-d", "-s", keepaliveName})
	newCtx, newCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer newCancel()
	out, err := runGated(newCtx, serverSocket, func() ([]byte, error) {
		return (LocalRunner{}).Run(newCtx, "", ResolveClientForSocket(serverSocket), newArgs...)
	})
	if err != nil {
		return fmt.Errorf("failed to create keepalive session: %w (output: %s)", err, out)
	}
	log.Info("[tmux] keepalive session created", "session", keepaliveName)
	return nil
}

// CleanupFunc represents a cleanup function that should be deferred
type CleanupFunc func() error

// tmuxCircuitBreakerConfig returns a circuit breaker config tuned for tmux commands.
// The circuit breaker's sole purpose is detecting tmux server unavailability so the
// application stops hammering a dead server. It must NOT trip on per-target errors
// (e.g. "can't find pane", "session not found") because those are session-level
// failures — the server is healthy and the caller handles them directly.
// Applying serverNotRunning to all command classes prevents premature trips from
// capture-pane or display-message failures when a watched session has simply exited.
func tmuxCircuitBreakerConfig() executor.CircuitBreakerConfig {
	defaults := executor.DefaultCircuitBreakerConfig()
	return executor.CircuitBreakerConfig{
		FailureThreshold:   defaults.FailureThreshold,
		RecoveryTimeout:    defaults.RecoveryTimeout,
		MaxRecoveryTimeout: defaults.MaxRecoveryTimeout,
		IsFailure: func(commandClass string, output []byte, err error) bool {
			if err == nil {
				return false
			}
			// Only trip the breaker when the tmux server itself is down.
			// Per-target errors (pane/session not found, invalid flag, etc.)
			// are not server failures and must not open the circuit.
			return serverNotRunning(output)
		},
	}
}

// NewTmuxSession creates a new TmuxSession with the given name and program.
// The executor is wrapped with a CircuitBreakerExecutor for resilience.
// opts is trailing/variadic so existing call sites are unaffected; pass
// WithCommandRunner to inject a non-default CommandRunner (e.g. a
// remote-backed one in Phase 2, or a test spy).
func NewTmuxSession(name string, program string, opts ...TmuxSessionOption) *TmuxSession {
	baseExec := executor.MakeTimeoutExecutor(5 * time.Second)
	cbExec := executor.NewCircuitBreakerExecutor(baseExec, tmuxCircuitBreakerConfig())
	key := "tmux-" + name
	executor.GetGlobalRegistry().Register(key, cbExec)
	s := newTmuxSession(name, program, MakePtyFactory(), cbExec, TmuxPrefix, opts...)
	s.registryKey = key
	return s
}

// NewTmuxSessionWithPrefix creates a new TmuxSession with a custom prefix for process isolation.
// The executor is wrapped with a CircuitBreakerExecutor for resilience.
func NewTmuxSessionWithPrefix(name string, program string, prefix string, opts ...TmuxSessionOption) *TmuxSession {
	baseExec := executor.MakeTimeoutExecutor(5 * time.Second)
	cbExec := executor.NewCircuitBreakerExecutor(baseExec, tmuxCircuitBreakerConfig())
	key := "tmux-" + name
	executor.GetGlobalRegistry().Register(key, cbExec)
	s := newTmuxSession(name, program, MakePtyFactory(), cbExec, prefix, opts...)
	s.registryKey = key
	return s
}

// NewTmuxSessionWithPrefixAndCleanup creates a new TmuxSession with custom prefix and cleanup function.
// Usage: session, cleanup := NewTmuxSessionWithPrefixAndCleanup(name, program, prefix); defer cleanup()
func NewTmuxSessionWithPrefixAndCleanup(name string, program string, prefix string, opts ...TmuxSessionOption) (*TmuxSession, CleanupFunc) {
	session := NewTmuxSessionWithPrefix(name, program, prefix, opts...)
	cleanup := CleanupFunc(func() error {
		return session.Close()
	})
	return session, cleanup
}

// NewTmuxSessionWithServerSocket creates a new TmuxSession with complete server isolation.
// This uses the tmux -L flag to create a completely separate tmux server, providing
// true isolation from other tmux sessions. Use this for testing or when you need
// complete separation from production tmux sessions.
//
// serverSocket: unique socket name (e.g., "test", "teatest_123", "isolated")
// prefix: session name prefix (e.g., "staplersquad_test_")
func NewTmuxSessionWithServerSocket(name string, program string, prefix string, serverSocket string, opts ...TmuxSessionOption) *TmuxSession {
	baseExec := executor.MakeExecutor()
	cbExec := executor.NewCircuitBreakerExecutor(baseExec, tmuxCircuitBreakerConfig())

	// For isolated server sockets (used in tests), append the socket name to the registry key
	// to prevent registration conflicts when multiple tests create sessions with the same name.
	key := "tmux-" + name
	if serverSocket != "" {
		key += "-" + serverSocket
	}

	executor.GetGlobalRegistry().Register(key, cbExec)
	s := newTmuxSessionWithSocket(name, program, MakePtyFactory(), cbExec, prefix, serverSocket, opts...)
	s.registryKey = key
	return s
}

// NewTmuxSessionWithDeps creates a new TmuxSession with provided dependencies for testing.
// WithRegistry(nil) is passed so DoesSessionExist() uses cmdExec (the mock) instead of the
// global TmuxServerRegistry, which connects to real tmux and would bypass the mock executor.
// Additional opts (e.g. WithCommandRunner) are applied after WithRegistry(nil), so callers
// can still override further.
func NewTmuxSessionWithDeps(name string, program string, ptyFactory PtyFactory, cmdExec executor.Executor, opts ...TmuxSessionOption) *TmuxSession {
	allOpts := append([]TmuxSessionOption{WithRegistry(nil)}, opts...)
	return newTmuxSessionWithSocket(name, program, ptyFactory, cmdExec, TmuxPrefix, "", allOpts...)
}

func newTmuxSession(name string, program string, ptyFactory PtyFactory, cmdExec executor.Executor, prefix string, opts ...TmuxSessionOption) *TmuxSession {
	return newTmuxSessionWithSocket(name, program, ptyFactory, cmdExec, prefix, "", opts...)
}

// TmuxSessionOption is a functional option for TmuxSession construction.
type TmuxSessionOption func(*TmuxSession)

// WithRegistry injects a SessionExistenceChecker; used in tests to avoid
// the global GetServerRegistry accessor. Passing nil suppresses the
// automatic GetServerRegistry call so no reconnect loop is started.
func WithRegistry(r SessionExistenceChecker) TmuxSessionOption {
	return func(t *TmuxSession) {
		t.registry = r
		t.registryExplicit = true
	}
}

// WithCommandRunner injects a CommandRunner, overriding the LocalRunner{}
// default every constructor otherwise applies. Used to swap in a
// remote-backed CommandRunner (Phase 2 of ssh-remote-workspaces) or a test
// spy that records/controls what the session's subprocess calls do.
func WithCommandRunner(r CommandRunner) TmuxSessionOption {
	return func(t *TmuxSession) {
		t.runner = r
	}
}

// WithProgramProvider overrides the command RestoreWithWorkDir relaunches
// with when it has confirmed the session must be recreated -- see
// TmuxSession.programProviderFunc's doc comment for why the frozen `program`
// string is wrong for that path.
func WithProgramProvider(fn func() launchcmd.LaunchCommand) TmuxSessionOption {
	return func(t *TmuxSession) {
		t.programProviderFunc = fn
	}
}

// WithOrphanProcessGuard wires RestoreWithWorkDir's pre-relaunch check: isAlive
// reports whether the process behind a since-vanished tmux session might still
// be running (orphaned), and kill terminates it. See
// TmuxSession.priorProcessAliveFunc's doc comment for the failure mode this
// closes. Nil (the default) disables the guard.
func WithOrphanProcessGuard(isAlive func() bool, kill func() error) TmuxSessionOption {
	return func(t *TmuxSession) {
		t.priorProcessAliveFunc = isAlive
		t.killPriorProcessFunc = kill
	}
}

// launchProgram returns the command RestoreWithWorkDir should use to relaunch
// a confirmed-missing session: programProviderFunc's current output when set
// and non-empty, falling back to the frozen `program` field otherwise (no
// provider configured, or the provider returned "" -- treated as "defer to
// the frozen command" rather than launching an empty program).
func (t *TmuxSession) launchProgram() string {
	if t.programProviderFunc != nil {
		if cmd := t.programProviderFunc(); cmd != nil {
			if p := cmd.ShellString(); p != "" {
				return p
			}
		}
	}
	return t.program
}

// newTmuxSessionWithSocket creates a TmuxSession with both prefix and server socket isolation
func newTmuxSessionWithSocket(name string, program string, ptyFactory PtyFactory, cmdExec executor.Executor, prefix string, serverSocket string, opts ...TmuxSessionOption) *TmuxSession {
	// Resolve once, here, at construction -- not per-command. Every TmuxSession's
	// serverSocket is isolated automatically inside a test binary regardless of what
	// the caller passed (see ResolveSocket), so no session-creation call site anywhere
	// needs to remember to ask for isolation.
	serverSocket = ResolveSocket(serverSocket).String()
	s := &TmuxSession{
		sanitizedName:    toStaplerSquadTmuxNameWithPrefix(name, prefix),
		program:          program,
		programKind:      kindOfShellText(program),
		serverSocket:     serverSocket,
		ptyFactory:       ptyFactory,
		cmdExec:          cmdExec,
		runner:           LocalRunner{},
		bannerFilter:     NewBannerFilter(),         // Initialize banner filter for terminal output filtering
		externalResizeCh: make(chan windowSize, 10), // Buffered channel for resize events
		existsCacheTTL:   existsCacheDefaultTTL,
	}
	s.lastKnownCols.Store(defaultAttachCols)
	s.lastKnownRows.Store(defaultAttachRows)
	// Apply opts first so WithRegistry can set registryExplicit before we
	// call GetServerRegistry (which starts a background reconnect loop).
	for _, opt := range opts {
		opt(s)
	}
	// Inject the server-level registry only when no explicit registry was provided.
	// This prevents an unwanted reconnect loop when WithRegistry(nil) is passed for
	// isolated sockets that have no keepalive session.
	// In test mode, skip this entirely to avoid flaky control-mode connections.
	if !s.registryExplicit && !config.IsTestMode() {
		s.registry = GetServerRegistry(serverSocket)
	}
	return s
}

// NewTmuxSessionFromExisting creates a TmuxSession that wraps an existing tmux session by its exact name.
// Unlike other constructors, this does NOT add any prefix to the session name - it uses the name exactly as provided.
// This is used for external sessions discovered via mux socket monitoring that already have tmux sessions.
//
// The session must already exist in tmux. Call AttachToExisting() after creation to establish the PTY connection.
func NewTmuxSessionFromExisting(exactSessionName string, opts ...TmuxSessionOption) *TmuxSession {
	return NewTmuxSessionFromExistingWithServerSocket(exactSessionName, "", opts...)
}

// NewTmuxSessionFromExistingWithServerSocket is like NewTmuxSessionFromExisting but targets an
// isolated tmux server socket (e.g. a shell session's TmuxServerSocket) instead of the default
// server. serverSocket is resolved through ResolveSocket, so test-mode isolation still applies
// when the caller passes "".
func NewTmuxSessionFromExistingWithServerSocket(exactSessionName string, serverSocket string, opts ...TmuxSessionOption) *TmuxSession {
	baseExec := executor.MakeExecutor()
	cbExec := executor.NewCircuitBreakerExecutor(baseExec, tmuxCircuitBreakerConfig())
	key := "tmux-ext-" + exactSessionName
	executor.GetGlobalRegistry().Register(key, cbExec)
	s := &TmuxSession{
		sanitizedName:    exactSessionName, // Use exact name - no prefix transformation
		program:          "",               // Unknown - external session
		serverSocket:     ResolveSocket(serverSocket).String(),
		ptyFactory:       MakePtyFactory(),
		cmdExec:          cbExec,
		runner:           LocalRunner{},
		registryKey:      key,
		bannerFilter:     NewBannerFilter(),
		externalResizeCh: make(chan windowSize, 10),
		existsCacheTTL:   existsCacheDefaultTTL,
	}
	s.lastKnownCols.Store(defaultAttachCols)
	s.lastKnownRows.Store(defaultAttachRows)
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// AttachToExisting connects to an already-running tmux session and establishes the PTY connection.
// This is similar to RestoreWithWorkDir but assumes the session definitely exists.
// Returns an error if the session doesn't exist or PTY connection fails.
func (t *TmuxSession) AttachToExisting() error {
	// Verify the session exists
	if !t.DoesSessionExist() {
		return fmt.Errorf("tmux session '%s' does not exist", t.sanitizedName)
	}

	// Verify ownership before attaching (ce71ad1a) -- a no-op when this
	// TmuxSession has no owner expectation (e.g. external-mux discovery).
	if !t.verifyExistingSessionOwner(context.Background()) {
		return fmt.Errorf("tmux session '%s' owner marker mismatch, refusing to attach", t.sanitizedName)
	}

	if err := t.attachPTYIfMissing(); err != nil {
		return err
	}

	// Set up status monitor
	t.monitor.Store(newStatusMonitor())

	return nil
}

// attachPTYIfMissing creates the PTY connection via tmux attach-session if
// one isn't already installed. Check-then-act, made race-free via a
// snapshot/blocking-start/compare-and-swap-install sequence: the
// ptyFactory.Start() call runs unlocked (it can block), and
// tryInstallPTYTriple only installs the result if no other
// AttachToExisting()/RestoreWithWorkDir() install won the race and Close()
// hasn't torn the session down in the meantime.
func (t *TmuxSession) attachPTYIfMissing() error {
	file, gen, closed := t.ptySnapshot()
	if closed {
		return fmt.Errorf("tmux session '%s' is closed", t.sanitizedName)
	}
	if file != nil {
		return nil
	}
	ptmx, cmd, err := t.ptyFactory.Start(t.buildAttachCommand())
	if err != nil {
		return fmt.Errorf("failed to attach PTY to session '%s': %w", t.sanitizedName, err)
	}
	if ok, _, closedNow := t.tryInstallPTYTriple(gen, ptmx, cmd, new(sync.Once)); ok {
		log.Info("successfully attached PTY to existing tmux session", "session", t.sanitizedName, "pid", cmd.Process.Pid)
	} else {
		// Lost the race: another install (or Close()) won. Discard our own PTY/process
		// instead of leaking them -- the winner's PTY (if any) is already in place.
		closePTYTriple(ptmx, cmd, nil, t.sanitizedName)
		if closedNow {
			return fmt.Errorf("tmux session '%s' was closed while attaching", t.sanitizedName)
		}
	}
	return nil
}

// SetExtraEnv sets additional KEY=VALUE environment variable pairs to inject via
// tmux new-session -e flags. Must be called before Start().
func (t *TmuxSession) SetExtraEnv(env []string) {
	t.extraEnv = env
}

// buildTmuxCommand creates a tmux command with proper server isolation.
// If serverSocket is set, adds -L flag for complete server isolation.
// The returned command has no context; callers that need timeout protection
// should use exec.CommandContext directly or wrap with a TimeoutExecutor.
func (t *TmuxSession) buildTmuxCommand(args ...string) *exec.Cmd {
	return t.buildTmuxCommandContext(context.Background(), args...)
}

// buildTmuxCommandContext is buildTmuxCommand with a caller-supplied context,
// for call sites that need timeout protection WITHOUT bypassing t.cmdExec --
// see Close()'s kill-session call, which used to construct its own
// executor.MakeTimeoutExecutor and ran the real subprocess directly, skipping
// any injected test executor entirely. That divergence (kill-session hitting
// a real, nonexistent tmux socket while every other check -- DoesSessionExist,
// listSessionsRaw -- went through the mock) is what made
// TestSessionRestartWithConversationContinuity/HealthCheckerAutoRestart flake:
// the mock's in-memory session map was never updated by the real kill, so
// subsequent existence checks kept reporting the session alive. Binding the
// timeout into the command's context (consumed by t.cmdExec.Run, same as
// every other tmux invocation in this file) gets the same bounded-hang
// protection without a second, uninjectable executor.
//
// Deliberately NOT migrated to t.commandRunner() (Phase 1's CommandRunner
// seam, ADR-002): this constructs an *exec.Cmd for t.cmdExec's
// circuit-breaker Run/Output/CombinedOutput methods to execute later, and
// for buildAttachCommand's PTY attach -- neither of which CommandRunner.Run
// (execute now, return bytes) or .Start (piped, no *exec.Cmd handle) can
// represent. t.cmdExec (executor.Executor) is a pre-existing, orthogonal
// seam (test-injection/circuit-breaking) with its own default
// (executor.MakeExecutor/MakeTimeoutExecutor); unifying it with the
// local/remote-host seam is out of scope for this local-only phase.
func (t *TmuxSession) buildTmuxCommandContext(ctx context.Context, args ...string) *exec.Cmd {
	var cmdArgs []string

	// Add server socket isolation if specified
	if t.serverSocket != "" {
		cmdArgs = append(cmdArgs, "-L", t.serverSocket)
	}

	// Add the actual tmux command arguments
	cmdArgs = append(cmdArgs, args...)

	return safeexec.CommandContext(ctx, ResolveClientForSocket(t.serverSocket), cmdArgs...)
}

// buildAttachCommand creates a tmux attach-session command for PTY operations.
// Note: -x/-y are NOT passed here; for attach-session -x means read-only mode
// (not width), and tmux infers dimensions from the PTY itself.
// TERM must be set explicitly: when the service runs headless (systemd, no
// controlling terminal), TERM is absent from the environment, which causes
// tmux to fail terminal initialization and exit immediately.
func (t *TmuxSession) buildAttachCommand() *exec.Cmd {
	cmd := t.buildTmuxCommand("attach-session", "-t", t.sanitizedName)
	if os.Getenv("TERM") == "" {
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	}
	return cmd
}

// AttachArgs returns the tmux argv (socket flag + "attach-session -t name")
// this session's raw-PTY attach uses locally (buildAttachCommand) -- exposed
// so callers outside this package can build the equivalent remote attach via
// a RemotePtyFactory (session/tmux/pty.go, ssh-remote-workspaces Task
// 4.4.1d: server/services/session_service.go's StreamTerminal raw-PTY
// fallback for a remote session) without reaching into unexported fields.
func (t *TmuxSession) AttachArgs() []string {
	return Socket(t.serverSocket).Args("attach-session", "-t", t.sanitizedName)
}

type statusMonitor struct {
	// Store hashes to save memory.
	prevOutputHash []byte
}

func newStatusMonitor() *statusMonitor {
	return &statusMonitor{}
}

// hash hashes the string.
func (m *statusMonitor) hash(s string) []byte {
	h := sha256.New()
	_, _ = io.WriteString(h, s)
	return h.Sum(nil)
}

// TapEnter sends an enter keystroke to the tmux pane.
// writeToPTY looks up the current PTY via GetPTY() and writes data to it,
// wrapping the not-initialized error in the given message on failure.
func (t *TmuxSession) writeToPTY(data []byte, errMsg string) (int, error) {
	file, err := t.GetPTY()
	if err != nil {
		return 0, fmt.Errorf("%s: %w", errMsg, err)
	}
	return file.Write(data)
}

func (t *TmuxSession) TapEnter() error {
	_, err := t.writeToPTY([]byte{0x0D}, "error sending enter keystroke to PTY")
	return err
}

// TapDAndEnter sends 'D' followed by an enter keystroke to the tmux pane.
func (t *TmuxSession) TapDAndEnter() error {
	_, err := t.writeToPTY([]byte{0x44, 0x0D}, "error sending enter keystroke to PTY")
	return err
}

func (t *TmuxSession) SendKeys(keys string) (int, error) {
	file, err := t.GetPTY()
	if err != nil {
		return 0, err
	}
	return file.Write([]byte(keys))
}

// GetPTY returns the PTY file descriptor for reading terminal output.
// This provides direct access to the PTY master for terminal streaming.
// Returns an error if the PTY is not initialized.
func (t *TmuxSession) GetPTY() (*os.File, error) {
	file := t.lockedPTMX()
	if file == nil {
		return nil, fmt.Errorf("PTY not initialized - session may not be started")
	}
	return file, nil
}

// HasUpdated checks if the tmux pane content has changed since the last tick. It also returns true if
// the tmux pane has a prompt for aider or claude code.
func (t *TmuxSession) HasUpdated() (updated bool, hasPrompt bool, content string) {
	content, err := t.CapturePaneContent()
	if err != nil {
		log.Error("error capturing pane content in status monitor", "session", t.sanitizedName, "err", err)
		return false, false, ""
	}

	// Filter out the tmux status line (bottom line with clock) before checking for updates
	// The status line updates every second and causes false positive update detection
	contentWithoutStatusLine := t.filterStatusLine(content)

	// Only set hasPrompt for claude and aider. Use these strings to check for a prompt.
	hasPrompt = t.detectPromptInContent(contentWithoutStatusLine)

	mon := t.monitor.Load()
	if mon == nil {
		// No monitor installed yet (start()/AttachToExisting()/RestoreWithWorkDir() hasn't
		// run) -- nothing to compare against.
		return false, false, ""
	}
	if !bytes.Equal(mon.hash(contentWithoutStatusLine), mon.prevOutputHash) {
		mon.prevOutputHash = mon.hash(contentWithoutStatusLine)
		return true, hasPrompt, content
	}
	return false, hasPrompt, content
}

// filterStatusLine removes the tmux status line (last line) from the content
// The status line typically contains session info and a clock that updates every second
// This uses sophisticated detection to identify actual status lines rather than blindly removing the last line
func (t *TmuxSession) filterStatusLine(content string) string {
	lines := strings.Split(content, "\n")
	if len(lines) <= 1 {
		return content
	}

	lastLine := lines[len(lines)-1]

	// Check if the last line looks like a tmux status line
	// Tmux status lines typically have:
	// 1. Session name at the start (our sanitizedName)
	// 2. A time/date stamp (various formats: HH:MM, HH:MM:SS, MMM DD, etc.)
	// 3. Often contain ANSI color codes
	// 4. Are relatively short (< 200 chars typically)

	// Quick length check - status lines are usually short
	if len(lastLine) > 200 {
		return content // Last line too long to be a status line
	}

	// Check for session name in the line (strong indicator)
	hasSessionName := strings.Contains(lastLine, t.sanitizedName)

	// Check for time patterns (HH:MM or HH:MM:SS format)
	// Matches: "12:34", "23:59:59", "1:23", etc.
	timePattern := regexp.MustCompile(`\b([0-2]?[0-9]):([0-5][0-9])(:[0-5][0-9])?\b`)
	hasTime := timePattern.MatchString(lastLine)

	// Check for date patterns (common formats: "Jan 15", "2025-01-15", "15 Jan", etc.)
	datePattern := regexp.MustCompile(`\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\s+\d{1,2}\b|\b\d{4}-\d{2}-\d{2}\b|\b\d{1,2}\s+(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\b`)
	hasDate := datePattern.MatchString(lastLine)

	// Check for ANSI color codes (ESC sequences like \x1b[...m)
	hasColorCodes := strings.Contains(lastLine, "\x1b[")

	// Decision logic: Remove last line if it looks like a status line
	// Strong indicators: session name + (time OR date)
	// Weak indicators: just time/date without session name (could be program output)
	isStatusLine := false

	if hasSessionName && (hasTime || hasDate) {
		// Very likely a status line - has session name and timestamp
		isStatusLine = true
	} else if hasTime && hasDate && hasColorCodes {
		// Likely a status line - has both time and date with colors
		isStatusLine = true
	} else if hasTime && hasColorCodes && len(lastLine) < 100 {
		// Possibly a status line - has time, colors, and is short
		// This catches cases where session name might be styled/truncated
		isStatusLine = true
	}

	if isStatusLine {
		// Remove the status line
		return strings.Join(lines[:len(lines)-1], "\n")
	}

	// Not a status line, keep the original content
	return content
}

// detectPromptInContent checks if the given content contains a prompt from the configured program
func (t *TmuxSession) detectPromptInContent(content string) bool {
	return DetectPromptInContent(t.programKind, content)
}

// DetectPromptInContent reports whether content contains an approval prompt for kind.
func DetectPromptInContent(kind ProgramKind, content string) bool {
	switch kind {
	case KindClaude:
		return hasClaudeApprovalOptions(content) ||
			strings.Contains(content, "No, and tell Claude what to do differently") ||
			strings.Contains(content, "Yes, allow all edits during this session")
	case KindAider:
		return strings.Contains(content, "(Y)es/(N)o/(D)on't ask again")
	case KindGemini:
		return strings.Contains(content, "Yes, allow once")
	}
	return false
}

func hasClaudeApprovalOptions(content string) bool {
	if !strings.Contains(content, "❯") {
		return false
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "❯") {
			continue
		}
		// Numbered choices within five lines of the selector identify an approval dialog.
		for _, option := range lines[i:min(i+5, len(lines))] {
			trimmed := strings.TrimSpace(option)
			if len(trimmed) > 1 && trimmed[0] >= '1' && trimmed[0] <= '9' && trimmed[1] == '.' {
				return true
			}
		}
	}
	return false
}

func (t *TmuxSession) Attach() (chan struct{}, error) {
	t.attachCh = make(chan struct{})

	t.wg = &sync.WaitGroup{}
	t.wg.Add(1)
	t.ctx, t.cancel = context.WithCancel(context.Background())

	// The first goroutine should terminate when the ptmx is closed. We use the
	// waitgroup to wait for it to finish.
	// The 2nd one returns when you press escape to Detach. It doesn't need to be
	// in the waitgroup because is the goroutine doing the Detaching; it waits for
	// all the other ones.
	// Snapshot once (unlike the stdin-forward goroutine below): io.Copy blocks on one
	// reader for its whole call, so it won't pick up a mid-session Restore() PTY swap --
	// pre-existing asymmetry with the write side, tracked in pre-mortem.md finding #5.
	ptmxForCopy := t.lockedPTMX()
	go func() {
		defer t.wg.Done()
		_, _ = io.Copy(os.Stdout, ptmxForCopy)
		// When io.Copy returns, it means the connection was closed
		// This could be due to normal detach or Ctrl-D
		// Check if the context is done to determine if it was a normal detach
		select {
		case <-t.ctx.Done():
			// Normal detach, do nothing
		default:
			// If context is not done, it was likely an abnormal termination (Ctrl-D)
			// Gracefully handle the unexpected termination by calling DetachSafely
			// This will properly close the attachCh and clean up resources
			go func() {
				if err := t.DetachSafely(); err != nil {
					log.Error("error during safe detach after session termination", "session", t.sanitizedName, "err", err)
				}
			}()
		}
	}()

	go func() {
		// Close the channel after 50ms
		timeoutCh := make(chan struct{})
		go func() {
			time.Sleep(50 * time.Millisecond)
			close(timeoutCh)
		}()

		// Read input from stdin and check for Ctrl+q
		buf := make([]byte, 32)
		for {
			nr, err := os.Stdin.Read(buf)
			if err != nil {
				if err == io.EOF {
					break
				}
				continue
			}

			// Nuke the first bytes of stdin, up to 64, to prevent tmux from reading it.
			// When we attach, there tends to be terminal control sequences like ?[?62c0;95;0c or
			// ]10;rgb:f8f8f8. The control sequences depend on the terminal (warp vs iterm). We should use regex ideally
			// but this works well for now. Log this for debugging.
			//
			// There seems to always be control characters, but I think it's possible for there not to be. The heuristic
			// here can be: if there's characters within 50ms, then assume they are control characters and nuke them.
			select {
			case <-timeoutCh:
			default:
				log.Info("nuked first stdin", "bytes", string(buf[:nr]))
				continue
			}

			// Check for Ctrl+q (ASCII 17)
			if nr == 1 && buf[0] == 17 {
				// Detach from the session
				t.Detach()
				return
			}

			// Forward other input to tmux. Re-snapshot on every iteration (not hoisted)
			// so a mid-session Restore() swap transparently redirects to the new PTY.
			if file := t.lockedPTMX(); file != nil {
				_, _ = file.Write(buf[:nr])
			}
		}
	}()

	t.monitorWindowSize()
	return t.attachCh, nil
}

// DetachSafely disconnects from the current tmux session without panicking
func (t *TmuxSession) DetachSafely() error {
	// Use mutex to prevent concurrent detach operations
	t.detachMutex.Lock()
	defer t.detachMutex.Unlock()

	// Check if we're already detaching or detached
	if t.detaching || t.attachCh == nil {
		return nil // Already detaching or detached
	}

	// Mark as detaching to prevent concurrent operations
	t.detaching = true
	defer func() {
		t.detaching = false
	}()

	var errs []error //nolint:prealloc // size unknown before calling closePTYAndAttachCmd

	// Use centralized PTY + attach process cleanup
	errs = append(errs, t.closePTYAndAttachCmd()...)

	// Clean up attach state safely
	if t.attachCh != nil {
		// Use a select with default to avoid blocking on an already-closed channel
		select {
		case <-t.attachCh:
			// Channel is already closed, nothing to do
		default:
			// Channel is open, safe to close
			close(t.attachCh)
		}
		t.attachCh = nil
	}

	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}

	if t.wg != nil {
		t.wg.Wait()
		t.wg = nil
	}

	t.ctx = nil

	if len(errs) > 0 {
		return fmt.Errorf("errors during detach: %v", errs)
	}
	return nil
}

// Detach disconnects from the current tmux session. It panics if detaching fails. At the moment, there's no
// way to recover from a failed detach.
func (t *TmuxSession) Detach() {
	// Use mutex to prevent concurrent detach operations
	t.detachMutex.Lock()
	defer t.detachMutex.Unlock()

	// Check if we're already detaching or detached
	if t.detaching || t.attachCh == nil {
		return // Already detaching or detached
	}

	// Mark as detaching to prevent concurrent operations
	t.detaching = true
	defer func() {
		t.detaching = false
	}()

	// Use centralized PTY + attach process cleanup
	cleanupErrs := t.closePTYAndAttachCmd()
	if len(cleanupErrs) > 0 {
		// Check if this is a "file already closed" error, which can happen due to race conditions
		isFatalError := false
		for _, cleanupErr := range cleanupErrs {
			if !strings.Contains(cleanupErr.Error(), "file already closed") {
				isFatalError = true
				break
			}
		}

		if isFatalError {
			// This is a fatal error. We can't detach if we can't close the PTY properly.
			msg := fmt.Sprintf("error closing attach pty session: %v", cleanupErrs)
			log.Error("error closing attach pty session", "session", t.sanitizedName, "errs", cleanupErrs)
			panic(msg)
		} else {
			// All errors are "file already closed" - expected in race conditions
			log.Info("PTY already closed during detach (expected in concurrent scenarios)", "session", t.sanitizedName)
		}
	}

	// Attach goroutines should die on EOF due to the ptmx closing. Call
	// t.Restore to set a new t.ptmx.
	if restoreErr := t.Restore(); restoreErr != nil {
		// This is a fatal error. Our invariant that a started TmuxSession always has a valid ptmx is violated.
		msg := fmt.Sprintf("error restoring session after detach: %v", restoreErr)
		log.Error("error restoring session after detach", "session", t.sanitizedName, "err", restoreErr)
		panic(msg)
	}

	// Cancel goroutines created by Attach.
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.wg != nil {
		t.wg.Wait()
		t.wg = nil
	}

	t.ctx = nil

	// Safely close attachCh only if it exists and isn't already closed
	// This is done after goroutines finish tearing down to match original behavior.
	if t.attachCh != nil {
		// Use a select with default to avoid blocking on an already-closed channel
		select {
		case <-t.attachCh:
			// Channel is already closed, nothing to do
		default:
			// Channel is open, safe to close
			close(t.attachCh)
		}
		t.attachCh = nil
	}
}

// lockedPTMX returns the current ptmx pointer (possibly nil) under ptmxMu.
func (t *TmuxSession) lockedPTMX() *os.File {
	t.ptmxMu.Lock()
	defer t.ptmxMu.Unlock()
	return t.ptmx // allow-direct-ptmx-access
}

// ptySnapshot returns the current PTY triple's file, generation, and closed state under
// ptmxMu. Used by AttachToExisting/RestoreWithWorkDir's check-then-act sequence: the
// caller inspects file/closed, and -- if it needs to install a new triple -- runs the
// blocking ptyFactory.Start()/StartWithSize() call unlocked before passing gen to
// tryInstallPTYTriple to install the result race-free.
func (t *TmuxSession) ptySnapshot() (file *os.File, gen uint64, closed bool) {
	t.ptmxMu.Lock()
	defer t.ptmxMu.Unlock()
	return t.ptmx, t.ptyGen, t.ptyClosed // allow-direct-ptmx-access
}

// tryInstallPTYTriple installs a new PTY triple only if ptyGen still matches
// expectedGen (no other install/clear raced it) and the session isn't closed; it bumps
// ptyGen on success. On failure the caller must close its own now-orphaned file/cmd via
// closePTYTriple instead of leaking them.
func (t *TmuxSession) tryInstallPTYTriple(expectedGen uint64, file *os.File, cmd *exec.Cmd, waitOnce *sync.Once) (ok bool, currentFile *os.File, closed bool) {
	t.ptmxMu.Lock()
	defer t.ptmxMu.Unlock()
	if t.ptyClosed {
		return false, nil, true
	}
	if t.ptyGen != expectedGen {
		return false, t.ptmx, false // allow-direct-ptmx-access
	}
	t.ptmx, t.attachCmd, t.attachCmdWaitOnce = file, cmd, waitOnce // allow-direct-ptmx-access
	t.ptyGen++
	return true, file, false
}

// clearPTYTriple atomically captures and clears the PTY triple (safe on an already-nil
// triple) so the caller can run blocking cleanup outside the lock. Clears all three
// fields unconditionally, closing an edge case where a stale attachCmd could survive.
// Also bumps ptyGen, invalidating any in-flight snapshot taken before this clear.
func (t *TmuxSession) clearPTYTriple() (file *os.File, cmd *exec.Cmd, waitOnce *sync.Once) {
	t.ptmxMu.Lock()
	defer t.ptmxMu.Unlock()
	file, cmd, waitOnce = t.ptmx, t.attachCmd, t.attachCmdWaitOnce // allow-direct-ptmx-access
	t.ptmx, t.attachCmd, t.attachCmdWaitOnce = nil, nil, nil       // allow-direct-ptmx-access
	t.ptyGen++
	return file, cmd, waitOnce
}

// closePTYTriple closes the PTY file descriptor and kills+reaps the attach process.
// Extracted so both closePTYAndAttachCmd (the installed triple) and a
// tryInstallPTYTriple CAS-loser (a triple that was started but never installed into t)
// share one blocking-cleanup implementation instead of duplicating it.
func closePTYTriple(file *os.File, cmd *exec.Cmd, waitOnce *sync.Once, sessionName string) []error {
	var errs []error

	// Close PTY file descriptor
	if file != nil {
		if err := file.Close(); err != nil {
			// Only log error if it's not "file already closed" (common in concurrent scenarios)
			if !strings.Contains(err.Error(), "file already closed") {
				errs = append(errs, fmt.Errorf("error closing PTY: %w", err))
			}
		}
	}

	// CRITICAL: Kill the tmux attach-session process to prevent PTY leak
	// Closing the PTY FD does NOT kill the process - it keeps running and consuming PTYs
	if cmd != nil && cmd.Process != nil {
		log.Info("killing orphaned tmux attach process", "session", sessionName, "pid", cmd.Process.Pid)
		if err := cmd.Process.Kill(); err != nil {
			// Process may already be dead, only log if it's a real error
			if !strings.Contains(err.Error(), "process already finished") && !strings.Contains(err.Error(), "no such process") {
				errs = append(errs, fmt.Errorf("error killing attach process: %w", err))
			}
		}
		// Wait for process to be reaped to avoid zombies. Use waitOnce so this
		// call is safe even when RestoreWithWorkDir's diagnostic goroutine also calls Wait.
		if waitOnce != nil {
			waitOnce.Do(func() { _ = cmd.Wait() })
		} else {
			_ = cmd.Wait()
		}
	}

	return errs
}

// closePTYAndAttachCmd closes the PTY and kills+reaps the attach process. CRITICAL:
// always call this when closing a PTY to avoid orphaned tmux attach processes.
// Snapshots the triple under ptmxMu then cleans up outside the lock, so only the first
// concurrent caller does real work; see TestClosePTYAndAttachCmd_OnlyFirstConcurrentCallerPerformsCleanup.
func (t *TmuxSession) closePTYAndAttachCmd() []error {
	file, cmd, waitOnce := t.clearPTYTriple()
	return closePTYTriple(file, cmd, waitOnce, t.sanitizedName)
}

// killSessionIfPresent kills the tmux session when it exists. A remote host that cannot be asked
// yields ErrRemoteUnreachable rather than nil, since nothing was killed; an absent session is fine.
func (t *TmuxSession) killSessionIfPresent() []error {
	killCtx, killCancel := context.WithTimeout(context.Background(), killSessionTimeout)
	defer killCancel()
	if runner := t.commandRunner(); runner.IsRemote() {
		exists, err := t.remoteSessionState(killCtx, runner)
		if err != nil {
			return []error{err}
		}
		if !exists {
			log.Debug("tmux session doesn't exist, no need to kill", "session", t.sanitizedName)
			return nil
		}
		var errs []error
		if err := t.killRemoteSession(killCtx, runner); err != nil {
			errs = append(errs, err)
		} else {
			log.Info("killed remote tmux session", "session", t.sanitizedName)
		}
		t.invalidateExistsCache()
		t.waitForSessionGone(killSessionConfirmTimeout)
		return errs
	}
	if !t.DoesSessionExist() {
		log.Debug("tmux session doesn't exist, no need to kill", "session", t.sanitizedName)
		return nil
	}
	return t.killLocalSession(killCtx)
}

// Closed reports whether Close has run. A closed handle never accepts a PTY again.
func (t *TmuxSession) Closed() bool {
	_, _, closed := t.ptySnapshot()
	return closed
}

// Close terminates the tmux session and cleans up resources. Takes detachMutex (the
// established outer lock over ptmxMu, see ptmxMu's doc comment) for its whole body and
// permanently flips ptyClosed before running any cleanup, so a concurrent
// AttachToExisting()/RestoreWithWorkDir() racing this call can never install a PTY after
// teardown has already started -- tryInstallPTYTriple observes ptyClosed and refuses.
func (t *TmuxSession) Close() error {
	t.detachMutex.Lock()
	defer t.detachMutex.Unlock()

	t.ptmxMu.Lock()
	t.ptyClosed = true
	t.ptyGen++
	t.ptmxMu.Unlock()

	// Our own kill: control mode ending with the session is not an exit to report.
	t.intentionalStop.Store(true)

	// Use centralized PTY + attach process cleanup
	errs := t.closePTYAndAttachCmd()

	errs = append(errs, t.killSessionIfPresent()...)

	// Unregister circuit breaker from global registry to prevent stale entries
	// accumulating in ResetAll() iteration across long-lived processes.
	if t.registryKey != "" {
		executor.GetGlobalRegistry().Unregister(t.registryKey)
	}

	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}

	errMsg := "multiple errors occurred during cleanup:"
	for _, err := range errs {
		errMsg += "\n  - " + err.Error()
	}
	return errors.New(errMsg)
}

// waitForSessionGone polls the tmux server (uncached) until it stops
// reporting the session, up to timeout. `kill-session` returning is not
// synchronous with the server's own session-table update, so a caller that
// checks liveness (e.g. TmuxAlive()) immediately after Close() returns can
// otherwise observe a stale "true" for a few milliseconds.
func (t *TmuxSession) waitForSessionGone(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	sleepDuration := sessionPollInitialDelay
	for t.DoesSessionExistNoCache() {
		if time.Now().After(deadline) {
			log.Warn("tmux server still reports session after kill-session; giving up wait", "session", t.sanitizedName)
			return
		}
		time.Sleep(sleepDuration)
		if sleepDuration < sessionPollMaxDelay {
			sleepDuration *= 2
		}
	}
}

// SetDetachedSize set the width and height of the session while detached. This makes the
// tmux output conform to the specified shape.
func (t *TmuxSession) SetDetachedSize(width, height int) error {
	return t.updateWindowSize(width, height)
}

// ClampWinsizeDim clamps a terminal dimension (columns or rows) coming from
// a resize request (ultimately client-controlled, e.g. a browser's terminal
// widget) to the range representable by pty.Winsize's uint16 fields
// ([1, 65535]) before the narrowing int->uint16 conversion, so an
// out-of-range or negative value can't silently wrap around into a bogus
// terminal size. Exported so session/instance_tmux.go and
// session/procbackend/native_process_manager.go (which build pty.Winsize themselves,
// outside this package) share one implementation instead of duplicating it.
func ClampWinsizeDim(v int) uint16 {
	switch {
	case v < 1:
		return 1
	case v > math.MaxUint16:
		return math.MaxUint16
	default:
		return uint16(v)
	}
}

// updateWindowSize updates the window size of the PTY.
func (t *TmuxSession) updateWindowSize(cols, rows int) error {
	// Check if PTY is valid before attempting to resize
	file := t.lockedPTMX()
	if file == nil {
		return fmt.Errorf("PTY is not initialized")
	}

	// Get the file descriptor value
	fd := int(file.Fd())

	// Check if file descriptor is valid (not closed)
	if fd < 0 {
		return fmt.Errorf("PTY file descriptor is invalid")
	}

	// Additional check: try a simple stat on the file descriptor to verify it's still valid
	// This is more portable than platform-specific ioctl calls
	if _, err := os.Stat(fmt.Sprintf("/dev/fd/%d", fd)); err != nil {
		// If we can't stat the FD, it's likely closed or invalid
		return fmt.Errorf("PTY file descriptor is closed or invalid: %v", err)
	}

	return pty.Setsize(file, &pty.Winsize{
		Rows: ClampWinsizeDim(rows),
		Cols: ClampWinsizeDim(cols),
		X:    0,
		Y:    0,
	})
}

// SetWindowSize allows external callers (like web UI) to set terminal dimensions.
// This is particularly useful for web terminal integration where the browser controls the size.
// This method executes the resize immediately by calling both PTY and tmux resize commands.
func (t *TmuxSession) SetWindowSize(cols, rows int) error {
	// First resize the PTY using the existing method
	if err := t.updateWindowSize(cols, rows); err != nil {
		log.Warn("failed to resize PTY for session", "session", t.sanitizedName, "err", err)
	}

	// Also resize the tmux window itself to ensure the dimensions are applied.
	colsStr := fmt.Sprintf("%d", cols)
	rowsStr := fmt.Sprintf("%d", rows)
	// Bounded to fastLaneCMAttemptTimeout (not cmCtx's 3s) and skipped entirely
	// when the queue is already backed up -- same fix as GetPaneDimensionsPriority
	// (see its doc comment). SetWindowSizeContext's caller (StreamHub.applyNegotiatedSize)
	// shares ONE deadline across this call and the CapturePaneContentRawContext call
	// that follows it; the old cmCtx() 3s budget here, on a backed-up control-mode
	// queue, could burn nearly all of that shared deadline on a doomed resize-window
	// response, leaving the subsequent capture no budget at all (confirmed live:
	// "streamhub: resize caller disconnected or timed out" immediately followed by
	// "exec gate: context deadline exceeded" on the capture, for staplersquad_tymux).
	if t.cmEnabledForBackground() && t.pendingCommandDepth() < controlModeQueueBackpressureThreshold {
		ctx, cancel := context.WithTimeout(context.Background(), fastLaneCMAttemptTimeout)
		defer cancel()
		if _, cmErr := t.sendCMCommand(ctx,
			"resize-window", "-t", t.sanitizedName, "-x", colsStr, "-y", rowsStr); cmErr == nil {
			// Store requested dimensions for future PTY attach connections (via attach-session -x/-y).
			// Widened from the already-clamped uint16 dimension, so this always fits int32.
			t.lastKnownCols.Store(int32(ClampWinsizeDim(cols)))
			t.lastKnownRows.Store(int32(ClampWinsizeDim(rows)))
			return nil
		} else {
			log.Debug("SetWindowSize CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
		}
	}

	// Every path below this point goes through t.cmdExec, which is always
	// local (see buildTmuxCommandContext's doc comment) -- there is no
	// commandRunner()-routed equivalent of this circuit-breaker-gated
	// *exec.Cmd path, mirroring RefreshClient's identical guard/doc comment
	// a few functions below. For a remote session that reaches here (CM
	// disabled entirely, or its resize-window command itself just failed
	// above), silently resizing the LOCAL tmux server's window would be a
	// no-op at best and leave the actual remote tmux pane at the wrong size
	// with no error surfaced to the caller -- refusing outright is strictly
	// safer than that silent no-op. The CM path above is the real
	// remote-appropriate resize mechanism and is always tried first.
	if t.commandRunner().IsRemote() {
		return fmt.Errorf("resize-window: control mode unavailable for remote session %q and there is no local-subprocess fallback for a remote host", t.sanitizedName)
	}

	cmd := t.buildTmuxCommand("resize-window", "-t", t.sanitizedName, "-x", colsStr, "-y", rowsStr)
	if err := runGatedErr(context.Background(), t.serverSocket, func() error {
		return t.cmdExec.Run(cmd)
	}); err != nil {
		log.Error("tmux resize-window failed", "session", t.sanitizedName, "err", err)
		return fmt.Errorf("failed to resize tmux window: %w", err)
	}

	// Store requested dimensions for future PTY attach connections (via attach-session -x/-y).
	// Widened from the already-clamped uint16 dimension, so this always fits int32.
	t.lastKnownCols.Store(int32(ClampWinsizeDim(cols)))
	t.lastKnownRows.Store(int32(ClampWinsizeDim(rows)))
	return nil
}

// recoverFromServerFailure attempts to restart the tmux server and reset circuit breakers.
// It also recreates the keepalive session to prevent the server from dying again.
// For isolated servers (serverSocket != ""), no keepalive is created — the caller
// manages the server's lifecycle directly (e.g., test harnesses).
//
// Only one recovery attempt runs at a time across all sessions. Concurrent callers
// return immediately if a recovery is already in progress (the first caller handles it).
func recoverFromServerFailure(serverSocket, caller string) {
	recoveryMu.Lock()
	if recoveryInFlight {
		recoveryMu.Unlock()
		log.Info("[tmux] server recovery already in progress, skipping", "caller", caller)
		return
	}
	recoveryInFlight = true
	recoveryMu.Unlock()
	defer func() {
		recoveryMu.Lock()
		recoveryInFlight = false
		recoveryMu.Unlock()
	}()

	if _, restartErr := ensureServerRunning(serverSocket); restartErr == nil {
		log.Info("[tmux] server restarted, resetting circuit breakers", "caller", caller)
		executor.GetGlobalRegistry().ResetAll()
		if onServerRecovered != nil {
			go onServerRecovered()
		}
		if serverSocket == "" {
			if keepErr := CreateKeepaliveSession(serverSocket); keepErr != nil {
				log.Warn("[tmux] failed to recreate keepalive session", "err", keepErr)
			}
		}
	} else {
		// Log at ERROR level: if the server cannot be restarted, all session operations
		// will continue to fail until the user manually intervenes.
		// Note: individual user sessions are NOT automatically re-created after recovery;
		// they will be restarted on the next user interaction (e.g., Resume() call).
		log.Error("[tmux] failed to restart tmux server", "caller", caller, "err", restartErr)
	}
}

// listSessionsRaw runs "tmux list-sessions -F #{session_name}" using the provided context.
// On circuit-breaker open it falls back to a direct exec.CombinedOutput call so that
// existence checks always work regardless of breaker state.
// Returns raw combined output and the first error encountered.
func (t *TmuxSession) listSessionsRaw(ctx context.Context) ([]byte, error) {
	if runner := t.commandRunner(); runner.IsRemote() {
		return t.remoteListSessions(ctx, runner)
	}
	// Gated here (not by DoesSessionExist/DoesSessionExistNoCache's callers) so
	// a singleflight-coalesced burst of concurrent callers consumes exactly one
	// exec-gate slot, not one per caller.
	return runGated(ctx, t.serverSocket, func() ([]byte, error) {
		cmdArgs := Socket(t.serverSocket).Args("list-sessions", "-F", "#{session_name}")
		// This *exec.Cmd feeds t.cmdExec's circuit-breaker Run/CombinedOutput
		// methods -- the same pre-existing test-injection seam
		// buildTmuxCommandContext feeds, so it is deliberately left off
		// t.commandRunner() for the same reason (see that function's doc
		// comment). The fallback below, which bypasses cmdExec entirely, IS
		// migrated since it's a direct one-shot execution.
		cmd := safeexec.CommandContext(ctx, ResolveClientForSocket(t.serverSocket), cmdArgs...)
		output, err := t.cmdExec.CombinedOutput(cmd)
		// If the circuit breaker is open, fall back to direct exec.
		// "No sessions" (exit 1 when server running but empty) can cause false circuit
		// breaker trips; the fallback ensures checks always work regardless of breaker state.
		if errors.Is(err, executor.ErrCircuitOpen) {
			runner := t.commandRunner()
			// ResolveClientForSocket only applies locally -- a remote
			// server's binary lives on a different machine, out of reach
			// of the local OS-process lookup it does. wrapRemoteCommand
			// below still uses the pinned Binary() name shipped to the
			// remote host, unchanged from before.
			runName, runArgs := ResolveClientForSocket(t.serverSocket), cmdArgs
			if runner.IsRemote() {
				// Unset $TMUX and force a known-good $TERM before this
				// command reaches a remote tmux server -- see
				// wrapRemoteCommand's doc comment and
				// research/pitfalls.md §2. IsRemote() is the single
				// mechanism gating this, never a type switch on runner
				// (architecture-review.md Blocker 1). Local commands
				// (LocalRunner.IsRemote() == false) are unaffected.
				runName, runArgs = wrapRemoteCommand(Binary(), cmdArgs)
			}
			output, err = runner.Run(ctx, "", runName, runArgs...)
		}
		return output, err
	})
}

// killLocalSession kills this session on the local tmux server, bounded by killCtx.
func (t *TmuxSession) killLocalSession(killCtx context.Context) (errs []error) {
	cmd := t.buildTmuxCommandContext(killCtx, "kill-session", "-t", t.sanitizedName)
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	// The subprocess is bounded by killCtx above (so a hung tmux server
	// genuinely gets killed after killSessionTimeout, matching
	// KillTmuxSessionByTitle's non-cosmetic 5s cap) and run through
	// t.cmdExec -- NOT a standalone executor.MakeTimeoutExecutor, which
	// always shells out to the real OS binary and ignores any executor
	// injected via NewTmuxSessionWithDeps. That bypass previously made
	// Close() kill a real (often nonexistent) tmux socket while a
	// mock-executor-backed test's own liveness checks kept consulting the
	// untouched mock, which never learned the session was killed --
	// see TestSessionRestartWithConversationContinuity/HealthCheckerAutoRestart.
	gatedErr := runGatedErr(context.Background(), t.serverSocket, func() error {
		return t.cmdExec.Run(cmd)
	})
	if err := gatedErr; err != nil {
		// Check if this is the common "session not found" error
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			// Exit code 1 usually means session doesn't exist or was already killed
			log.Info("tmux session was already killed or doesn't exist", "session", t.sanitizedName, "stderr", stderrBuf.String())
		} else {
			errs = append(errs, fmt.Errorf("error killing tmux session: %w", err))
		}
	} else {
		log.Info("successfully killed tmux session", "session", t.sanitizedName)
	}
	t.invalidateExistsCache() // Session was killed, invalidate cache
	// Proactively clear the registry too -- DoesSessionExist()'s registry
	// fast path is checked before the cache, so leaving a stale "exists"
	// entry there would still report the session alive until the async
	// %session-closed control-mode event arrives (see NotifySessionCreated
	// for the symmetric create-side problem this mirrors).
	if notifier, ok := t.registry.(interface{ NotifySessionClosed(string) }); ok {
		notifier.NotifySessionClosed(t.sanitizedName)
	}
	t.waitForSessionGone(killSessionConfirmTimeout)
	return errs
}

// remoteListSessions is `tmux list-sessions` on the remote host. A remote session's existence is a
// question for the remote tmux server, never this machine's, so it bypasses t.cmdExec.
func (t *TmuxSession) remoteListSessions(ctx context.Context, runner CommandRunner) ([]byte, error) {
	name, args := wrapRemoteCommand(Binary(), Socket(t.serverSocket).Args("list-sessions", "-F", "#{session_name}"))
	return runner.Run(ctx, "", name, args...)
}

// killRemoteSession is `tmux kill-session` on the remote host; a session that is already gone is not an error.
func (t *TmuxSession) killRemoteSession(ctx context.Context, runner CommandRunner) error {
	name, args := wrapRemoteCommand(Binary(), Socket(t.serverSocket).Args("kill-session", "-t", t.sanitizedName))
	out, err := runner.Run(ctx, "", name, args...)
	if err == nil {
		return nil
	}
	exists, probeErr := t.remoteSessionState(ctx, runner)
	if probeErr != nil {
		return probeErr
	}
	if exists {
		return fmt.Errorf("error killing remote tmux session: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// remoteCapturePane is `tmux capture-pane -p` on the remote host. The local tmux has no such pane,
// so a remote session must never reach the local capture path; flags are the variant's extras.
func (t *TmuxSession) remoteCapturePane(ctx context.Context, runner CommandRunner, flags ...string) (string, error) {
	args := append(append([]string{"capture-pane", "-p"}, flags...), "-t", t.sanitizedName)
	name, runArgs := wrapRemoteCommand(Binary(), Socket(t.serverSocket).Args(args...))
	out, err := runner.Run(ctx, "", name, runArgs...)
	if err != nil {
		return "", fmt.Errorf("error capturing remote pane content for session '%s': %w", t.sanitizedName, err)
	}
	return sanitizeUTF8String(out), nil
}

// listSessionsRawPriority mirrors listSessionsRaw but routes the subprocess
// through the resync exec-gate fast lane (runFastLaneSubprocess) instead of
// the default pool (runGated). Used only by doesSessionExistNoCachePriority,
// itself used only by Start()'s post-creation confirmation check/poll loop --
// see that call site's comment for why a false negative there must come from
// the session genuinely not existing yet, never from default-pool exec-gate
// congestion.
func (t *TmuxSession) listSessionsRawPriority(ctx context.Context) ([]byte, error) {
	if runner := t.commandRunner(); runner.IsRemote() {
		return t.remoteListSessions(ctx, runner)
	}
	return runFastLaneSubprocess(ctx, t.serverSocket, func(ctx context.Context) ([]byte, error) {
		cmdArgs := Socket(t.serverSocket).Args("list-sessions", "-F", "#{session_name}")
		cmd := safeexec.CommandContext(ctx, ResolveClientForSocket(t.serverSocket), cmdArgs...)
		output, err := t.cmdExec.CombinedOutput(cmd)
		if errors.Is(err, executor.ErrCircuitOpen) {
			runner := t.commandRunner()
			// See listSessionsRaw's identical fallback for why this is
			// local-only: ResolveClientForSocket can't see a remote host's
			// processes, so the remote branch keeps using Binary() as before.
			runName, runArgs := ResolveClientForSocket(t.serverSocket), cmdArgs
			if runner.IsRemote() {
				runName, runArgs = wrapRemoteCommand(Binary(), cmdArgs)
			}
			output, err = runner.Run(ctx, "", runName, runArgs...)
		}
		return output, err
	})
}

// doesSessionExistNoCachePriority mirrors DoesSessionExistNoCache but calls
// listSessionsRawPriority instead of listSessionsRaw, so it can't be starved
// by ordinary tmux exec traffic on the default pool. Not a general-purpose
// replacement for DoesSessionExistNoCache: high-frequency callers (health
// checks, resync) should stay on the default pool so this one-shot,
// latency-sensitive check doesn't itself get crowded out by them on the fast
// lane. Single caller (Start()), so unlike DoesSessionExistNoCache it doesn't
// need singleflight coalescing.
func (t *TmuxSession) doesSessionExistNoCachePriority() bool {
	if t == nil {
		return false
	}
	if t.registryConfirmsExists(t.sanitizedName) {
		return true
	}

	ctx, cancel := context.WithTimeout(context.Background(), ResyncFastLaneTimeout)
	defer cancel()
	output, err := t.listSessionsRawPriority(ctx)
	if err != nil {
		log.Warn("doesSessionExistNoCachePriority: tmux list-sessions failed", "session", t.sanitizedName, "serverSocket", t.serverSocket, "err", err, "output", string(output))
		return false
	}
	for _, session := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if session == t.sanitizedName {
			return true
		}
	}
	return false
}

// registryConfirmsExists reports whether the push-based registry is healthy
// and affirmatively confirms that session name exists. A `false` result only
// means "the registry didn't confirm it" — it does NOT mean the session is
// absent, since the registry may be lagging behind tmux reality (e.g. the
// %session-created event has not been delivered yet, or a synchronous
// NotifySessionCreated call hasn't landed). Callers must always fall through
// to a cache/subprocess check for an authoritative negative; only a `true`
// result here is trustworthy on its own.
func (t *TmuxSession) registryConfirmsExists(name string) bool {
	// The registry tracks this machine's tmux server; a same-named local session proves nothing
	// about the remote one.
	if t.commandRunner().IsRemote() {
		return false
	}
	return t.registry != nil && t.registry.IsHealthy() && t.registry.SessionExists(name)
}

func (t *TmuxSession) DoesSessionExist() bool {
	if t == nil {
		return false
	}
	// Fast path: use the push-based registry when it confirms the session
	// exists. See registryConfirmsExists for why a false here isn't trusted.
	if t.registryConfirmsExists(t.sanitizedName) {
		return true
	}

	// Fast path: lock-free atomic load.
	if v := t.existsCache.Load(); v != nil {
		state := v.(existsCacheState)
		if !state.time.IsZero() && time.Since(state.time) < t.existsCacheTTL {
			return state.exists
		}
	}

	// Slow path: coalesce concurrent misses via singleflight.
	// No lock is held during the subprocess — fixes the previous anti-pattern
	// of holding existsCacheMutex across listSessionsRaw (a subprocess call).
	v, _, _ := t.existsSF.Do("", func() (interface{}, error) {
		ctx, cancel := context.WithTimeout(context.Background(), sessionExistsTimeout)
		defer cancel()
		output, err := t.listSessionsRaw(ctx)

		// A remote host that did not answer is unknown, not absent: the bool answer is still
		// false, but it is not cached so the next call asks again (ProbeRemoteSession reports it).
		unanswered := err != nil && t.commandRunner().IsRemote() && !hasExitStatus(err)

		if ctx.Err() == context.DeadlineExceeded {
			log.Warn("timeout checking if tmux session exists", "session", t.sanitizedName)
			if !unanswered {
				t.existsCache.Store(existsCacheState{exists: false, time: time.Now()})
			}
			return false, nil
		}

		if err != nil {
			needsRecovery := t.serverSocket == "" && serverNotRunning(output) && !t.commandRunner().IsRemote()
			if !unanswered {
				t.existsCache.Store(existsCacheState{exists: false, time: time.Now()})
			}
			if needsRecovery {
				recoverFromServerFailure(t.serverSocket, "DoesSessionExist")
			}
			return false, nil
		}

		sessions := strings.Split(strings.TrimSpace(string(output)), "\n")
		exists := false
		for _, session := range sessions {
			if session == t.sanitizedName {
				exists = true
				break
			}
		}
		t.existsCache.Store(existsCacheState{exists: exists, time: time.Now()})
		return exists, nil
	})
	return v.(bool)
}

// invalidateExistsCache clears the session existence cache to force a fresh check.
func (t *TmuxSession) invalidateExistsCache() {
	t.existsCache.Store(existsCacheState{}) // zero time = cache invalid
}

// DoesSessionExistNoCache checks if session exists WITHOUT using the
// time-based cache. This is used for critical validation before session
// creation to ensure we have the most up-to-date information about session
// existence.
//
// Concurrent callers (health checker, hibernation sweeper, the session-create
// retry loop, bulk instance restore, etc.) are coalesced via noCacheSF into a
// single in-flight subprocess — this keeps the "always fresh" contract (no
// TTL) while eliminating the redundant concurrent tmux subprocess spawns that
// used to hit an already-serialized single-threaded tmux server one-for-one
// with callers.
func (t *TmuxSession) DoesSessionExistNoCache() bool {
	if t == nil {
		return false
	}

	// Fast path: use the push-based registry when it confirms the session
	// exists. A registry `true` reflects either a delivered CM event or a
	// synchronous NotifySessionCreated call, so it's as authoritative as a
	// fresh subprocess check. See registryConfirmsExists for why a false
	// here isn't trusted — always fall through to the subprocess path below
	// for an authoritative negative, preserving this function's "always
	// fresh" contract.
	if t.registryConfirmsExists(t.sanitizedName) {
		return true
	}

	v, _, _ := t.noCacheSF.Do("", func() (interface{}, error) {
		// Direct check without cache — use a longer timeout for critical validation.
		ctx, cancel := context.WithTimeout(context.Background(), sessionExistsNoCacheTimeout)
		defer cancel()

		output, err := t.listSessionsRaw(ctx)
		if err != nil {
			// output is included: the Go error alone (e.g. "exit status 1") never
			// carries tmux's own stderr text (e.g. "no server running on <socket>",
			// "error connecting to <socket> (No such file or directory)"), which is
			// the one piece of evidence that actually distinguishes "server never
			// came up" from "server up but genuinely doesn't have this session yet"
			// -- see the incident this comment documents in PR #445.
			log.Warn("DoesSessionExistNoCache: tmux list-sessions failed", "session", t.sanitizedName, "serverSocket", t.serverSocket, "err", err, "output", string(output))
			// Only attempt auto-recovery for the default server (not isolated test servers).
			if t.serverSocket == "" && serverNotRunning(output) && !t.commandRunner().IsRemote() {
				recoverFromServerFailure(t.serverSocket, "DoesSessionExistNoCache")
			}
			return false, nil
		}

		// Parse and log ALL sessions for debugging
		sessions := strings.Split(strings.TrimSpace(string(output)), "\n")
		log.Info("DoesSessionExistNoCache: checking for session in tmux sessions", "session", t.sanitizedName, "sessions", sessions)

		for _, session := range sessions {
			if session == t.sanitizedName {
				return true, nil
			}
		}
		return false, nil
	})
	return v.(bool)
}

// RefreshClient forces the process running inside the pane to redraw at the
// current dimensions, by sending SIGWINCH to the pane's PID.
//
// It deliberately does not call "refresh-client -t <session>": -t names a
// *client* (tmux matches it against client names/ttys only, cmd_find_client in
// cmd-find.c, unchanged 3.4 -> 3.8), so a session name always fails with
// "can't find client", over control mode and as a subprocess alike.
func (t *TmuxSession) RefreshClient() error {
	// display-message below goes through t.cmdExec, which is always local
	// (see buildTmuxCommandContext's doc comment), and the kill goes through
	// t.commandRunner(); for a remote session that would resolve a LOCAL pane
	// PID and signal it on the REMOTE host. Refuse instead.
	if t.commandRunner().IsRemote() {
		return fmt.Errorf("refresh-client: no remote implementation for session %q (display-message/kill would target the wrong host)", t.sanitizedName)
	}

	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName, "#{pane_pid}")
	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return fmt.Errorf("failed to get pane PID: %w", err)
	}

	panePID := strings.TrimSpace(string(output))
	winchCtx, winchCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer winchCancel()
	// Deliberately NOT wrapped via wrapRemoteCommand: "kill" never reads
	// $TERM or $TMUX, so the wrapper closes no pitfall here. t.commandRunner()
	// is LocalRunner{} on this path (the IsRemote() guard above already
	// returned for a remote one), so this targets the host panePID was
	// resolved on.
	if _, err := t.commandRunner().Run(winchCtx, "", "kill", "-WINCH", panePID); err != nil {
		return fmt.Errorf("failed to send SIGWINCH: %w", err)
	}
	return nil
}

// cmEnabledForBackground returns true when CM is available AND the normal-priority
// send queue has room. Background ops skip CM when the queue is backed up — they
// fall back to subprocess so that the queue stays clear for high-priority user input.
func (t *TmuxSession) cmEnabledForBackground() bool {
	if !cmCommandsEnabled.Load() {
		return false
	}
	t.controlModeSubMu.RLock()
	ch := t.normPriSendCh
	t.controlModeSubMu.RUnlock()
	return ch != nil && len(ch) == 0
}

// cmCtx returns a 3-second context for use with sendCMCommand.
func cmCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}

// capturePaneFailureLogArgs records the spawn-failure counter and
// exists-cache invalidation every capture-pane variant below performs on a
// failed subprocess call, and returns the log args (with stderr appended when
// available) for the caller's own log.Warn — each variant's message and
// error-wrap verb (%v vs %w) still differ, so those stay at the call site.
func (t *TmuxSession) capturePaneFailureLogArgs(err error) []any {
	recordFailure(time.Now())
	t.invalidateExistsCache()
	logArgs := []any{"session", t.sanitizedName, "err", err}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		logArgs = append(logArgs, "stderr", strings.TrimSpace(string(exitErr.Stderr)))
	}
	return logArgs
}

// defaultCapturePaneTimeout bounds the zero-arg CapturePaneContent* wrappers'
// subprocess execution. runGated/runGatedWith's context.WithTimeout only
// bounds the exec-gate *wait*, not the tmux subprocess call itself (fn()) --
// without this, a caller with no context of its own (context.Background())
// would have no upper bound at all on the capture-pane call, letting a
// wedged tmux server block the calling goroutine indefinitely.
const defaultCapturePaneTimeout = 10 * time.Second

// CapturePaneContent captures the content of the tmux pane.
// When STAPLER_SQUAD_CM_COMMANDS=true and control mode is running, the query is sent
// over the control mode stdin pipe (zero new subprocesses); otherwise falls back to subprocess.
func (t *TmuxSession) CapturePaneContent() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultCapturePaneTimeout)
	defer cancel()
	return t.CapturePaneContentContext(ctx)
}

// CapturePaneContentContext is CapturePaneContent with an external context
// threaded onto the subprocess call itself (not just the exec-gate wait), so
// a caller that cancels ctx can kill an already-running capture-pane process
// rather than only giving up on waiting for a free gate slot. Added for the
// SessionDriver polling path (session.PreviewContext), whose stop channel
// needs to interrupt a capture-pane call already in flight, not just abandon
// the wait for one — see session/driver/session_driver.go's stop/join mechanism.
func (t *TmuxSession) CapturePaneContentContext(ctx context.Context) (string, error) {
	// Short-circuit on a session already known gone via the cached/coalesced
	// DoesSessionExist() check, instead of forking capture-pane and letting it
	// fail. Without this, a caller polling a dead session (e.g. SessionDriver's
	// 2s tick, or ExternalTmuxStreamer's 100ms fallback poll) re-forked and
	// re-failed every single tick forever — measured in production as a
	// sustained ~39% subprocess-spawn failure rate, almost entirely wasted
	// ForkLock-contended forks against panes that were already gone.
	if !t.DoesSessionExist() {
		return "", fmt.Errorf("error capturing pane content for session '%s': %w", t.sanitizedName, ErrSessionNotFound)
	}
	if runner := t.commandRunner(); runner.IsRemote() {
		return t.remoteCapturePane(ctx, runner, "-e", "-J")
	}
	if t.cmEnabledForBackground() {
		// Derived from the caller's ctx (not cmCtx()'s independent
		// context.Background()) so a caller cancellation propagates into this
		// branch too, while the 3s bound still caps worst-case latency — see
		// this method's doc comment on why callers need cancellation to reach
		// an in-flight capture, not just the exec-gate wait.
		cmCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		body, cmErr := t.sendCMCommand(cmCtx, "capture-pane", "-p", "-e", "-J", "-t", t.sanitizedName)
		if cmErr == nil {
			return sanitizeUTF8String([]byte(body)), nil
		}
		log.Debug("CapturePaneContent CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	cmd := t.buildTmuxCommandContext(ctx, "capture-pane", "-p", "-e", "-J", "-t", t.sanitizedName)
	recordSpawn(time.Now())
	output, err := runGated(ctx, t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		// capturePaneFailureLogArgs invalidates the exists-cache so TmuxAlive()
		// returns false on the next call without waiting for the 5-second TTL,
		// preventing repeated ERROR-level subprocess failures when a session has
		// died and the registry hasn't caught up yet.
		log.Warn("failed to capture pane content for session", t.capturePaneFailureLogArgs(err)...)
		// %w (not %v): preserves the error chain so a caller-side
		// errors.Is(err, context.Canceled/DeadlineExceeded) check (e.g.
		// Instance.PreviewContext) can still see through this wrap when the
		// underlying failure was ctx cancellation rather than a genuine
		// subprocess/capture error.
		return "", fmt.Errorf("error capturing pane content for session '%s': %w", t.sanitizedName, err)
	}
	return sanitizeUTF8String(output), nil
}

// CapturePaneContentPriority mirrors CapturePaneContent but routes the
// subprocess call through the resync exec-gate fast lane (runGatedFastLane)
// instead of the default pool (runGated), so resync-triggered captures don't
// queue behind ordinary tmux exec traffic on the same server socket
// (Epic 4.2, terminal:resync-exec-gate-fast-lane). It does not use the
// control-mode path, unlike CapturePaneContent — resync callers need the
// isolation the subprocess gate provides, and control mode has no gate to
// isolate against.
func (t *TmuxSession) CapturePaneContentPriority() (string, error) {
	// See CapturePaneContentContext's identical guard: skip the fork entirely
	// against a session already known gone.
	if !t.DoesSessionExist() {
		return "", fmt.Errorf("error capturing pane content for session '%s': %w", t.sanitizedName, ErrSessionNotFound)
	}
	// No caller currently chains this with other fast-lane calls in one
	// operation, so a fresh, self-contained deadline is correct here — see
	// CapturePaneContentRawPriority's doc comment for the case where that
	// wouldn't be true.
	ctx, cancel := context.WithTimeout(context.Background(), ResyncFastLaneTimeout)
	defer cancel()
	if runner := t.commandRunner(); runner.IsRemote() {
		return t.remoteCapturePane(ctx, runner, "-e", "-J")
	}
	recordSpawn(time.Now())
	output, err := runFastLaneSubprocess(ctx, t.serverSocket, func(ctx context.Context) ([]byte, error) {
		cmd := t.buildTmuxCommandContext(ctx, "capture-pane", "-p", "-e", "-J", "-t", t.sanitizedName)
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		log.Warn("failed to capture pane content for session (fast lane)", t.capturePaneFailureLogArgs(err)...)
		return "", fmt.Errorf("error capturing pane content for session '%s': %v", t.sanitizedName, err)
	}
	return sanitizeUTF8String(output), nil
}

// CapturePaneContentRawPriority mirrors CapturePaneContentPriority but
// without -J, for the same reason CapturePaneContentRaw omits it from
// CapturePaneContent (see its doc comment): a fast-lane caller that will
// replay the result into a live terminal emulator needs tmux's own wrap
// points and cursor-positioning codes intact, not joined/stripped by -J.
//
// ctx is caller-supplied — see runFastLaneSubprocess's doc comment: this is
// typically the last of several fast-lane calls handleCurrentPaneRequest
// makes for one resync (refresh-client x3, a dimension verify, then this),
// so it must share the same overall deadline as its siblings rather than get
// its own fresh ResyncFastLaneTimeout allowance.
func (t *TmuxSession) CapturePaneContentRawPriority(ctx context.Context) (string, error) {
	// See CapturePaneContentContext's identical guard: skip the fork entirely
	// against a session already known gone.
	if !t.DoesSessionExist() {
		return "", fmt.Errorf("error capturing raw pane content for session '%s': %w", t.sanitizedName, ErrSessionNotFound)
	}
	if runner := t.commandRunner(); runner.IsRemote() {
		return t.remoteCapturePane(ctx, runner, "-e")
	}
	recordSpawn(time.Now())
	output, err := runFastLaneSubprocess(ctx, t.serverSocket, func(ctx context.Context) ([]byte, error) {
		cmd := t.buildTmuxCommandContext(ctx, "capture-pane", "-p", "-e", "-t", t.sanitizedName)
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		log.Warn("failed to capture raw pane content for session (fast lane)", t.capturePaneFailureLogArgs(err)...)
		return "", fmt.Errorf("error capturing raw pane content for session '%s': %w", t.sanitizedName, err)
	}
	return sanitizeUTF8String(output), nil
}

// RefreshClientPriority is the resync fast lane's refresh step. It spawns
// nothing: the previous body ran "refresh-client -t <session>", which tmux
// always rejects with "can't find client" (-t takes a client, not a session;
// see RefreshClient), so each call cost a failed fork plus a Warn log and
// refreshed nothing. Returning nil keeps the observable behaviour (no redraw
// signal is sent on this lane) without the fork. ctx is unused; the signature
// stays so the resync caller's shared-deadline plumbing is unchanged.
func (t *TmuxSession) RefreshClientPriority(_ context.Context) error {
	return nil
}

// CapturePaneContentRaw captures the pane content with ANSI codes preserved and WITHOUT joining wrapped lines.
// This is essential for hybrid streaming where we need to preserve exact cursor positioning.
// The -J flag (join wrapped lines) strips cursor positioning codes, breaking TUI rendering.
func (t *TmuxSession) CapturePaneContentRaw() (string, error) {
	if runner := t.commandRunner(); runner.IsRemote() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultCapturePaneTimeout)
		defer cancel()
		return t.remoteCapturePane(ctx, runner, "-e")
	}
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx, "capture-pane", "-p", "-e", "-t", t.sanitizedName)
		if cmErr == nil {
			return sanitizeUTF8String([]byte(body)), nil
		}
		log.Debug("CapturePaneContentRaw CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultCapturePaneTimeout)
	defer cancel()
	cmd := t.buildTmuxCommandContext(ctx, "capture-pane", "-p", "-e", "-t", t.sanitizedName)
	recordSpawn(time.Now())
	output, err := runGated(ctx, t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		recordFailure(time.Now())
		t.invalidateExistsCache()
		log.Warn("failed to capture raw pane content for session", "session", t.sanitizedName, "err", err)
		return "", fmt.Errorf("error capturing raw pane content: %w", err)
	}
	return sanitizeUTF8String(output), nil
}

// CapturePaneContentWithOptions captures the pane content with additional options.
// start and end specify the starting and ending line numbers (use "-" for the start/end of history).
func (t *TmuxSession) CapturePaneContentWithOptions(start, end string) (string, error) {
	if runner := t.commandRunner(); runner.IsRemote() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultCapturePaneTimeout)
		defer cancel()
		return t.remoteCapturePane(ctx, runner, "-e", "-J", "-S", start, "-E", end)
	}
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx, "capture-pane", "-p", "-e", "-J",
			"-S", start, "-E", end, "-t", t.sanitizedName)
		if cmErr == nil {
			return sanitizeUTF8String([]byte(body)), nil
		}
		log.Debug("CapturePaneContentWithOptions CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultCapturePaneTimeout)
	defer cancel()
	cmd := t.buildTmuxCommandContext(ctx, "capture-pane", "-p", "-e", "-J", "-S", start, "-E", end, "-t", t.sanitizedName)
	output, err := runGated(ctx, t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return "", fmt.Errorf("failed to capture tmux pane content with options: %v", err)
	}
	return sanitizeUTF8String(output), nil
}

// HasMeaningfulContent checks if the terminal output contains meaningful content
// (excluding tmux status banners). This is used to determine if the session has
// produced actual output versus just tmux status line updates.
func (t *TmuxSession) HasMeaningfulContent(content string) bool {
	if t.bannerFilter == nil {
		// No banner filter available, assume all content is meaningful
		return len(strings.TrimSpace(content)) > 0
	}
	return t.bannerFilter.HasMeaningfulContent(content)
}

// FilterBanners removes tmux status banners from terminal output.
// This is useful for processing terminal output while excluding tmux status lines.
func (t *TmuxSession) FilterBanners(content string) (filteredContent string, bannersRemoved int) {
	if t.bannerFilter == nil {
		// No banner filter available, return content as-is
		return content, 0
	}
	return t.bannerFilter.FilterBannersFromText(content)
}

// GetCursorPosition returns the current cursor position in the tmux pane.
// Returns cursor X (column) and Y (row) coordinates, both 0-based.
func (t *TmuxSession) GetCursorPosition() (x, y int, err error) {
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx,
			"display-message", "-p", "-t", t.sanitizedName, "'#{cursor_x} #{cursor_y}'")
		if cmErr == nil {
			var cx, cy int
			if _, parseErr := fmt.Sscanf(strings.TrimSpace(body), "%d %d", &cx, &cy); parseErr == nil {
				return cx, cy, nil
			}
		}
		log.Debug("GetCursorPosition CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName,
		"#{cursor_x} #{cursor_y}")

	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get cursor position for session '%s': %w", t.sanitizedName, err)
	}

	var cursorX, cursorY int
	_, err = fmt.Sscanf(strings.TrimSpace(string(output)), "%d %d", &cursorX, &cursorY)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse cursor position '%s': %w", string(output), err)
	}

	return cursorX, cursorY, nil
}

// IsAlternateScreenActive reports whether the pane is currently showing its
// alternate screen buffer, via tmux's own `#{alternate_on}` format variable
// -- tmux already tracks this internally, so this is a direct query rather
// than inference from observed byte transitions. Used to bootstrap
// Instance.AltScreenActive (session/instance.go's ObserveAltScreenTransition)
// for a session whose alt-screen entry happened before any control-mode/hub
// output tap started observing it, which byte-stream tracking alone can
// never recover (found while building the app-scrollback-forwarding E2E
// suite: this is the common case for a session opened moments after it was
// created, not an edge case).
func (t *TmuxSession) IsAlternateScreenActive() (bool, error) {
	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName, "#{alternate_on}")
	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return false, fmt.Errorf("failed to query alternate screen state for session '%s': %w", t.sanitizedName, err)
	}
	return strings.TrimSpace(string(output)) == "1", nil
}

// GetPaneDimensions returns the current dimensions of the tmux pane.
// Returns width (columns) and height (rows).
//
// When STAPLER_SQUAD_CM_COMMANDS=true and control mode is running, the query is sent
// over the existing control mode stdin pipe (zero new subprocesses). Otherwise it falls
// back to the original subprocess path.
func (t *TmuxSession) GetPaneDimensions() (width, height int, err error) {
	if t.cmEnabledForBackground() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx,
			"display-message", "-p", "-t", t.sanitizedName, "'#{pane_width} #{pane_height}'")
		if cmErr == nil {
			var paneWidth, paneHeight int
			if _, parseErr := fmt.Sscanf(strings.TrimSpace(body), "%d %d", &paneWidth, &paneHeight); parseErr == nil {
				return paneWidth, paneHeight, nil
			}
		}
		log.Debug("GetPaneDimensions CM path failed, falling back to subprocess", "session", t.sanitizedName, "err", cmErr)
	}

	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName,
		"#{pane_width} #{pane_height}")

	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get pane dimensions for session '%s': %w", t.sanitizedName, err)
	}

	// Parse "width height" format
	var paneWidth, paneHeight int
	_, err = fmt.Sscanf(strings.TrimSpace(string(output)), "%d %d", &paneWidth, &paneHeight)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse pane dimensions '%s': %w", string(output), err)
	}

	return paneWidth, paneHeight, nil
}

// fastLaneCMAttemptTimeout bounds GetPaneDimensionsPriority's own
// control-mode attempt to a small slice of the shared resync budget
// (handleCurrentPaneRequest's single ResyncFastLaneTimeout, 3s total),
// rather than layering a full independent allowance on top of it — a
// backed-up control-mode queue could otherwise consume nearly the entire
// shared deadline on one doomed attempt, starving every fast-lane step that
// follows. Called twice per resync (initial check + post-resize verify), so
// the worst case here is 2x this value, well under the 3s total.
const fastLaneCMAttemptTimeout = 300 * time.Millisecond

// controlModeQueueBackpressureThreshold is the pending-command depth past
// which a new control-mode command is treated as certain to time out rather
// than worth even fastLaneCMAttemptTimeout's bounded wait -- tmux answers
// %begin/%end responses strictly in FIFO order, so a command joining a queue
// already this deep cannot possibly get an answer within either budget.
// Normal depth observed in practice is single digits; 20 is a conservative
// floor well below the 107-115 seen during the confirmed incident.
const controlModeQueueBackpressureThreshold = 20

// GetPaneDimensionsPriority mirrors GetPaneDimensions' control-mode-first
// behavior, but routes its subprocess fallback through the resync exec-gate
// fast lane (with a caller-supplied, shared ctx — see
// CapturePaneContentRawPriority's doc comment) instead of the default pool
// with no subprocess-level bound at all. handleCurrentPaneRequest's
// resize-through-verify path calls GetPaneDimensions twice per resync (an
// initial check, then a post-resize verify); when control mode isn't
// available and it falls through to a subprocess, that call needs the same
// fast-lane isolation and shared deadline as the refresh/capture calls
// around it, not the unbounded default-pool path.
func (t *TmuxSession) GetPaneDimensionsPriority(ctx context.Context) (width, height int, err error) {
	if t.cmEnabledForBackground() && t.pendingCommandDepth() < controlModeQueueBackpressureThreshold {
		cmCtx, cancel := context.WithTimeout(ctx, fastLaneCMAttemptTimeout)
		defer cancel()
		body, cmErr := t.sendCMCommand(cmCtx,
			"display-message", "-p", "-t", t.sanitizedName, "'#{pane_width} #{pane_height}'")
		if cmErr == nil {
			var paneWidth, paneHeight int
			if _, parseErr := fmt.Sscanf(strings.TrimSpace(body), "%d %d", &paneWidth, &paneHeight); parseErr == nil {
				return paneWidth, paneHeight, nil
			}
		}
		log.Debug("GetPaneDimensionsPriority CM path failed, falling back to subprocess", "session", t.sanitizedName, "err", cmErr)
	}

	output, err := runFastLaneSubprocess(ctx, t.serverSocket, func(ctx context.Context) ([]byte, error) {
		cmd := t.buildTmuxCommandContext(ctx, "display-message", "-p", "-t", t.sanitizedName,
			"#{pane_width} #{pane_height}")
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get pane dimensions for session '%s' (fast lane): %w", t.sanitizedName, err)
	}

	var paneWidth, paneHeight int
	_, err = fmt.Sscanf(strings.TrimSpace(string(output)), "%d %d", &paneWidth, &paneHeight)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse pane dimensions '%s': %w", string(output), err)
	}

	return paneWidth, paneHeight, nil
}

// CleanupSessions kills all tmux sessions that start with "session-" on the default server
func CleanupSessions(cmdExec executor.Executor) error {
	return CleanupSessionsOnServer(cmdExec, "")
}

// CleanupSessionsOnServer kills all tmux sessions that start with "session-" on a specific server
// serverSocket: socket name for server isolation, empty string for default server
//
// The two safeexec.CommandContext calls below are deliberately left off the
// CommandRunner seam: both feed the caller-injected cmdExec (executor.Executor)
// for test-injection/circuit-breaking, the same pre-existing, orthogonal seam
// documented on buildTmuxCommandContext -- not the local/remote-host seam this
// phase introduces.
func CleanupSessionsOnServer(cmdExec executor.Executor, serverSocket string) error {
	// Resolve once, here -- not per-command below. Without this, an empty
	// serverSocket always meant the real, shared default tmux socket
	// unconditionally, including inside a `go test` binary, letting this
	// enumerate-and-kill-by-prefix function target sessions belonging to a
	// separate, currently-running stapler-squad process. See ResolveSocket's
	// doc comment for the incident history this closes.
	socket := ResolveSocket(serverSocket)

	// First try to list sessions
	lsCtx, lsCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer lsCancel()
	output, err := runGated(lsCtx, serverSocket, func() ([]byte, error) {
		cmd := safeexec.CommandContext(lsCtx, ResolveClientForSocket(serverSocket), socket.Args("ls")...)
		return cmdExec.Output(cmd)
	})

	// If there's an error and it's because no server is running, that's fine
	// Exit code 1 typically means no sessions exist
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return nil // No sessions to clean up
		}
		return fmt.Errorf("failed to list tmux sessions: %v", err)
	}

	re := regexp.MustCompile(fmt.Sprintf(`%s.*:`, TmuxPrefix))
	matches := re.FindAllString(string(output), -1)
	for i, match := range matches {
		matches[i] = match[:strings.Index(match, ":")]
	}

	for _, match := range matches {
		log.Info("cleaning up session", "session", match)
		killCtx, killCancel := context.WithTimeout(context.Background(), 5*time.Second)
		runErr := runGatedErr(killCtx, serverSocket, func() error {
			killCmd := safeexec.CommandContext(killCtx, ResolveClientForSocket(serverSocket), socket.Args("kill-session", "-t", match)...)
			return cmdExec.Run(killCmd)
		})
		killCancel()
		if runErr != nil {
			return fmt.Errorf("failed to kill tmux session %s: %v", match, runErr)
		}
	}
	return nil
}

// sanitizerInitialCap is the pre-allocated capacity for each pooled strings.Builder.
// Sized to cover typical tmux pane output without reallocation.
const sanitizerInitialCap = 4096

// sanitizerPool reuses strings.Builder allocations across sanitizeUTF8String calls.
var sanitizerPool = sync.Pool{New: func() any {
	b := new(strings.Builder)
	b.Grow(sanitizerInitialCap)
	return b
}}

// sanitizeUTF8String converts raw bytes to valid UTF-8 string, replacing invalid sequences
// This prevents xterm.js parsing errors from invalid byte sequences while maintaining
// terminal formatting and color information
func sanitizeUTF8String(rawBytes []byte) string {
	if len(rawBytes) == 0 {
		return ""
	}

	result := sanitizerPool.Get().(*strings.Builder)
	result.Reset()
	// result.String() below copies bytes into a new string before defer fires, so
	// returning the copy and then returning result to the pool is safe.
	defer sanitizerPool.Put(result)
	inEscape := false

	for i := 0; i < len(rawBytes); {
		// Start of ANSI escape sequence
		if rawBytes[i] == '\x1b' {
			inEscape = true
			result.WriteByte(rawBytes[i])
			i++
			continue
		}

		// Inside ANSI escape sequence - preserve all bytes
		if inEscape {
			b := rawBytes[i]
			result.WriteByte(b)
			// End of escape sequence (letter terminates most ANSI sequences)
			if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') {
				inEscape = false
			}
			i++
			continue
		}

		// Outside escape sequences - handle UTF-8 and control characters
		r, size := utf8.DecodeRune(rawBytes[i:])

		if r == utf8.RuneError && size == 1 {
			// Invalid UTF-8 byte - replace with replacement character
			result.WriteString("")
			i++
		} else if r < 32 {
			// Control character - allow common terminal chars
			switch r {
			case '\t', '\n', '\r':
				result.WriteRune(r) // Keep tab, newline, carriage return
			case 7, 8:
				result.WriteRune(r) // Keep bell (BEL) and backspace (BS)
			default:
				// Replace other control characters with space to prevent parsing issues
				result.WriteByte(' ')
			}
			i += size
		} else {
			// Valid UTF-8 character
			result.WriteRune(r)
			i += size
		}
	}

	return result.String()
}

// GetPaneCurrentPath returns the current working directory of the tmux pane.
// This is used by CaptureCurrentState to persist cwd before shutdown for cold restore.
func (t *TmuxSession) GetPaneCurrentPath() (string, error) {
	// See CapturePaneContentContext's identical guard: skip the fork entirely
	// against a session already known gone.
	if !t.DoesSessionExist() {
		return "", fmt.Errorf("failed to get pane path for session '%s': %w", t.sanitizedName, ErrSessionNotFound)
	}
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx,
			"display-message", "-p", "-t", t.sanitizedName, "#{pane_current_path}")
		if cmErr == nil {
			return strings.TrimSpace(body), nil
		}
		log.Debug("GetPaneCurrentPath CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName,
		"#{pane_current_path}")

	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return "", fmt.Errorf("failed to get pane path for session '%s': %w", t.sanitizedName, err)
	}

	return strings.TrimSpace(string(output)), nil
}

// GetPanePID returns the PID of the foreground process in the pane.
// This is used by HistoryLinker to correlate open files with session records.
func (t *TmuxSession) GetPanePID() (int32, error) {
	// See CapturePaneContentContext's identical guard: skip the fork entirely
	// against a session already known gone, rather than forking display-message
	// and letting it fail every poll tick.
	if !t.DoesSessionExist() {
		return 0, fmt.Errorf("failed to get pane PID for session '%s': %w", t.sanitizedName, ErrSessionNotFound)
	}
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx,
			"display-message", "-p", "-t", t.sanitizedName, "#{pane_pid}")
		if cmErr == nil {
			pidStr := strings.TrimSpace(body)
			pid, parseErr := strconv.ParseInt(pidStr, 10, 32)
			if parseErr == nil {
				return int32(pid), nil
			}
		}
		log.Debug("GetPanePID CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
	}

	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName,
		"#{pane_pid}")

	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get pane PID for session '%s': %w", t.sanitizedName, err)
	}

	pidStr := strings.TrimSpace(string(output))
	pid, err := strconv.ParseInt(pidStr, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid pane PID %q for session '%s': %w", pidStr, t.sanitizedName, err)
	}

	return int32(pid), nil
}

// ExitStatus reports the wrapped program's exit code and signal for a dead pane,
// via tmux's #{pane_dead_status}/#{pane_dead_signal} (populated by remain-on-exit).
// Returns ok=false if the pane is still alive, the session is already gone, or the
// pane never went through a dead state (nothing to report). Callers should read this
// as early as possible after detecting an exit -- the pane is destroyed the moment
// anything issues kill-session/respawn-pane against it, and this data goes with it.
func (t *TmuxSession) ExitStatus() (code int, signal string, ok bool) {
	if t.cmEnabledForBackground() {
		ctx, cancel := cmCtx()
		defer cancel()
		body, cmErr := t.sendCMCommand(ctx,
			"display-message", "-p", "-t", t.sanitizedName, "'#{pane_dead_status}"+FormatSep+"#{pane_dead_signal}'")
		if cmErr == nil {
			if parsedCode, parsedSignal, parsedOK := parseExitStatus(body); parsedOK {
				return parsedCode, parsedSignal, true
			}
		} else {
			log.Debug("ExitStatus CM path failed, falling back", "session", t.sanitizedName, "err", cmErr)
		}
	}
	cmd := t.buildTmuxCommand("display-message", "-p", "-t", t.sanitizedName,
		"#{pane_dead_status}"+FormatSep+"#{pane_dead_signal}")
	output, err := runGated(context.Background(), t.serverSocket, func() ([]byte, error) {
		return t.cmdExec.Output(cmd)
	})
	if err != nil {
		return 0, "", false
	}
	return parseExitStatus(string(output))
}

// parseExitStatus parses the "<status>|<signal>" body produced by
// `display-message -p '#{pane_dead_status}|#{pane_dead_signal}'`, whether it
// arrived via a CM command reply or raw subprocess output.
func parseExitStatus(raw string) (code int, signal string, ok bool) {
	parts := strings.SplitN(strings.TrimRight(raw, "\n"), FormatSep, 2)
	statusStr := strings.TrimSpace(parts[0])
	if statusStr == "" {
		// Empty means the pane is still alive (or the format variables aren't
		// supported by this tmux version).
		return 0, "", false
	}
	code, err := strconv.Atoi(statusStr)
	if err != nil {
		return 0, "", false
	}
	if len(parts) > 1 {
		signal = strings.TrimSpace(parts[1])
	}
	return code, signal, true
}
