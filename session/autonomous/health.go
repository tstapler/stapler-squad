package autonomous

import (
	"context"
	"errors"
	"fmt"
	"github.com/linkdata/deadlock"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tmux"
	"strings"
	"time"
)

// SessionHealthChecker manages session health validation and recovery
type SessionHealthChecker struct {
	storage    *session.Storage
	ctx        context.Context    // bounds remote probes; nil means Background (see WithContext)
	tmuxSocket tmux.SocketQuerier // Tmux server-socket queries for CheckAllSessions; fakeable in tests

	// failureCounts tracks consecutive health-check failures per session title.
	// Recovery is only attempted after failureThreshold consecutive failures,
	// preventing false-positive recoveries from transient check glitches.
	failureCounts   map[string]int
	failureCountsMu deadlock.Mutex

	// startedAt is when this checker was constructed. Dead-pane detections within
	// restartGracePeriod of startedAt fall back to the old silent kill+respawn
	// behavior instead of surfacing a Crashed status, to avoid false-positive
	// crash banners caused by a service restart (see restartGracePeriod's doc
	// comment). Directly overridable in tests (e.g. a zero time.Time is always
	// outside the grace period).
	startedAt time.Time

	// deadPaneRecorder, when set, persists the dead-pane stop snapshot (the stuck
	// row lives in the service layer, which this package cannot import).
	deadPaneRecorder DeadPaneRecorder

	// stopSourceFor builds the pane reader for a snapshot; nil means the live instance (tests inject fakes).
	stopSourceFor func(*instance.Instance) stopSource

	// moveInFlight, when set, reports a session a move is quiescing or finalizing; recovery leaves it alone.
	moveInFlight MoveGuard

	// moveSkipLogged is when each session's move skip was last logged (see logMoveSkip);
	// emitMoveSkip and clock are replaced in tests.
	moveSkipLogged   map[string]time.Time
	moveSkipLoggedMu deadlock.Mutex
	emitMoveSkip     func(title, uuid string)
	clock            func() time.Time

	// beforeStart, when set, runs between the last state check and a recovery's pane start (tests only).
	beforeStart func()
}

// DeadPaneRecorder is told, before a dead pane is respawned, what its snapshot held.
// It must not block for long: it runs on the health-check goroutine.
type DeadPaneRecorder func(sessionUUID, title string, snap domain.StopSnapshot, state domain.ObservedState)

// MoveGuard reports whether a move holds the session. The implementation must answer true when it
// cannot tell: a skipped tick is retried, a restart mid-move aborts the move.
type MoveGuard func(sessionUUID string) bool

// WithMoveGuard makes the checker skip sessions a move holds.
func WithMoveGuard(g MoveGuard) HealthCheckerOption {
	return func(h *SessionHealthChecker) { h.moveInFlight = g }
}

// HealthCheckerOption configures a SessionHealthChecker at construction.
type HealthCheckerOption func(*SessionHealthChecker)

// WithDeadPaneRecorder installs the dead-pane snapshot sink.
func WithDeadPaneRecorder(r DeadPaneRecorder) HealthCheckerOption {
	return func(h *SessionHealthChecker) { h.deadPaneRecorder = r }
}

// WithContext bounds the checker's remote probes by ctx, so shutdown cancels an in-flight probe.
func WithContext(ctx context.Context) HealthCheckerOption {
	return func(h *SessionHealthChecker) { h.ctx = ctx }
}

// moveSkipLogInterval spaces the per-session log line for a skipped health check, so a long move
// logs a heartbeat instead of one line per tick.
const moveSkipLogInterval = 10 * time.Minute

// logMoveSkip is the positive proof that the move guard fired: without it a skipped tick leaves
// no trace, and "never observed" cannot be told from "never happened".
func (h *SessionHealthChecker) logMoveSkip(title, uuid string) {
	now := time.Now()
	if h.clock != nil {
		now = h.clock()
	}
	h.moveSkipLoggedMu.Lock()
	last, seen := h.moveSkipLogged[uuid]
	due := !seen || now.Sub(last) >= moveSkipLogInterval
	if due {
		if h.moveSkipLogged == nil {
			h.moveSkipLogged = map[string]time.Time{}
		}
		for id, at := range h.moveSkipLogged { // drop sessions whose move ended: bounded by the live moves
			if now.Sub(at) >= moveSkipLogInterval {
				delete(h.moveSkipLogged, id)
			}
		}
		h.moveSkipLogged[uuid] = now
	}
	h.moveSkipLoggedMu.Unlock()
	if !due {
		return
	}
	if h.emitMoveSkip != nil {
		h.emitMoveSkip(title, uuid)
		return
	}
	log.ForSession(title).Info("health check skipped: session is being moved", "uuid", uuid)
}

