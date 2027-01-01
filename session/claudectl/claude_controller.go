package claudectl

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/analytics"
	"github.com/tstapler/stapler-squad/pkg/ansi"
	"github.com/tstapler/stapler-squad/session/cmdexec"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/detection/binaries"
	"github.com/tstapler/stapler-squad/session/detection/dtypes"
	"github.com/tstapler/stapler-squad/session/detection/ratelimit"
	"github.com/tstapler/stapler-squad/session/ptyio"
)

// stopJoinTimeout bounds how long Stop() waits for runStatusChangeLoop to exit.
// Mirrors session.stopJoinTimeout (the other join sites use the same bound).
const stopJoinTimeout = 10 * time.Second

// StatusChangeListener is called when the controller detects a terminal status transition.
// Always invoked from the controller's own background goroutine, outside any lock.
type StatusChangeListener func(newStatus detection.DetectedStatus, sessionName string)

// InstanceContext is the narrow interface ClaudeController needs from its owning Instance.
// Using an interface breaks the bidirectional Instance ↔ ClaudeController dependency.
type InstanceContext interface {
	GetTitle() string
	GetStableID() string
	GetPTYReader() (*os.File, error)
	// CapturePaneContentContext returns the rendered screen, or an error; never raw PTY bytes.
	CapturePaneContentContext(ctx context.Context) (string, error)
	LastMeaningfulOutputTime() time.Time
	GetCreatedAt() time.Time
	SetLastMeaningfulOutput(t time.Time)
	GetStatus() int
	WriteToPTY(data []byte) (int, error)
	GetProgram() string
}

// statusCacheEntry holds the result of the last successful status detection
// along with the FNV hash of the tail content that produced it.
//
// oscContributed marks an entry computed using an OSC title (see
// oscCacheStillFresh) — a frozen tail keeps tailHash constant forever, so
// this is what stops a crashed process's cache-hit from outliving
// oscStaleThreshold.
type statusCacheEntry struct {
	tailHash       uint64
	status         detection.DetectedStatus
	desc           string
	subagentCount  int
	oscContributed bool
}

// planSettleDelay outlasts the 1s capture-pane cache, so the check after output goes quiet
// sees the final paint.
const planSettleDelay = 1500 * time.Millisecond

// planCaptureRetries bounds the rechecks after a failed capture on a quiet pane.
const planCaptureRetries = 5

// idleCacheEntry holds the result of the last successful idle state detection
// along with the FNV hash of the tail content that produced it. See
// statusCacheEntry's oscContributed doc for why this field exists.
type idleCacheEntry struct {
	tailHash       uint64
	state          detection.IdleState
	oscContributed bool
}

// oscCacheStillFresh reports whether a cache entry tagged oscContributed is
// still valid, re-checked against the *live* activity clock (not a snapshot
// from write time) so a process that crashes after caching is still caught.
func (cc *ClaudeController) oscCacheStillFresh(oscContributed bool) bool {
	if !oscContributed {
		return true
	}
	detector := cc.idleDetector.Load()
	if detector == nil {
		return true
	}
	ns := detector.GetLastActivityNs()
	return ns == 0 || time.Since(time.Unix(0, ns)) <= oscStaleThreshold
}

// statusDetectionTailBytes is the number of bytes taken from the tail of the
// terminal content before line-based detection. This bounds the scope passed to
// filterTmuxMetadata and the line splitter.
const statusDetectionTailBytes = detection.StatusDetectionTailBytes

// statusDetectionLinesWindow is the number of trailing lines examined by
// DetectWithContextFromLines. Status indicators (◇ Ready, esc to interrupt,
// Thinking…, ? for shortcuts) always appear within the last few lines of the
// terminal, so restricting the window prevents stale scrollback content — e.g.
// an "esc to interrupt" from a previous turn — from overriding a fresh idle
// prompt on the last line.
const statusDetectionLinesWindow = 15

// tailBufPool recycles 4KB byte slices used for PTY tail reads on status-cache misses,
// eliminating one make([]byte, 4096) allocation per miss.
var tailBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, statusDetectionTailBytes)
		return &b
	},
}

// controllerLifecycle holds the running context for the controller.
// Protected by lifecycle; write-locked only during Start/Stop transitions.
type controllerLifecycle struct {
	ctx            context.Context
	cancel         context.CancelFunc
	statusLoopDone chan struct{}
}

// ClaudeController provides a high-level API for controlling Claude instances.
// It orchestrates all the underlying components (queue, executor, history, streams).
//
// Locking discipline:
//   - lifecycle (Locked[controllerLifecycle]): write-locked briefly at the boundary of
//     Start/Stop transitions. Slow cleanup in Stop() runs OUTSIDE this lock so that
//     status reads are never blocked by goroutine joins or disk I/O.
//   - Sub-components (atomic.Pointer[T]): set once in Start(), cleared in Stop().
//     Readers call .Load() — a nil result means not yet initialized. Atomic access
//     means GetCurrentStatus, GetRecentOutput, Subscribe, etc. never contend with Stop().
//   - listeners (Locked[[]StatusChangeListener]): fan-out callbacks.
//   - cache (Locked[cacheState]): tail-hash result cache for status/idle detection.
//
// Cache-line layout: lifecycle.mu (a sync.RWMutex) and the atomic.Pointer fields are
// separated by [64]byte padding so that write operations on the mutex do not invalidate
// the cache line read by atomic.Load() calls (Go issue #67764).
type ClaudeController struct {
	// Immutable after construction.
	sessionName   string
	instance      InstanceContext
	onEOFCallback func()
	statusCheckCh chan struct{}

	// lifecycle guards Start/Stop transitions. Write lock is held only for the
	// brief check-and-set at the beginning of each transition; all slow cleanup
	// in Stop() (goroutine joins, disk I/O) runs outside the lock.
	lifecycle ptyio.Locked[controllerLifecycle]
	_         [64]byte // cache-line padding: prevents lifecycle.mu invalidating adjacent atomic slots (Go #67764)

	// Sub-components initialized atomically in Start(), cleared atomically in Stop().
	// Callers load via .Load(); nil means the controller is not running.
	// Using atomic.Pointer lets read-only operations (GetCurrentStatus, GetRecentOutput,
	// Subscribe, GetIdleState, …) proceed without holding any lifecycle lock, so they
	// are never blocked when Stop() runs its slow cleanup.
	ptyAccess        atomic.Pointer[ptyio.PTYAccess]
	responseStream   atomic.Pointer[ptyio.ResponseStream]
	rateLimitHandler atomic.Pointer[ratelimit.PTYConsumer]
	statusDetector   atomic.Pointer[detection.StatusDetector]
	idleDetector     atomic.Pointer[detection.IdleDetector]
	queue            atomic.Pointer[cmdexec.CommandQueue]
	executor         atomic.Pointer[cmdexec.CommandExecutor]
	history          atomic.Pointer[cmdexec.CommandHistory]

	_ [64]byte // cache-line padding: separates hot atomic slots from Locked fields below (Go #67764)

	// listeners is the fan-out set of status-change callbacks.
	listeners ptyio.Locked[[]StatusChangeListener]

	// lastEmittedStatus tracks the status most recently broadcast to listeners.
	// Written only by the single runStatusChangeLoop goroutine; atomic so no lock needed.
	lastEmittedStatus atomic.Int64

	// planPane is the detection.PlanPane last seen on the rendered screen.
	// Written only by runStatusChangeLoop; read paths overlay it on the tail status.
	planPane atomic.Int32

	// settleAfter replaces time.After in tests.
	settleAfter func(time.Duration) <-chan time.Time

	// statusCache and idleCache replace the former Locked[cacheState]:
	// atomic.Pointer[T] gives lock-free reads on the ~100ms poll hot path.
	// Writes allocate a small struct (~32/16 bytes) on cache miss (~10/s).
	statusCache atomic.Pointer[statusCacheEntry]
	idleCache   atomic.Pointer[idleCacheEntry]

	// started shadows lifecycle.ctx != nil for lock-free IsStarted / running checks.
	// Set true inside Start()'s write lock; cleared at the start of Stop().
	started atomic.Bool
}