// failureThreshold is the number of consecutive failed health checks before
// a recovery attempt is triggered. Set to 2 to require two consecutive misses.
const failureThreshold = 2

// restartGracePeriod suppresses Crashed/Stopped-status transitions for this long
// after the health checker starts, but ONLY for sessions that already existed
// before the checker started (see the sessionPredatesRestart check at its use
// site below). A service restart can leave an orphaned pre-restart process
// racing the new process over the same tmux server (see
// docs/explanation/service-restart-orphan-process.md and
// docs/explanation/tmux-keep-server-on-restart.md), which can surface as a spurious
// dead-pane detection right after startup for one of those pre-existing
// sessions. During the grace period, such dead panes are still self-healed via
// the old kill+respawn behavior; only after it elapses does a dead pane surface
// as a user-visible Crashed status.
//
// A session created after the checker started has no such ambiguity to protect
// against -- it was spawned entirely within this process's lifetime, so there is
// no orphaned pre-restart process that could be racing it. A dead pane on a
// never-previously-alive session is therefore always a genuine, immediately
// reportable exit, regardless of how soon after startup it happens.
const restartGracePeriod = 60 * time.Second

// markStartFailed fails an instance with a human-readable reason instead of
// leaving it stuck retrying against a directory that will never come back.
// Reuses the CreationProgress + Stopped pattern CreateSession already uses for
// startup failures (see server/services/session_service.go).
func markStartFailed(instance *instance.Instance, err error) {
	instance.SetCreationProgress(fmt.Sprintf("Session failed: %s", err.Error()))
	instance.ForceStatus(domain.Stopped)
	log.ForSession(instance.Title).Error("session failed: working directory missing, giving up", "err", err)
}

// NewSessionHealthChecker creates a new session health checker
func NewSessionHealthChecker(storage *session.Storage, opts ...HealthCheckerOption) *SessionHealthChecker {
	h := &SessionHealthChecker{
		storage:       storage,
		tmuxSocket:    tmux.NewRealSocketQuerier(),
		failureCounts: make(map[string]int),
		startedAt:     time.Now(),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// HealthCheckResult represents the result of a session health check
type HealthCheckResult struct {
	InstanceTitle     string
	IsHealthy         bool
	Issues            []string
	Actions           []string
	RecoveryAttempted bool
	RecoverySuccess   bool
}

// CheckAllSessions performs a health check on all active sessions
func (h *SessionHealthChecker) CheckAllSessions() ([]HealthCheckResult, error) {
	instances, err := h.storage.LoadInstances()
	if err != nil {
		return nil, fmt.Errorf("failed to load instances for health check: %w", err)
	}
	return h.checkInstances(instances), nil
}

// checkInstances runs a health check on the given instances, split out from
// CheckAllSessions so the socket-scoping logic below is unit-testable with a plain
// []*Instance and a fake tmux.SocketQuerier, without real Storage/DB wiring.
//
// Instances can be spread across multiple tmux server sockets (the default socket
// for ordinary sessions, isolated sockets for some worktree/test scenarios).
// Deriving a single socket from the first instance and applying its down/up state
// to every instance would either skip healthy instances on other sockets (false
// "server is down") or run destructive recovery against instances whose own socket
// is genuinely down (false "server is up"). So each instance's down-check is scoped
// to its own socket, memoized per socket to avoid redundant queries.
func (h *SessionHealthChecker) checkInstances(instances []*instance.Instance) []HealthCheckResult {
	downSockets := make(map[string]bool)

	// One tmux.BatchPaneDeadStatus call per distinct socket per tick, instead of
	// one `display-message` subprocess per session per tick -- this is the fix
	// for the reported ~15k display-message calls/20min: that volume came from
	// the per-instance PaneProcessDead()/PaneExitInfo() calls below being
	// evaluated unconditionally for every active session on every tick,
	// independent of whether the session has a viewer attached (control mode is
	// viewer-gated and can't help background sessions -- see
	// session/tmux/control_mode.go and streamViaHub's StartControlMode/
	// StopControlMode refcounting).
	paneStatuses := make(map[string]map[string]tmux.PaneDeadStatus)

	results := make([]HealthCheckResult, 0, len(instances))

	for _, instance := range instances {
		socket := instance.TmuxServerSocket
		down, checked := downSockets[socket]
		if !checked {
			down = h.tmuxSocket.IsServerDown(socket)
			downSockets[socket] = down
		}
		// Guard: if this instance's tmux server is completely down, its session
		// will look dead. Attempting to recover it would be destructive and
		// incorrect. Skip until that socket's server is back up.
		if down {
			log.Warn("health check: tmux server is down, skipping session check", "session", instance.Title, "socket", socket)
			continue
		}

		if _, fetched := paneStatuses[socket]; !fetched {
			statuses, err := tmux.BatchPaneDeadStatus(socket)
			if err != nil {
				// Leave this socket's entry as nil -- checkSingleSession falls back
				// to the per-instance PaneProcessDead()/PaneExitInfo() calls when a
				// session isn't found in paneStatuses.
				log.Debug("health check: BatchPaneDeadStatus failed, falling back to per-instance checks", "socket", socket, "err", err)
			}
			paneStatuses[socket] = statuses
		}

		result := h.checkSingleSession(instance, paneStatuses[socket])
		results = append(results, result)

		// Log any issues found
		if !result.IsHealthy {
			log.Warn("health check found issues for session", "session", result.InstanceTitle, "issues", result.Issues)
			if result.RecoveryAttempted {
				if result.RecoverySuccess {
					log.Debug("successfully recovered session", "session", result.InstanceTitle)
				} else {
					log.Error("failed to recover session", "session", result.InstanceTitle)
				}
			}
		}
	}

	return results
}

// recoveryDebounced increments the consecutive-failure counter for title and
// reports whether failureThreshold has been reached (in which case the
// counter is reset to 0 so the next failure starts a fresh debounce window).
// Shared by every failure mode checkSingleSession detects (missing tmux
// session, dead pane process, ...) so that N consecutive failures of any kind
// -- not just the same kind -- trigger a recovery attempt.
func (h *SessionHealthChecker) recoveryDebounced(title string) (attempt bool, count int) {
	h.failureCountsMu.Lock()
	defer h.failureCountsMu.Unlock()
	h.failureCounts[title]++
	count = h.failureCounts[title]
	if count >= failureThreshold {
		h.failureCounts[title] = 0
		return true, count
	}
	return false, count
}

// resetFailureCount clears the consecutive-failure counter for title, called
// whenever a session is observed healthy.
func (h *SessionHealthChecker) resetFailureCount(title string) {
	h.failureCountsMu.Lock()
	delete(h.failureCounts, title)
	h.failureCountsMu.Unlock()
}

// paneDeadStatus reports whether instance's pane has exited and its exit
// code/signal, preferring a pre-fetched batch result (see checkInstances'
// tmux.BatchPaneDeadStatus call) over the equivalent per-instance
// PaneProcessDead()/PaneExitInfo() calls, which each cost one `display-message`
// tmux subprocess. Falls back to those per-instance calls when batch is nil
// (the batch fetch failed for this socket) or doesn't contain this session's
// name (e.g. GetTmuxSessionName() is empty for an external/uninitialized
// session).
func paneDeadStatus(instance *instance.Instance, batch map[string]tmux.PaneDeadStatus) (dead bool, code int, signal string) {
	if name := instance.GetTmuxSessionName(); name != "" {
		if status, ok := batch[name]; ok {
			return status.Dead, status.Code, status.Signal
		}
	}
	dead, code, signal = instance.Terminal().PaneExitInfo()
	return dead, code, signal
}

// healthCheckSkipReason reports whether instance is in a state the health
// checker must leave alone, and the human-readable action to record for it.
//
// Paused and hibernated sessions are expected to have no tmux session at all.
// Stopped is a terminal state that must not be silently resurrected by the
// poller: Started() is not cleared on a normal Active->Stopped transition (e.g.
// via instanceOnExitCallback or checkTmuxHealth's own normal-completion path),
// and TmuxAlive() already treats Stopped as "not alive" -- so without this skip,
// every naturally-completed session would hit recoverMissingSession and get
// auto-restarted on the very next tick. Crashed sessions require an explicit
// resume (see Instance.ResumeFromCrash / the ResumeCrashedSession RPC) and must
// not be silently respawned either. PermanentlyFailed is likewise terminal
// (ADR-001, session-retry-backoff) -- it requires an explicit Retry now, not
// silent health-checker recovery. Archived sessions are skipped regardless of
// status: archival means the session was deliberately retired.
func healthCheckSkipReason(instance *instance.Instance) (string, bool) {
	snap := instance.Snapshot()
	// Checked before IsSuspended() because the statuses that reach
	// recoverMissingSession's Start(false) -- Active, Creating, Restoring,
	// Failed -- are precisely the ones IsSuspended() omits (see ADR-001,
	// superseded-rework-session-retirement).
	if snap.ArchivedAt != nil {
		return "Skipped (session is archived)", true
	}
	return suspendedSkipReason(snap.Status)
}

func suspendedSkipReason(status domain.Status) (string, bool) {
	if !status.IsSuspended() {
		return "", false
	}
	switch status {
	case domain.Paused:
		return "Skipped (session is paused)", true
	case domain.Hibernated:
		return "Skipped (session is hibernated)", true
	case domain.Stopped:
		return "Skipped (session is stopped)", true
	case domain.Crashed:
		return "Skipped (session has crashed, awaiting resume)", true
	case domain.PermanentlyFailed:
		return "Skipped (session is permanently failed, awaiting retry)", true
	default:
		return "Skipped (session is suspended)", true
	}
}

// errStateUnconfirmed marks a recovery abandoned because the stored record could not be read.
var errStateUnconfirmed = errors.New("current session state unconfirmed")

// retirement is why a recovery must not leave a pane running. unreadable is set when the
// stored record could not be read, so nothing is known either way.
type retirement struct {
	reason     string
	deleted    bool
	unreadable error
}

// storedRecord finds inst's row. A row with no UUID gets a random one on every load, so on a
// miss the title is tried, and accepted only for such a row.
func (h *SessionHealthChecker) storedRecord(inst *instance.Instance) (*domain.InstanceData, error) {
	record, err := h.storage.FindInstanceDataByID(inst.UUID)
	if !errors.Is(err, domain.ErrInstanceDataNotFound) {
		return record, err
	}
	record, err = h.storage.FindInstanceDataByID(inst.Title)
	if err == nil && record.UUID != "" {
		return nil, domain.ErrInstanceDataNotFound
	}
	return record, err
}

// titleMayBeReused reports whether another record may now hold title, and so its tmux name.
func (h *SessionHealthChecker) titleMayBeReused(title string) bool {
	_, err := h.storage.FindInstanceDataByID(title)
	return !errors.Is(err, domain.ErrInstanceDataNotFound)
}

// retiredSinceLoad re-reads the stored record: the copy under recovery was loaded at the start
// of the tick and cannot show what the user has done since. After this recovery's own kill
// (ownKill), plain Stopped is ignored because the running instance records that kill as an exit.
func (h *SessionHealthChecker) retiredSinceLoad(inst *instance.Instance, ownKill bool) (retirement, bool) {
	if h.storage == nil {
		return retirement{}, false // unit tests without persistence
	}
	record, err := h.storedRecord(inst)
	switch {
	case errors.Is(err, domain.ErrInstanceDataNotFound):
		return retirement{reason: "Skipped (session was deleted)", deleted: true}, true
	case err != nil:
		return retirement{unreadable: fmt.Errorf("%w: %w", errStateUnconfirmed, err)}, true
	case record.ArchivedAt != nil:
		return retirement{reason: "Skipped (session is archived)"}, true
	case ownKill && record.Status == domain.Stopped:
		return retirement{}, false
	}
	reason, skip := suspendedSkipReason(record.Status)
	return retirement{reason: reason}, skip
}

// startUnlessRetired starts a pane for inst, a throwaway copy, only while the stored record
// still wants one, and closes it again if the record was retired during the start. It never
// writes the record. A non-empty retired is why the recovery stood down.
func (h *SessionHealthChecker) startUnlessRetired(inst *instance.Instance, ownKill bool) (retired string, err error) {
	if r, ok := h.retiredSinceLoad(inst, ownKill); ok {
		return r.reason, r.unreadable
	}
	if h.beforeStart != nil {
		h.beforeStart()
	}
	if err := inst.Start(false); err != nil {
		return "", err
	}
	r, ok := h.retiredSinceLoad(inst, ownKill)
	if !ok {
		return "", nil
	}
	if r.unreadable != nil {
		log.Warn("health check: keeping recovered pane, state unconfirmed", "session", inst.Title, "err", r.unreadable)
		return "", nil
	}
	inst.Display().StopVNC()
	inst.Display().StopCDP()
	// Panes are closed by tmux name, which a session re-created under this title shares.
	if r.deleted && h.titleMayBeReused(inst.Title) {
		log.Warn("health check: session deleted and its title reused, leaving the pane", "session", inst.Title)
		return r.reason, nil
	}
	if err := inst.KillSession(); err != nil {
		return "", fmt.Errorf("close the pane of a session retired mid-recovery (%s): %w", r.reason, err)
	}
	return r.reason, nil
}

// markRetired records that recovery stood down which, like the top-of-tick skip, is not a failure.
func markRetired(result *HealthCheckResult, reason string) {
	result.IsHealthy = true
	result.RecoveryAttempted = false
	result.Actions = append(result.Actions, reason)
}

// checkSingleSession performs a health check on a single session. paneStatus
// is the batch-fetched pane-dead status for instance's tmux socket (nil if the
// batch fetch failed), keyed by session name -- see paneDeadStatus.
func (h *SessionHealthChecker) checkSingleSession(instance *instance.Instance, paneStatus map[string]tmux.PaneDeadStatus) HealthCheckResult {
	result := HealthCheckResult{
		InstanceTitle: instance.Title,
		IsHealthy:     true,
		Issues:        []string{},
		Actions:       []string{},
	}

	if reason, skip := healthCheckSkipReason(instance); skip {
		result.Actions = append(result.Actions, reason)
		return result
	}
	if h.moveInFlight != nil && h.moveInFlight(instance.Snapshot().UUID) {
		result.Actions = append(result.Actions, "Skipped (session is being moved)")
		h.logMoveSkip(instance.Title, instance.Snapshot().UUID)
		return result
	}

	// LoadInstances() (session/storage.go) always deserializes with
	// deferStart=true so a bulk load at server startup doesn't block HTTP bind
	// on cold-restoring every session -- but that leaves Started() false on
	// every freshly-deserialized Active instance, even though its tmux backend
	// is already wired (instanceFromData's SetSession call runs regardless of
	// deferStart). Every CheckAllSessions() tick goes through LoadInstances(),
	// so without this, checkTmuxHealth -- and therefore all dead-pane
	// detection -- was skipped entirely for every Active session, on every
	// tick, forever: TmuxAlive()/PaneProcessDead() both short-circuit false on
	// !Started(), matching the exact remain-on-exit dead pane this checker
	// exists to catch. instance here is a throwaway copy LoadInstances()
	// constructs fresh on every call (not the live, actor-managed instance),
	// so marking it started has no effect beyond this health check.
	if instance.Status == domain.Active && !instance.Started() {
		instance.MarkStarted()
	}

	// Check if instance thinks it's started but tmux session doesn't exist.
	// Skipped for push-liveness backends (ProcessManagerBackend.SkipsPollBasedLiveness) --
	// their throwaway LoadInstances() copy can never populate real session
	// state without an RPC round-trip instanceFromData deliberately skips,
	// so this probe would only ever misreport them as missing.
	if instance.Started() && !instance.Snapshot().Backend.SkipsPollBasedLiveness() {
		h.checkTmuxHealth(instance, paneStatus, &result)
	}

	checkWorktreeHealth(instance, &result)

	return result
}

// checkTmuxHealth classifies instance's tmux backend as missing, dead-paned, or
// healthy, and drives the matching recovery. Only called for started sessions.
func (h *SessionHealthChecker) checkTmuxHealth(instance *instance.Instance, paneStatus map[string]tmux.PaneDeadStatus, result *HealthCheckResult) {
	switch h.tmuxLiveness(instance) {
	case livenessUnreachable:
		result.Actions = append(result.Actions, "Remote host unreachable: session state unknown, no recovery attempted")
		return
	case livenessMissing:
		h.recoverMissingSession(instance, result)
		return
	}

	// paneDeadStatus is only evaluated here, not before the TmuxAlive() check
	// above -- a not-alive session missing from the batch map would otherwise
	// trigger a second, redundant TmuxAlive()/IsAlive() subprocess call on top
	// of the check above.
	paneDead, paneExitCode, paneExitSignal := paneDeadStatus(instance, paneStatus)
	if !paneDead {
		// Session is healthy - reset any accumulated failure count
		h.resetFailureCount(instance.Title)
		result.Actions = append(result.Actions, "Tmux session is healthy")
		return
	}
	h.handleDeadPane(instance, paneExitCode, paneExitSignal, result)
}

type tmuxLiveness int

const (
	livenessAlive tmuxLiveness = iota
	livenessMissing
	livenessUnreachable
)

// tmuxLiveness asks about instance's tmux session once. A remote session takes a single probe,
// so an unreachable host (which says nothing about the session and must not read as "missing")
// and a host that answered "no such session" come from the same round trip.
func (h *SessionHealthChecker) tmuxLiveness(inst *instance.Instance) tmuxLiveness {
	if inst.IsRemote() {
		if sess := inst.Terminal().GetTmuxSession(); sess != nil {
			ctx, cancel := context.WithTimeout(h.baseContext(), tmux.ExistenceCheckTimeout)
			defer cancel()
			exists, err := sess.ProbeRemoteSession(ctx)
			switch {
			case errors.Is(err, tmux.ErrRemoteUnreachable):
				return livenessUnreachable
			case err == nil && !exists:
				return livenessMissing
			case err == nil:
				return livenessAlive
			default:
				// Not ErrRemoteUnreachable but still no answer: unknown state, never a local tmux fallback.
				log.Debug("remote tmux probe failed, treating host as unreachable", "session", inst.Title, "err", err)
				return livenessUnreachable
			}
		}
	}
	if !inst.Terminal().TmuxAlive() {
		return livenessMissing
	}
	return livenessAlive
}

// baseContext is the checker's lifetime context; Background when none was set.
func (h *SessionHealthChecker) baseContext() context.Context {
	if h.ctx != nil {
		return h.ctx
	}
	return context.Background()
}

// recordStartFailure records a failed recovery Start() on result, and gives up
// permanently when the session's working directory is gone (e.g. a pruned
// worktree) rather than retrying every health-check cycle forever.
func recordStartFailure(instance *instance.Instance, err error, action string, result *HealthCheckResult) {
	result.Issues = append(result.Issues, fmt.Sprintf("Recovery failed: %v", err))
	result.RecoverySuccess = false
	result.Actions = append(result.Actions, action)
	if errors.Is(err, tmux.ErrWorkDirMissing) {
		markStartFailed(instance, err)
		result.Actions = append(result.Actions, "Session failed: working directory missing")
	}
}

// recoverMissingSession handles a session marked started whose tmux session no
// longer exists, by recreating it once the failure debounce has been satisfied.
func (h *SessionHealthChecker) recoverMissingSession(instance *instance.Instance, result *HealthCheckResult) {
	result.IsHealthy = false
	result.Issues = append(result.Issues, "Instance marked as started but tmux session doesn't exist")

	// Debounce: only recover after failureThreshold consecutive failures.
	// This prevents spurious recovery attempts caused by transient check glitches.
	attempt, count := h.recoveryDebounced(instance.Title)
	if !attempt {
		log.Debug("health check: deferring recovery", "session", instance.Title, "count", count, "threshold", failureThreshold)
		result.Actions = append(result.Actions, fmt.Sprintf("Failure %d/%d: deferring recovery", count, failureThreshold))
		return
	}

	result.RecoveryAttempted = true
	retired, err := h.startUnlessRetired(instance, false)
	if err != nil {
		recordStartFailure(instance, err, "Failed to recreate tmux session", result)
		return
	}
	if retired != "" {
		markRetired(result, retired)
		return
	}

	result.RecoverySuccess = true
	result.Actions = append(result.Actions, "Successfully recreated tmux session")
	instance.SetCreationProgress("") // clear any stale "Session failed: ..." message
	// Re-check health after recovery
	if instance.Terminal().TmuxAlive() {
		result.IsHealthy = true
	} else {
		result.Issues = append(result.Issues, "Session still unhealthy after recovery attempt")
	}
}

// lastPaneOutputSnippet returns the last few non-empty lines the dead pane
// printed before exiting, stripped of tmux's own "Pane is dead (...)"
// remain-on-exit boilerplate. A bare exit code tells the user nothing
// actionable (see the incident this fixes: every session killed by the
// stale-tmux-server-cwd bug surfaced only as "exit code 1", and finding the
// real cause required manually attaching to a dead pane to read this same
// text) -- whatever the program itself printed usually does.
func lastPaneOutputSnippet(instance *instance.Instance) string {
	ts := instance.Terminal().GetTmuxSession()
	if ts == nil {
		return ""
	}
	content, err := ts.CapturePaneContentRaw()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	var kept []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "Pane is dead") {
			continue
		}
		kept = append(kept, l)
	}
	const maxSnippetLines = 3
	if len(kept) > maxSnippetLines {
		kept = kept[len(kept)-maxSnippetLines:]
	}
	return strings.Join(kept, " | ")
}