// SetOnEOFCallback registers a function called when the PTY backing this controller
// exits unexpectedly (program exit, not an explicit Stop() call).
// Must be called before Start().
func (cc *ClaudeController) SetOnEOFCallback(fn func()) {
	cc.onEOFCallback = fn
}

// AddStatusChangeListener appends fn to the fan-out set of status-change listeners.
// All registered listeners fire on every status transition.
// Safe to call before or after Start().
func (cc *ClaudeController) AddStatusChangeListener(fn StatusChangeListener) {
	cc.listeners.Write(func(ls *[]StatusChangeListener) {
		*ls = append(*ls, fn)
	})
}

// SetStatusChangeListener registers fn as the sole status-change listener, replacing any
// previously registered listeners. Kept for backward compatibility; prefer AddStatusChangeListener.
func (cc *ClaudeController) SetStatusChangeListener(fn StatusChangeListener) {
	cc.listeners.Write(func(ls *[]StatusChangeListener) {
		*ls = []StatusChangeListener{fn}
	})
}

// NewClaudeController creates a new controller for the given instance.
func NewClaudeController(instance InstanceContext) (*ClaudeController, error) {
	if instance == nil {
		return nil, fmt.Errorf("instance cannot be nil")
	}

	sessionName := instance.GetTitle()
	if sessionName == "" {
		return nil, fmt.Errorf("instance title cannot be empty")
	}

	return &ClaudeController{
		sessionName:   sessionName,
		instance:      instance,
		statusCheckCh: make(chan struct{}, 1),
	}, nil
}

// Start initializes all components and begins background operations (streaming, command execution).
// This is the single entry point for starting the controller — no separate Initialize() call needed.
//
// The lifecycle write lock is held for the duration of initialization to prevent concurrent
// Start() calls. Read-only operations (GetCurrentStatus, etc.) do not use this lock and
// are therefore unblocked — they simply see nil atomic pointers until initialization completes.
func (cc *ClaudeController) Start(ctx context.Context) error {
	var startErr error
	cc.lifecycle.Write(func(l *controllerLifecycle) {
		if l.ctx != nil {
			startErr = fmt.Errorf("controller already started for session '%s'", cc.sessionName)
			return
		}

		// Get PTY reader from instance
		ptyReader, err := cc.instance.GetPTYReader()
		if err != nil {
			startErr = fmt.Errorf("failed to get PTY reader: %w", err)
			return
		}

		// Create circular buffer for PTY output
		buffer := ptyio.NewCircularBuffer(256 * 1024) // 256KB: detection needs ≤4KB; scrollback owns long-term history
		pa := ptyio.NewPTYAccess(cc.sessionName, ptyReader, buffer)

		// Create rate limit detection handler
		rateLimitManager := ratelimit.NewManager(cc.sessionName, recoveryAccessor{cc.instance})
		rlh := ratelimit.NewPTYConsumer(pa, rateLimitManager)

		// Create response stream
		rs := ptyio.NewResponseStream(cc.sessionName, pa)
		// Tag escape analytics with the stable session UUID (not the mutable tmux
		// name) so escape_event rows can be correlated with the session identifier
		// used everywhere else in the app (session selectors, RPCs, etc.).
		rs.SetStableSessionID(cc.instance.GetStableID())
		if project, ok := cc.instance.(interface{ GetPath() string }); ok {
			rs.SetProjectPath(project.GetPath())
		}

		// Create status detector: prefer the per-program detector (built-in
		// override or user plugin) registered in the live detector snapshot
		// for this instance's program, falling back to the hardcoded Claude
		// pattern set when none is registered. This lookup happens once,
		// here, at Start() time — a later plugin hot-reload only affects
		// sessions started after the reload; a session already running keeps
		// whatever detector it was constructed with (see
		// detection.ResolveDetectorForProgram).
		sd, ok := detection.ResolveDetectorForProgram(cc.instance.GetProgram())
		if !ok {
			sd = detection.NewStatusDetector()
		}
		// Tag it with the session name for detection event attribution.
		sd.SetSessionID(cc.sessionName)

		// Create idle detector — inject sd so both components share one ring buffer.
		id := detection.NewIdleDetectorWithDetector(cc.sessionName, pa, detection.DefaultIdleDetectorConfig(), sd)

		// CRITICAL FIX: Restore idle detector state from persisted timestamps
		// This prevents false "timeout" detection after server restarts by maintaining
		// temporal continuity between historical activity and idle detection.
		//
		// We use LastMeaningfulOutput as the source of truth because:
		// 1. It excludes tmux status banners (more accurate activity signal)
		// 2. It's already used by review queue for staleness detection
		// 3. It's persisted to storage and restored on startup
		//
		// This restoration happens BEFORE the detector starts analyzing PTY output,
		// so the first DetectState() call will have accurate historical context.
		if cc.instance != nil && !cc.instance.LastMeaningfulOutputTime().IsZero() {
			id.InitializeFromTimestamp(cc.instance.LastMeaningfulOutputTime())
		}

		// MIGRATION: Handle old sessions without LastMeaningfulOutput timestamp.
		// These sessions were created before this tracking was implemented and show
		// "20412d ago" (epoch: 1970-01-01) in the review queue.
		//
		// Migration strategy (in order of preference):
		// 1. Use CreatedAt if available (best approximation of session age)
		// 2. Use time.Now() as last resort (for transient tmux-only sessions)
		//
		// This timestamp will be persisted the next time the session state is saved,
		// completing the migration.
		if cc.instance != nil && cc.instance.LastMeaningfulOutputTime().IsZero() {
			var migrationTime time.Time
			var migrationSource string

			if !cc.instance.GetCreatedAt().IsZero() {
				// Prefer CreatedAt: gives accurate age for persistent sessions
				migrationTime = cc.instance.GetCreatedAt()
				migrationSource = "CreatedAt"
			} else {
				// Fallback for transient sessions: use current time
				// Better to show "idle for 0s" than "20412d ago"
				migrationTime = time.Now()
				migrationSource = "time.Now()"
			}

			log.Info("migrating old session: initializing lastmeaningfuloutput", "session", cc.sessionName, "from", migrationSource, "time", migrationTime)
			cc.instance.SetLastMeaningfulOutput(migrationTime)
			id.InitializeFromTimestamp(migrationTime)
		}

		// Create command queue with persistence
		q, err := cmdexec.NewCommandQueueWithPersistence(cc.sessionName, getQueuePersistDir())
		if err != nil {
			startErr = fmt.Errorf("failed to create command queue: %w", err)
			return
		}

		// Create command history with persistence
		h, err := cmdexec.NewCommandHistoryWithPersistence(cc.sessionName, getHistoryPersistDir())
		if err != nil {
			startErr = fmt.Errorf("failed to create command history: %w", err)
			return
		}

		// Create command executor
		exec := cmdexec.NewCommandExecutor(cc.sessionName, pa, rs, sd, q)

		// Set up result callback to automatically add to history.
		// Captures h directly — safe since h is never replaced after Start().
		exec.SetResultCallback(func(result *cmdexec.ExecutionResult) {
			if err := h.AddFromResult(result); err != nil {
				log.Error("failed to add execution result to history", "err", err)
			}
		})

		// Set up context for lifecycle management
		innerCtx, cancel := context.WithCancel(ctx)

		// Drive idle detector from PTY events so lastActivity reflects actual output time.
		// This replaces polling-only updates: lastActivity now resets on every PTY read,
		// giving accurate idle duration even when active patterns persist in old scrollback.
		// Also notify the rate limit handler so it processes output immediately rather than
		// waiting for the 500ms polling interval.
		//
		// The closures load from atomic pointers so they always see the current handler
		// even if wired before cc.rateLimitHandler is stored.
		rs.SetOnOutput(func() {
			if detector := cc.idleDetector.Load(); detector != nil {
				detector.RecordActivity()
			}
			if handler := cc.rateLimitHandler.Load(); handler != nil {
				handler.NotifyOutput()
			}
			// Signal status-check goroutine; non-blocking drop if already pending.
			select {
			case cc.statusCheckCh <- struct{}{}:
			default:
			}
		})

		// Wire PTY-EOF callback so the owning Instance can transition state when the
		// program exits unexpectedly (not via an explicit Stop() call).
		if cc.onEOFCallback != nil {
			rs.OnEOF = cc.onEOFCallback
		}

		// Start response stream
		if err := rs.Start(innerCtx); err != nil {
			cancel()
			startErr = fmt.Errorf("failed to start response stream: %w", err)
			return
		}

		// Publish all sub-components atomically so read paths see a consistent view.
		cc.ptyAccess.Store(pa)
		cc.responseStream.Store(rs)
		cc.rateLimitHandler.Store(rlh)
		cc.statusDetector.Store(sd)
		cc.idleDetector.Store(id)
		cc.queue.Store(q)
		cc.executor.Store(exec)
		cc.history.Store(h)

		// Start status-change background goroutine (exits via ctx cancellation).
		// Always start unconditionally: for sessions loaded from the database,
		// wireStatusChangeCallback is called AFTER Start(), so the listener may be
		// nil here but will be wired later. runStatusChangeLoop handles nil listeners.
		statusLoopDone := make(chan struct{})
		go cc.runStatusChangeLoop(innerCtx, statusLoopDone)

		// Start command executor
		if err := exec.Start(innerCtx); err != nil {
			cancel()
			_ = rs.Stop() // best-effort cleanup; startErr below is the real error
			startErr = fmt.Errorf("failed to start command executor: %w", err)
			return
		}

		// Start rate limit detection
		rlh.Start()

		l.ctx = innerCtx
		l.cancel = cancel
		l.statusLoopDone = statusLoopDone
	})

	if startErr != nil {
		return startErr
	}

	cc.started.Store(true)
	log.Info("claude controller started", "session", cc.sessionName)
	return nil
}