// handleDeadPane handles a live tmux session whose pane process has exited:
// remain-on-exit has left a dead "Pane is dead (signal N, ...)" placeholder
// because the wrapped program exited (crashed or completed normally).
// TmuxAlive() alone cannot see this -- it only checks session existence -- so
// without this the session is reported healthy forever. See
// session/instance_tmux.go PaneProcessDead() doc.
func (h *SessionHealthChecker) handleDeadPane(instance *instance.Instance, exitCode int, exitSignal string, result *HealthCheckResult) {
	result.IsHealthy = false
	result.Issues = append(result.Issues, "tmux session alive but pane process has exited (remain-on-exit placeholder)")

	attempt, count := h.recoveryDebounced(instance.Title)
	if !attempt {
		log.Debug("health check: deferring dead-pane recovery", "session", instance.Title, "count", count, "threshold", failureThreshold)
		result.Actions = append(result.Actions, fmt.Sprintf("Failure %d/%d: deferring recovery", count, failureThreshold))
		return
	}

	result.RecoveryAttempted = true

	if exitCode == 0 && exitSignal == "" {
		// Normal completion (e.g. the wrapped program exited cleanly),
		// not a crash -- must not be mislabeled as Crashed. Transition to
		// Stopped, matching the status a control-mode-detected exit
		// already produces (instanceOnExitCallback). Checked before the
		// grace-window/auto-respawn logic below, which only applies to
		// crashes.
		if err := instance.MarkExitedNormally(); err != nil {
			result.Issues = append(result.Issues, fmt.Sprintf("failed to mark session stopped: %v", err))
		} else {
			// RecoverySuccess is checked by checkInstances' caller to decide
			// between logging "successfully recovered" vs. "failed to
			// recover" -- without this, a normal Stopped transition (which
			// is the successful outcome here, not a failure) was logged as
			// an ERROR-level "failed to recover session" on every occurrence.
			result.RecoverySuccess = true
			result.Actions = append(result.Actions, "Pane exited normally (exit code 0); session marked Stopped")
		}
		return
	}

	h.recordDeadPane(instance, exitCode, exitSignal)

	// Only a session that already existed before this checker started could
	// have been affected by a restart race; one created afterward was never
	// "previously alive" from this process's perspective and gets no grace
	// window. See restartGracePeriod's doc comment.
	sessionPredatesRestart := instance.CreatedAt.Before(h.startedAt)
	if sessionPredatesRestart && time.Since(h.startedAt) < restartGracePeriod {
		retired, err := h.respawnDeadPane(instance)
		switch {
		case err != nil:
			recordStartFailure(instance, err, "Failed to respawn dead pane", result)
		case retired != "":
			markRetired(result, retired)
		default:
			markRespawned(instance, result, "Respawned dead pane by recreating tmux session (startup grace window)")
		}
		return
	}

	h.handleCrashedPane(instance, exitCode, exitSignal, result)
}