// Stop stops all background operations and cleans up resources.
//
// The lifecycle write lock is held only to cancel the context and clear the lifecycle
// fields. All slow cleanup (goroutine joins via executor.Stop/responseStream.Stop, disk
// I/O via queue.Save/history.Save) runs OUTSIDE the lock, so concurrent callers of
// GetCurrentStatus, GetRecentOutput, Subscribe, etc. are never blocked.
func (cc *ClaudeController) Stop() error {
	// Phase 1: grab the cancel function and mark as stopped (brief write lock).
	cc.started.Store(false)
	var cancelFn context.CancelFunc
	var statusLoopDone chan struct{}
	cc.lifecycle.Write(func(l *controllerLifecycle) {
		if l.cancel == nil {
			return
		}
		cancelFn = l.cancel
		statusLoopDone = l.statusLoopDone
		l.ctx = nil
		l.cancel = nil
		l.statusLoopDone = nil
	})
	if cancelFn == nil {
		return fmt.Errorf("controller not started")
	}
	cancelFn() // Signal all background goroutines to stop.
	if statusLoopDone != nil {
		select {
		case <-statusLoopDone: // Join runStatusChangeLoop before returning.
		case <-time.After(stopJoinTimeout):
			log.Error("claude controller stop: runStatusChangeLoop did not exit within timeout",
				"session", cc.sessionName, "timeout", stopJoinTimeout)
		}
	}

	// Phase 2: swap out sub-components atomically. New callers see nil immediately;
	// in-flight callers already hold local references and finish normally.
	exec := cc.executor.Swap(nil)
	rs := cc.responseStream.Swap(nil)
	rlh := cc.rateLimitHandler.Swap(nil)
	q := cc.queue.Swap(nil)
	h := cc.history.Swap(nil)
	cc.ptyAccess.Store(nil)
	cc.statusDetector.Store(nil)
	cc.idleDetector.Store(nil)

	cc.planPane.Store(int32(detection.PlanPaneNone))

	// Phase 3: slow cleanup — outside any lock.
	var errs []error

	if exec != nil {
		if err := exec.Stop(); err != nil {
			errs = append(errs, fmt.Errorf("executor stop error: %w", err))
		}
	}

	if rs != nil {
		if err := rs.Stop(); err != nil {
			errs = append(errs, fmt.Errorf("response stream stop error: %w", err))
		}
	}

	if rlh != nil {
		rlh.Stop()
	}

	if q != nil {
		if err := q.Save(); err != nil {
			errs = append(errs, fmt.Errorf("queue save error: %w", err))
		}
	}

	if h != nil {
		if err := h.Save(); err != nil {
			errs = append(errs, fmt.Errorf("history save error: %w", err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("stop errors: %v", errs)
	}

	log.Info("claude controller stopped", "session", cc.sessionName)
	return nil
}

// SendCommand sends a command to the Claude instance (queued execution).
func (cc *ClaudeController) SendCommand(text string, priority int) (string, error) {
	if !cc.started.Load() {
		return "", fmt.Errorf("controller not started")
	}

	q := cc.queue.Load()
	if q == nil {
		return "", fmt.Errorf("controller not started")
	}

	cmd := &cmdexec.Command{
		ID:        generateCommandID(),
		Text:      text,
		Priority:  priority,
		Timestamp: time.Now(),
		Status:    cmdexec.CommandPending,
	}

	if err := q.Enqueue(cmd); err != nil {
		return "", fmt.Errorf("failed to enqueue command: %w", err)
	}

	log.Info("command queued", "session", cc.sessionName, "text", text, "id", cmd.ID, "priority", priority)

	return cmd.ID, nil
}

// SendCommandImmediate sends a command for immediate execution (bypasses queue)
// and blocks for the whole turn. A failed PTY write is only in result.Error;
// onWrite callbacks receive the write result as soon as the write returns.
func (cc *ClaudeController) SendCommandImmediate(text string, onWrite ...func(error)) (*cmdexec.ExecutionResult, error) {
	if !cc.started.Load() {
		return nil, fmt.Errorf("controller not started")
	}

	exec := cc.executor.Load()
	if exec == nil {
		return nil, fmt.Errorf("controller not started")
	}

	cmd := &cmdexec.Command{
		ID:        generateCommandID(),
		Text:      text,
		Priority:  100, // High priority for immediate commands
		Timestamp: time.Now(),
		Status:    cmdexec.CommandPending,
		OnWrite: func(err error) {
			for _, f := range onWrite {
				f(err)
			}
		},
	}

	result, err := exec.ExecuteImmediate(cmd)
	if err != nil {
		return nil, fmt.Errorf("failed to execute immediate command: %w", err)
	}

	if h := cc.history.Load(); h != nil {
		if err := h.AddFromResult(result); err != nil {
			log.Error("failed to add immediate execution to history", "err", err)
		}
	}

	log.Info("immediate command executed", "session", cc.sessionName, "text", text, "id", cmd.ID)

	return result, nil
}

// GetCommandStatus retrieves the current status of a command.
func (cc *ClaudeController) GetCommandStatus(commandID string) (*cmdexec.Command, error) {
	if exec := cc.executor.Load(); exec != nil {
		if currentCmd := exec.GetCurrentCommand(); currentCmd != nil && currentCmd.ID == commandID {
			return currentCmd, nil
		}
	}

	if q := cc.queue.Load(); q != nil {
		if cmd, err := q.Get(commandID); err == nil {
			return cmd, nil
		}
	}

	if h := cc.history.Load(); h != nil {
		if entries := h.GetByCommandID(commandID); len(entries) > 0 {
			return &entries[0].Command, nil
		}
	}

	return nil, fmt.Errorf("command '%s' not found", commandID)
}

// CancelCommand cancels a pending command in the queue.
func (cc *ClaudeController) CancelCommand(commandID string) error {
	q := cc.queue.Load()
	if q == nil {
		return fmt.Errorf("queue not initialized")
	}
	return q.Cancel(commandID)
}

// GetCurrentCommand returns the currently executing command, if any.
func (cc *ClaudeController) GetCurrentCommand() *cmdexec.Command {
	if exec := cc.executor.Load(); exec != nil {
		return exec.GetCurrentCommand()
	}
	return nil
}

// GetQueuedCommands returns all commands currently in the queue.
func (cc *ClaudeController) GetQueuedCommands() []*cmdexec.Command {
	if q := cc.queue.Load(); q != nil {
		return q.List()
	}
	return nil
}

// GetQueuedCommandsCount returns the number of commands in the queue without
// allocating a slice. Use this instead of len(GetQueuedCommands()) on hot paths.
func (cc *ClaudeController) GetQueuedCommandsCount() int {
	if q := cc.queue.Load(); q != nil {
		return q.Len()
	}
	return 0
}

// GetCommandHistory returns recent command history.
func (cc *ClaudeController) GetCommandHistory(limit int) []*cmdexec.HistoryEntry {
	h := cc.history.Load()
	if h == nil {
		return nil
	}
	if limit <= 0 {
		return h.GetAll()
	}
	return h.GetRecent(limit)
}

// SearchHistory searches command history by text.
func (cc *ClaudeController) SearchHistory(query string) []*cmdexec.HistoryEntry {
	if h := cc.history.Load(); h != nil {
		return h.Search(query)
	}
	return nil
}

// GetHistoryStatistics returns statistics about command execution.
func (cc *ClaudeController) GetHistoryStatistics() cmdexec.HistoryStatistics {
	if h := cc.history.Load(); h != nil {
		return h.GetStatistics()
	}
	return cmdexec.HistoryStatistics{}
}

// Subscribe creates a new subscription to the response stream.
func (cc *ClaudeController) Subscribe(subscriberID string) (<-chan ptyio.ResponseChunk, error) {
	rs := cc.responseStream.Load()
	if rs == nil {
		return nil, fmt.Errorf("response stream not initialized")
	}
	return rs.Subscribe(subscriberID)
}

// Unsubscribe removes a subscription from the response stream.
func (cc *ClaudeController) Unsubscribe(subscriberID string) error {
	rs := cc.responseStream.Load()
	if rs == nil {
		return fmt.Errorf("response stream not initialized")
	}
	return rs.Unsubscribe(subscriberID)
}

// oscStaleThreshold bounds how long a stale OSC title is trusted after the
// PTY stops producing real output. Compared against IdleDetector.GetLastActivityNs(),
// already updated on every real PTY read independent of this feature. Set
// well above OSCDebounceDelay/spinner redraw cadence so no legitimate
// in-progress spinner can trip it.
const oscStaleThreshold = 5 * time.Second

// classifyOSC extracts and classifies the OSC window-title payload from tail.
// Returns ok=false whenever the controller isn't started, the PTY has been
// silent longer than oscStaleThreshold, or no title is present — callers
// must fall back to text-pattern detection (AC7) and, if caching this
// result, tag the entry with oscContributed=ok (see oscCacheStillFresh).
func (cc *ClaudeController) classifyOSC(tail string) (dtypes.OSCStatus, bool) {
	if !cc.IsStarted() {
		return dtypes.OSCStatusNone, false
	}
	if detector := cc.idleDetector.Load(); detector != nil {
		if ns := detector.GetLastActivityNs(); ns > 0 && time.Since(time.Unix(0, ns)) > oscStaleThreshold {
			return dtypes.OSCStatusNone, false
		}
	}
	title, ok := ansi.ExtractLastOSC(tail, "0", "2")
	if !ok {
		return dtypes.OSCStatusNone, false
	}
	return binaries.ClassifyOSCTitle(title)
}

// applyOSCStatusOverride applies osc as an asymmetric, upgrade-only overlay:
// it may only promote textStatus toward Executing/Idle (never demote a
// higher-urgency result), gated by the same IsOSCExecutingPromotable/
// IsOSCIdlePromotable predicates the IdleState-side overlay uses.
func applyOSCStatusOverride(textStatus detection.DetectedStatus, textDesc string, osc dtypes.OSCStatus) (detection.DetectedStatus, string) {
	switch osc {
	case dtypes.OSCStatusExecuting:
		if detection.IsOSCExecutingPromotable(textStatus) {
			return detection.StatusExecuting, "osc_title: spinner glyph detected"
		}
	case dtypes.OSCStatusIdle:
		if detection.IsOSCIdlePromotable(textStatus) {
			return detection.StatusIdle, "osc_title: idle marker (✳) detected"
		}
	}
	return textStatus, textDesc
}

// GetCurrentStatus detects the current status of the Claude instance: the status of the
// PTY tail, overlaid with the plan pane state the status loop last saw on screen. It never
// captures the screen itself.
func (cc *ClaudeController) GetCurrentStatus() (detection.DetectedStatus, string) {
	status, desc := cc.tailStatus()
	return detection.OverlayPlanPane(detection.PlanPane(cc.planPane.Load()), status, desc)
}

// tailStatus detects the status shown by the PTY tail.
//
// Two optimisations are applied on every call:
//  1. Tail slicing — only the last statusDetectionTailBytes bytes of the
//     terminal content are examined. Status indicators (◇ Ready, Thinking…,
//     esc to interrupt) always appear near the current cursor position, so
//     scanning the full scrollback is unnecessary.
//  2. Content hash cache — a FNV-64a hash of the tail is compared against the
//     previous call. If the tail is unchanged the cached result is returned
//     immediately with zero allocations.
//
// This function holds no lifecycle lock — it reads ptyAccess and statusDetector
// via atomic.Pointer, and the status/idle caches via atomic.Pointer. It therefore never
// blocks when Stop() is running its slow cleanup.
func (cc *ClaudeController) tailStatus() (detection.DetectedStatus, string) {
	pa := cc.ptyAccess.Load()
	if pa == nil {
		return detection.StatusUnknown, "PTY not initialized"
	}

	// Fast path: hash the tail bytes in-place (no copy) for cache check.
	h, hasData := pa.GetRecentHash(statusDetectionTailBytes)
	if !hasData {
		return detection.StatusUnknown, "No terminal content"
	}

	if sc := cc.statusCache.Load(); sc != nil && sc.tailHash == h && cc.oscCacheStillFresh(sc.oscContributed) {
		return sc.status, sc.desc
	}

	// Cache miss: read tail into pooled buffer; convert to string before returning the buffer.
	bufp := tailBufPool.Get().(*[]byte)
	n := pa.GetRecentOutputInto(*bufp, statusDetectionTailBytes)
	if n == 0 {
		tailBufPool.Put(bufp)
		return detection.StatusUnknown, "No terminal content"
	}
	tail := string((*bufp)[:n])
	tailBufPool.Put(bufp)
	filtered, _ := filterTmuxMetadata(tail)

	// Line-based reverse scan: process from the most recent line backwards.
	// This ensures a fresh idle prompt on the last line ("? for shortcuts",
	// "> ") beats a stale "esc to interrupt" that is still within the window
	// from an earlier turn.
	lines := lastNLines(filtered, statusDetectionLinesWindow)

	sd := cc.statusDetector.Load()
	if sd == nil {
		return detection.StatusUnknown, "status detector not initialized"
	}
	status, desc, count := sd.DetectWithContextAndCountFromLines(lines)

	// Case A: filterTmuxMetadata discarded all content because the tmux status bar
	// (starting with "[") is the only newline-bounded segment after tailContent snaps
	// to the first \n. For active sessions the spinner interleaves with the status bar
	// on the same "line", so its verbs ("thinking", "analyzing", …) appear in the raw
	// tail. Idle sessions only have the status bar text (no verbs) → no false positive.
	if status == detection.StatusUnknown && len(filtered) == 0 &&
		detection.HasClaudeSpinnerActivity(tail) {
		status = detection.StatusExecuting
		desc = "spinner_verb: active spinner in filtered-to-empty tail"
	}
	// Case B: the entire tail is a single long line (no \n after tailContent snap)
	// because the spinner uses absolute cursor positioning instead of newlines. Pattern
	// detection falls through to the Unknown catch-all when \x1b(B charset designators
	// (now stripped by ansiStripRegex) or other unhandled sequences break word matching.
	// Spinner verbs in the raw tail confirm the session is still active.
	if status == detection.StatusUnknown && len(lines) <= 1 &&
		detection.HasClaudeSpinnerActivity(tail) {
		status = detection.StatusExecuting
		desc = "spinner_verb: active spinner in single-line tail"
	}

	// Debug: log unexpected non-Active results for active controllers so we can
	// diagnose why thinking sessions don't show the Thinking chip.
	if status == detection.StatusReady || status == detection.StatusIdle || status == detection.StatusUnknown {
		snippet := tail
		if len(snippet) > 512 {
			snippet = snippet[len(snippet)-512:]
		}
		log.Debug("GetCurrentStatus: non-active result",
			"session", cc.sessionName,
			"status", status,
			"desc", desc,
			"subagent_count", count,
			"tail_len", len(tail),
			"filtered_len", len(filtered),
			"lines_count", len(lines),
			"tail_snippet", fmt.Sprintf("%q", snippet),
		)
	}

	osc, oscOK := cc.classifyOSC(tail)
	if oscOK {
		newStatus, newDesc := applyOSCStatusOverride(status, desc, osc)
		if newStatus != status {
			log.Debug("GetCurrentStatus: OSC override changed status", "session", cc.sessionName, "text_status", status, "new_status", newStatus)
		}
		status, desc = newStatus, newDesc
	}

	// count is stored in the cache (not returned — GetCurrentStatus's callers don't need
	// it) purely for coherence with GetStatusAndIdleInfo, which shares this same
	// atomic.Pointer[statusCacheEntry] cache keyed by tail hash. See ADR-001.
	cc.statusCache.Store(&statusCacheEntry{tailHash: h, status: status, desc: desc, subagentCount: count, oscContributed: oscOK})
	return status, desc
}

// filterTmuxMetadata removes common tmux UI elements from terminal output.
// This prevents false positive status detections from metadata like session names
// appearing in window titles, status bars, or shell prompts.
func filterTmuxMetadata(content string) (string, int) {
	// Fast path: if no line starts with '[' (tmux status bar marker), skip the rebuild.
	// Covers the common case where terminal output has no tmux metadata lines.
	if len(content) == 0 || (content[0] != '[' && !strings.Contains(content, "\n[")) {
		return content, 0
	}

	var sb strings.Builder
	sb.Grow(len(content))
	removedCount := 0
	first := true
	remaining := content

	for len(remaining) > 0 {
		// Slice off one line at a time without allocating a []string.
		var line string
		if idx := strings.IndexByte(remaining, '\n'); idx >= 0 {
			line = remaining[:idx+1] // includes the trailing \n
			remaining = remaining[idx+1:]
		} else {
			line = remaining
			remaining = ""
		}

		// Skip lines that look like tmux status bars:
		// - "[staplersquad_session-name]" window title format
		// - Lines starting with "[" followed by timestamp or session info
		trimmed := strings.TrimRight(strings.TrimLeft(line, " \t"), " \t\r\n")
		if len(trimmed) > 0 && trimmed[0] == '[' {
			removedCount++
			continue
		}

		if !first {
			sb.WriteByte('\n')
		}
		first = false
		sb.WriteString(line)
	}

	return sb.String(), removedCount
}

// lastNLines returns the last n lines of s as a slice.
// If s has fewer than n lines, all lines are returned.
// Scans backward to find the split point, avoiding allocation for the discarded prefix.
func lastNLines(s string, n int) []string {
	if n <= 0 {
		return nil
	}
	// Scan backward counting newlines; stop when we've found n of them.
	count := 0
	pos := len(s)
	for pos > 0 {
		pos--
		if s[pos] == '\n' {
			count++
			if count == n {
				// Split only the tail (avoids allocating headers for the discarded prefix).
				return strings.Split(s[pos+1:], "\n")
			}
		}
	}
	// Fewer than n newlines in the whole string — return all lines.
	return strings.Split(s, "\n")
}

// GetRecentOutput returns recent output from the PTY buffer.
// Holds no lifecycle lock; returns nil if the controller is not started.
func (cc *ClaudeController) GetRecentOutput(bytes int) []byte {
	pa := cc.ptyAccess.Load()
	if pa == nil {
		return nil
	}
	if bytes <= 0 {
		return pa.GetBuffer()
	}
	return pa.GetRecentOutput(bytes)
}

// IsStarted returns whether the controller is currently started.
func (cc *ClaudeController) IsStarted() bool {
	return cc.started.Load()
}

// GetSessionName returns the session name for this controller.
func (cc *ClaudeController) GetSessionName() string {
	return cc.sessionName
}

// GetInstance returns the InstanceContext backing this controller.
func (cc *ClaudeController) GetInstance() InstanceContext {
	return cc.instance
}

// SetExecutionOptions updates command execution options.
func (cc *ClaudeController) SetExecutionOptions(options cmdexec.ExecutionOptions) {
	if exec := cc.executor.Load(); exec != nil {
		exec.SetOptions(options)
	}
}

// GetExecutionOptions returns current execution options.
func (cc *ClaudeController) GetExecutionOptions() cmdexec.ExecutionOptions {
	if exec := cc.executor.Load(); exec != nil {
		return exec.GetOptions()
	}
	return cmdexec.DefaultExecutionOptions()
}

// ClearHistory removes all command history entries.
func (cc *ClaudeController) ClearHistory() error {
	h := cc.history.Load()
	if h == nil {
		return fmt.Errorf("history not initialized")
	}
	return h.Clear()
}

// ClearQueue removes all pending commands from the queue.
func (cc *ClaudeController) ClearQueue() error {
	q := cc.queue.Load()
	if q == nil {
		return fmt.Errorf("queue not initialized")
	}
	return q.Clear()
}

// IsIdle returns whether the Claude instance is currently idle (waiting for input).
// This uses pattern-based detection on terminal content.
func (cc *ClaudeController) IsIdle() bool {
	state, _ := cc.GetIdleState()
	return state == detection.IdleStateWaiting || state == detection.IdleStateTimeout
}

// IsActive returns whether the Claude instance is actively processing commands.
func (cc *ClaudeController) IsActive() bool {
	state, _ := cc.GetIdleState()
	return state == detection.IdleStateActive
}

// GetIdleState returns the current idle state with timing information.
// Returns the state and the timestamp of last activity.
//
// Applies the same tail-slice + hash-cache optimisations as GetCurrentStatus
// so that polling the idle state on an unchanged terminal is essentially free.
//
// Holds no lifecycle lock — reads ptyAccess and idleDetector via atomic.Pointer.
// This also fixes the re-entrant RWMutex bug that existed when calling
// cc.instance.Preview() → GetRecentOutput() → cc.mu.RLock() while already
// holding cc.mu.RLock(); with atomic pointers there is no lock to re-enter.
func (cc *ClaudeController) GetIdleState() (detection.IdleState, time.Time) {
	id := cc.idleDetector.Load()
	if id == nil {
		return detection.IdleStateUnknown, time.Time{}
	}

	pa := cc.ptyAccess.Load()

	var state detection.IdleState
	if pa != nil {
		h, hasData := pa.GetRecentHash(statusDetectionTailBytes)
		if hasData {
			if ic := cc.idleCache.Load(); ic != nil && ic.tailHash == h && cc.oscCacheStillFresh(ic.oscContributed) {
				state = ic.state
			} else {
				bufp := tailBufPool.Get().(*[]byte)
				n := pa.GetRecentOutputInto(*bufp, statusDetectionTailBytes)
				if n > 0 {
					tail := string((*bufp)[:n])
					tailBufPool.Put(bufp)
					filtered, _ := filterTmuxMetadata(tail)
					osc, oscOK := cc.classifyOSC(tail)
					if oscOK {
						state = id.DetectStateFromContentWithOSC(filtered, osc)
					} else {
						state = id.DetectStateFromContent(filtered)
					}
					cc.idleCache.Store(&idleCacheEntry{tailHash: h, state: state, oscContributed: oscOK})
				} else {
					tailBufPool.Put(bufp)
					state = id.GetState()
				}
			}
		} else {
			state = id.GetState()
		}
	} else {
		// No PTY access available — return the last cached state without
		// triggering the deprecated PTY-buffer detection path.
		state = id.GetState()
	}

	var lastActivity time.Time
	if ns := id.GetLastActivityNs(); ns != 0 {
		lastActivity = time.Unix(0, ns)
	}
	return state, lastActivity
}

// GetIdleStateInfo returns comprehensive idle state information.
func (cc *ClaudeController) GetIdleStateInfo() detection.IdleStateInfo {
	state, lastActivity := cc.GetIdleState()
	if cc.idleDetector.Load() == nil {
		return detection.IdleStateInfo{
			State:        detection.IdleStateUnknown,
			SessionName:  cc.sessionName,
			LastActivity: time.Now(),
		}
	}
	return detection.IdleStateInfo{
		State:        state,
		LastActivity: lastActivity,
		IdleDuration: time.Since(lastActivity),
		SessionName:  cc.sessionName,
	}
}

// resolveStatusFromTail computes status/desc/subagent-count from the filtered tail content
// on a status-cache miss, including the spinner-activity fallbacks and the non-active-result
// debug log. Extracted from GetStatusAndIdleInfo to keep that function's branching within
// lint's complexity gate.
func (cc *ClaudeController) resolveStatusFromTail(filtered, tail string) (detection.DetectedStatus, string, int) {
	var status detection.DetectedStatus
	var desc string
	var count int
	lines := lastNLines(filtered, statusDetectionLinesWindow)
	if sd := cc.statusDetector.Load(); sd != nil {
		status, desc, count = sd.DetectWithContextAndCountFromLines(lines)
		if status == detection.StatusUnknown && len(filtered) == 0 && detection.HasClaudeSpinnerActivity(tail) {
			status = detection.StatusExecuting
			desc = "spinner_verb: active spinner in filtered-to-empty tail"
		}
		if status == detection.StatusUnknown && len(lines) <= 1 && detection.HasClaudeSpinnerActivity(tail) {
			status = detection.StatusExecuting
			desc = "spinner_verb: active spinner in single-line tail"
		}
	}
	if status == detection.StatusReady || status == detection.StatusIdle || status == detection.StatusUnknown {
		snippet := tail
		if len(snippet) > 512 {
			snippet = snippet[len(snippet)-512:]
		}
		log.Debug("GetStatusAndIdleInfo: non-active result",
			"session", cc.sessionName,
			"status", status,
			"desc", desc,
			"subagent_count", count,
			"tail_len", len(tail),
			"filtered_len", len(filtered),
			"tail_snippet", fmt.Sprintf("%q", snippet),
		)
	}
	return status, desc, count
}

// refreshPlanPane publishes what the rendered screen shows of Claude Code's plan sidebar.
// The raw PTY tail cannot show it: the pane is painted by cursor position and not repainted
// once idle. It reports false, keeping the previous value, when the screen cannot be read.
func (cc *ClaudeController) refreshPlanPane(ctx context.Context) bool {
	if cc.instance == nil || !strings.Contains(strings.ToLower(cc.instance.GetProgram()), "claude") {
		return true
	}
	// A busy title already decides the answer, so spare the capture. Tail text alone does
	// not: the pane may quote "esc to interrupt".
	if status, _ := cc.tailStatus(); status == detection.StatusExecuting && cc.titleShowsWork() {
		cc.planPane.Store(int32(detection.PlanPaneNone))
		return true
	}
	screen, err := cc.instance.CapturePaneContentContext(ctx)
	if err != nil {
		log.Debug("plan pane check: capture failed", "session", cc.sessionName, "err", err)
		return false
	}
	cc.planPane.Store(int32(detection.DetectPlanPane(strings.Split(screen, "\n"))))
	return true
}

func (cc *ClaudeController) titleShowsWork() bool {
	osc, ok := cc.classifyOSC(string(cc.GetRecentOutput(statusDetectionTailBytes)))
	return ok && osc == dtypes.OSCStatusExecuting
}

// GetStatusAndIdleInfo returns both the detected status and idle state info in one call.
// Saves one GetRecentHash (murmur3 over 4KB) and one cache.Read on every poll tick
// compared to calling GetCurrentStatus + GetIdleStateInfo separately.
func (cc *ClaudeController) GetStatusAndIdleInfo() (detection.DetectedStatus, string, detection.IdleStateInfo, int) {
	status, desc, idle, count := cc.tailStatusAndIdleInfo()
	status, desc = detection.OverlayPlanPane(detection.PlanPane(cc.planPane.Load()), status, desc)
	return status, desc, idle, count
}

func (cc *ClaudeController) tailStatusAndIdleInfo() (detection.DetectedStatus, string, detection.IdleStateInfo, int) {
	id := cc.idleDetector.Load()
	pa := cc.ptyAccess.Load()

	buildIdleInfo := func(state detection.IdleState) detection.IdleStateInfo {
		var lastActivity time.Time
		if id != nil {
			if ns := id.GetLastActivityNs(); ns != 0 {
				lastActivity = time.Unix(0, ns)
			}
		}
		return detection.IdleStateInfo{
			State:        state,
			LastActivity: lastActivity,
			IdleDuration: time.Since(lastActivity),
			SessionName:  cc.sessionName,
		}
	}

	if pa == nil {
		return detection.StatusUnknown, "PTY not initialized", buildIdleInfo(detection.IdleStateUnknown), 0
	}

	h, hasData := pa.GetRecentHash(statusDetectionTailBytes)
	if !hasData {
		return detection.StatusUnknown, "No terminal content", buildIdleInfo(detection.IdleStateUnknown), 0
	}

	// Two independent lock-free loads replace the former single RLock read.
	var statusHit, idleHit bool
	var cachedStatus detection.DetectedStatus
	var cachedDesc string
	var cachedCount int
	var cachedIdleState detection.IdleState
	if sc := cc.statusCache.Load(); sc != nil && sc.tailHash == h && cc.oscCacheStillFresh(sc.oscContributed) {
		statusHit = true
		cachedStatus = sc.status
		cachedDesc = sc.desc
		cachedCount = sc.subagentCount
	}
	if ic := cc.idleCache.Load(); ic != nil && ic.tailHash == h && cc.oscCacheStillFresh(ic.oscContributed) {
		idleHit = true
		cachedIdleState = ic.state
	}
	if statusHit && idleHit {
		return cachedStatus, cachedDesc, buildIdleInfo(cachedIdleState), cachedCount
	}

	// Cache miss: read tail into pooled buffer; convert to string before returning the buffer.
	bufp := tailBufPool.Get().(*[]byte)
	n := pa.GetRecentOutputInto(*bufp, statusDetectionTailBytes)
	if n == 0 {
		tailBufPool.Put(bufp)
		return detection.StatusUnknown, "No terminal content", buildIdleInfo(detection.IdleStateUnknown), 0
	}
	tail := string((*bufp)[:n])
	tailBufPool.Put(bufp)
	filtered, _ := filterTmuxMetadata(tail)

	var status detection.DetectedStatus
	var desc string
	var count int
	var idleState detection.IdleState

	osc, oscOK := cc.classifyOSC(tail)

	if statusHit {
		status, desc, count = cachedStatus, cachedDesc, cachedCount
	} else {
		status, desc, count = cc.resolveStatusFromTail(filtered, tail)
		// Guard against an uninitialized statusDetector: resolveStatusFromTail
		// leaves status at its zero value (StatusUnknown) in that case, and
		// StatusUnknown is in both OSC promotable sets — without this guard an
		// uninitialized detector could report a confident StatusExecuting/
		// StatusIdle sourced entirely from OSC instead of surfacing the
		// uninitialized state.
		if oscOK && cc.statusDetector.Load() != nil {
			newStatus, newDesc := applyOSCStatusOverride(status, desc, osc)
			if newStatus != status {
				log.Debug("GetStatusAndIdleInfo: OSC override changed status", "session", cc.sessionName, "text_status", status, "new_status", newStatus)
			}
			status, desc = newStatus, newDesc
		}
	}

	if idleHit {
		idleState = cachedIdleState
	} else if id != nil {
		if oscOK {
			idleState = id.DetectStateFromContentWithOSC(filtered, osc)
		} else {
			idleState = id.DetectStateFromContent(filtered)
		}
	}

	if !statusHit {
		cc.statusCache.Store(&statusCacheEntry{tailHash: h, status: status, desc: desc, subagentCount: count, oscContributed: oscOK})
	}
	if !idleHit {
		cc.idleCache.Store(&idleCacheEntry{tailHash: h, state: idleState, oscContributed: oscOK})
	}
	return status, desc, buildIdleInfo(idleState), count
}

// GetIdleDuration returns how long the session has been idle.
func (cc *ClaudeController) GetIdleDuration() time.Duration {
	if id := cc.idleDetector.Load(); id != nil {
		return id.GetIdleDuration()
	}
	return 0
}

// GetRateLimitState returns the current rate limit detection state.
func (cc *ClaudeController) GetRateLimitState() ratelimit.RateLimitState {
	if rlh := cc.rateLimitHandler.Load(); rlh != nil {
		return rlh.GetRateLimitState()
	}
	return ratelimit.StateNone
}

// GetExitContent returns the last bytes captured before the PTY exited.
// Returns nil if the controller has no response stream or no exit content was recorded.
func (cc *ClaudeController) GetExitContent() []byte {
	if rs := cc.responseStream.Load(); rs != nil {
		return rs.GetExitTail()
	}
	return nil
}

// GetEscapeParser returns the escape code parser from the response stream.
// Returns nil if the controller is not started or has no response stream.
func (cc *ClaudeController) GetEscapeParser() *analytics.EscapeCodeParser {
	if rs := cc.responseStream.Load(); rs != nil {
		return rs.GetEscapeParser()
	}
	return nil
}

// GetTotalBytesWritten returns the monotonic PTY byte offset from the response
// stream's circular buffer. Returns 0 if the controller is not started or has
// no response stream.
func (cc *ClaudeController) GetTotalBytesWritten() int64 {
	if rs := cc.responseStream.Load(); rs != nil {
		return rs.GetTotalBytesWritten()
	}
	return 0
}

// GetRateLimitResetTime returns the reset time from the rate limit handler.
// Returns zero time if no handler is active or no reset time is known.
func (cc *ClaudeController) GetRateLimitResetTime() time.Time {
	if rlh := cc.rateLimitHandler.Load(); rlh != nil {
		return rlh.GetResetTime()
	}
	return time.Time{}
}

// GetRateLimitHandler returns the rate limit PTY consumer (for callback wiring).
// Returns nil if the controller has not been started yet.
func (cc *ClaudeController) GetRateLimitHandler() *ratelimit.PTYConsumer {
	return cc.rateLimitHandler.Load()
}

// SetRateLimitEnabled enables or disables rate limit detection.
func (cc *ClaudeController) SetRateLimitEnabled(enabled bool) {
	if rlh := cc.rateLimitHandler.Load(); rlh != nil {
		rlh.SetEnabled(enabled)
	}
}

// IsRateLimitEnabled returns whether rate limit detection is enabled.
func (cc *ClaudeController) IsRateLimitEnabled() bool {
	if rlh := cc.rateLimitHandler.Load(); rlh != nil {
		return rlh.IsEnabled()
	}
	return false
}

// GetStatusDetector returns the status detector used by this controller.
// Used by GetDetectionEvents RPC to retrieve recent detection events for debugging.
func (cc *ClaudeController) GetStatusDetector() detection.TerminalDetector {
	return cc.statusDetector.Load()
}

// runStatusChangeLoop waits for output signals on statusCheckCh, and once more after output
// goes quiet, and calls registered listeners whenever the status transitions to a new value.
// It alone captures the screen, bounded by ctx, so Stop() can interrupt a capture.
// Exits when ctx is cancelled (i.e., when Stop() calls cancel()).
func (cc *ClaudeController) runStatusChangeLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	after := cc.settleAfter
	if after == nil {
		after = time.After
	}
	var settle <-chan time.Time
	retries := 0
	for {
		output := false
		select {
		case <-ctx.Done():
			return
		case <-cc.statusCheckCh:
			output = true
		case <-settle:
		}

		captured := cc.refreshPlanPane(ctx)
		if ctx.Err() != nil {
			return
		}
		cc.emitStatusChange()

		// Armed after the capture, so the next one is not served from its cache.
		switch {
		case output:
			retries, settle = planCaptureRetries, after(planSettleDelay)
		case !captured && retries > 0:
			retries, settle = retries-1, after(planSettleDelay)
		default:
			settle = nil
		}
	}
}

// emitStatusChange calls the listeners if the status differs from the one last sent.
func (cc *ClaudeController) emitStatusChange() {
	newStatus, _ := cc.GetCurrentStatus()

	last := detection.DetectedStatus(cc.lastEmittedStatus.Load())
	if newStatus == last {
		return
	}
	cc.lastEmittedStatus.Store(int64(newStatus))

	var ls []StatusChangeListener
	cc.listeners.Read(func(listeners []StatusChangeListener) {
		ls = make([]StatusChangeListener, len(listeners))
		copy(ls, listeners)
	})

	for _, fn := range ls {
		fn(newStatus, cc.sessionName)
	}
}

func generateCommandID() string {
	return fmt.Sprintf("cmd_%d", time.Now().UnixNano())
}

func getQueuePersistDir() string {
	return getPersistDir()
}

func getHistoryPersistDir() string {
	return getPersistDir()
}

func getPersistDir() string {
	homeDir := os.Getenv("HOME")
	if homeDir == "" {
		homeDir = "/tmp"
	}
	return homeDir + "/.stapler-squad"
}