// logDeadPaneSnapshot records what the pane held before it is torn down and
// respawned. A dead pane is never nudged: the dead flag and exit code are
// forced from the health check, so the state reads exited/crashed whatever
// the detector last saw. The tail is logged by size only (it is unredacted).
func logDeadPaneSnapshot(title string, src stopSource, exitCode int, exitSignal string) domain.ObservedState {
	_, state := observeDeadPane(title, src, exitCode, exitSignal)
	return state
}

// recordDeadPane logs the snapshot and hands it to the recorder, if any.
func (h *SessionHealthChecker) recordDeadPane(instance *instance.Instance, exitCode int, exitSignal string) {
	var src stopSource
	if h.stopSourceFor != nil {
		src = h.stopSourceFor(instance)
	} else {
		src = instanceStopSource{inst: instance, controller: instance.GetController()}
	}
	snap, state := observeDeadPane(instance.Title, src, exitCode, exitSignal)
	if h.deadPaneRecorder != nil {
		h.deadPaneRecorder(instance.UUID, instance.Title, snap, state)
	}
}

func observeDeadPane(title string, src stopSource, exitCode int, exitSignal string) (domain.StopSnapshot, domain.ObservedState) {
	snap := captureStopSnapshot(src, 0)
	snap.PaneDead, snap.ExitCode = true, exitCode
	state := domain.ClassifyObserved(snap)
	log.Warn("health check: dead pane stop snapshot", "session", title,
		"stop_reason", domain.StopReasonDeadPane.String(), "state", state.String(),
		"exit_code", exitCode, "exit_signal", exitSignal,
		"capture_err", snap.CaptureErr, "tail_bytes", len(snap.PaneTail))
	return snap, state
}

// handleCrashedPane is handleDeadPane's post-grace-window branch: a pane that
// exited abnormally outside the startup grace window. Auto-refresh: attempt
// the same kill+cold-restore respawn used inside the grace window for every
// crash, not just ones right after a restart. This is safe unconditionally
// because Start(false) runs the breaker's Check/Track (startLocked in
// session/instance/instance.go, breaker in session/restartguard/guard.go) -- a
// genuine crash loop trips it, so this can't spin forever forking tmux subprocesses.
// Only give up and surface a user-visible Crashed banner once the respawn
// attempt itself fails.
func (h *SessionHealthChecker) handleCrashedPane(instance *instance.Instance, exitCode int, exitSignal string, result *HealthCheckResult) {
	exitReason := fmt.Sprintf("exit code %d", exitCode)
	if exitSignal != "" {
		exitReason = fmt.Sprintf("signal %s (exit code %d)", exitSignal, exitCode)
	}
	if snippet := lastPaneOutputSnippet(instance); snippet != "" {
		exitReason = fmt.Sprintf("%s: %s", exitReason, snippet)
	}

	retired, err := h.respawnDeadPane(instance)
	if errors.Is(err, errStateUnconfirmed) {
		// Not a failed respawn: MarkCrashed would kill the pane of a session nothing is known about.
		recordStartFailure(instance, err, "Failed to respawn dead pane", result)
		return
	}
	if err != nil {
		exitReason = fmt.Sprintf("%s (auto-recovery failed: %v)", exitReason, err)
		if markErr := instance.MarkCrashed(exitReason); markErr != nil {
			result.Issues = append(result.Issues, fmt.Sprintf("failed to mark session crashed: %v", markErr))
			return
		}
		result.RecoverySuccess = true
		result.Actions = append(result.Actions, fmt.Sprintf("Pane crashed (%s); session marked Crashed, awaiting resume", exitReason))
		return
	}

	if retired != "" {
		markRetired(result, retired)
		return
	}
	markRespawned(instance, result, fmt.Sprintf("Pane crashed (%s); automatically respawned", exitReason))
}

// markRespawned records a successful respawn on result and clears any stale
// "Session failed: ..." creation-progress message, shared by the
// startup-grace-window and post-grace-window (auto-refresh) respawn paths.
func markRespawned(instance *instance.Instance, result *HealthCheckResult, action string) {
	result.RecoverySuccess = true
	result.Actions = append(result.Actions, action)
	instance.SetCreationProgress("")
	if instance.Terminal().TmuxAlive() && !instance.Terminal().PaneProcessDead() {
		result.IsHealthy = true
	} else {
		result.Issues = append(result.Issues, "Session still unhealthy after recovery attempt")
	}
}

// respawnDeadPane kills a dead-paned tmux session and cold-restores it.
// The stale session must be torn down first: Start(false) treats an existing
// (even dead-paned) tmux session as "already running" and just reattaches via
// RestoreWithWorkDir, which does NOT relaunch the wrapped program. Killing it
// first forces Start(false) down the cold-restore path that actually
// relaunches it (with --resume when a conversation UUID is known). A session retired
// before the kill is left untouched; see startUnlessRetired for retired.
func (h *SessionHealthChecker) respawnDeadPane(instance *instance.Instance) (retired string, err error) {
	if r, ok := h.retiredSinceLoad(instance, false); ok {
		return r.reason, r.unreadable
	}
	if err := instance.KillSession(); err != nil {
		log.Warn("failed to kill stale dead-pane session before respawn", "session", instance.Title, "err", err)
	}
	return h.startUnlessRetired(instance, true)
}

// checkWorktreeHealth flags a session whose git worktree directory has been
// removed out from under it.
func checkWorktreeHealth(instance *instance.Instance, result *HealthCheckResult) {
	if instance.Paused() || !instance.GitManager().HasWorktree() {
		return
	}
	worktreePath := instance.GitManager().GetWorktreePath()
	if worktreePath == "" {
		return
	}
	// DirExists asks the remote host for a remote worktree; a local stat would call every remote
	// worktree gone. An unreachable host is unknown, not missing.
	exists, err := instance.GitManager().GetWorktree().DirExists()
	switch {
	case err != nil:
		result.Actions = append(result.Actions, fmt.Sprintf("Worktree check inconclusive: %v", err))
	case !exists:
		result.IsHealthy = false
		result.Issues = append(result.Issues, fmt.Sprintf("Worktree path doesn't exist: %s", worktreePath))
		result.Actions = append(result.Actions, "Consider pausing this session or recreating worktree")
	default:
		result.Actions = append(result.Actions, "Worktree path exists")
	}
}

// RecoverUnhealthySessions attempts to recover all unhealthy sessions
func (h *SessionHealthChecker) RecoverUnhealthySessions() error {
	results, err := h.CheckAllSessions()
	if err != nil {
		return fmt.Errorf("failed to check sessions for recovery: %w", err)
	}

	recoveredCount := 0
	failedCount := 0

	for _, result := range results {
		if !result.IsHealthy && result.RecoveryAttempted {
			if result.RecoverySuccess {
				recoveredCount++
			} else {
				failedCount++
			}
		}
	}

	log.Debug("session recovery completed", "recovered", recoveredCount, "failed", failedCount)

	// Save the updated state if any recoveries were attempted
	if recoveredCount > 0 || failedCount > 0 {
		instances, err := h.storage.LoadInstances()
		if err != nil {
			return fmt.Errorf("failed to reload instances after recovery: %w", err)
		}

		if err := h.storage.SaveInstances(instances); err != nil {
			log.Warn("failed to save instances after recovery", "err", err)
		}
	}

	return nil
}

// ScheduledHealthCheck runs health checks at regular intervals
func (h *SessionHealthChecker) ScheduledHealthCheck(interval time.Duration, stopChan <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	log.Debug("starting scheduled health checks", "interval", interval)

	for {
		select {
		case <-ticker.C:
			if err := h.RecoverUnhealthySessions(); err != nil {
				log.Error("scheduled health check failed", "err", err)
			}
		case <-stopChan:
			return
		}
	}
}
