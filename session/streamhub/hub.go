package streamhub

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/resize"
)

// errSlowSubscriberEvicted is the eviction reason logged when a subscriber's
// outbound queue stays full past slowSubscriberGrace (Task 1.2.1e), as
// opposed to a Transport.Send error (Task 1.2.1g).
var errPaintBacklog = errors.New("streamhub: more than maxPaintBacklog frames or maxPaintBacklogBytes bytes arrived during the first paint")

var errFirstPaintTimeout = errors.New("streamhub: subscriber never ran FirstPaint")

var errSlowSubscriberEvicted = errors.New("streamhub: subscriber outbound queue full past grace period")

const (
	// defaultSubscriberBufferSize bounds each subscriber's outbound queue
	// depth, mirroring the buffered channel size
	// TmuxSession.SubscribeToControlModeUpdates uses today
	// (session/tmux/control_mode.go).
	defaultSubscriberBufferSize = 100

	// defaultSlowSubscriberGrace mirrors controlModeSlowSubscriberGrace
	// (session/tmux/control_mode.go:51): how long a subscriber's outbound
	// queue may stay observed-full before it is evicted as unable to keep
	// up, rather than being evicted on the very first full send (which
	// would disconnect healthy-but-bursty consumers, not just stuck ones).
	defaultSlowSubscriberGrace = 250 * time.Millisecond

	// defaultFirstPaintMaxAwait bounds how long a ManualFirstPaint subscriber, which has no writer
	// and whose frames are dropped as superseded, may wait for its FirstPaint.
	defaultFirstPaintMaxAwait = 30 * time.Second

	// DefaultHubTeardownGrace is how long a StreamHub with zero subscribers
	// waits before tearing down control mode, so a brief reconnect doesn't
	// kill it (Story 1.2.2).
	DefaultHubTeardownGrace = 5 * time.Second

	// captureTimeout bounds each individual SetWindowSizeContext/
	// CapturePaneContentRawContext call against the underlying tmux session.
	// It's the fallback ceiling used whenever no caller-derived deadline is
	// tighter (e.g. currentSnapshot's attach-time capture, which has no
	// resize-vote caller to inherit a deadline from); applyNegotiatedSize
	// derives its own deadline from the resize caller's ctx via
	// context.WithTimeout so an early upstream disconnect still cancels
	// promptly instead of waiting out this ceiling.
	captureTimeout = 5 * time.Second

	// captureRetryTimeout bounds the single post-resize capture retry; the resize
	// apply lock is held across it, so it is shorter than the first attempt.
	captureRetryTimeout = 1 * time.Second
)

// HubOption configures a StreamHub at construction time. Tests use these to
// shrink buffer sizes and grace periods so lifecycle/eviction assertions run
// in milliseconds instead of seconds; production callers can rely on the
// zero-value defaults below.
type HubOption func(*StreamHub)

// WithSubscriberBufferSize overrides the outbound queue depth for every
// subscriber attached after this option is applied.
func WithSubscriberBufferSize(n int) HubOption {
	return func(h *StreamHub) { h.subscriberBufferSize = n }
}

// WithSlowSubscriberGrace overrides how long a full outbound queue is
// tolerated before the subscriber is evicted.
func WithSlowSubscriberGrace(d time.Duration) HubOption {
	return func(h *StreamHub) { h.slowSubscriberGrace = d }
}

// WithTeardownGrace overrides how long the hub waits after its last
// subscriber detaches before tearing down.
func WithTeardownGrace(d time.Duration) HubOption {
	return func(h *StreamHub) { h.teardownGrace = d }
}

// WithResizeApplyTimeout pins the budget for one resize's SetWindowSize and capture, replacing
// the adaptive one (resize_budget.go); tests shrink it to exercise the timeout path in
// milliseconds.
func WithResizeApplyTimeout(d time.Duration) HubOption {
	return func(h *StreamHub) { h.resizeBudget.fixed = d }
}

// WithQuiescenceTimeout overrides the hard deadline a resize's
// quiescence-wait gives up at (default: 500ms, matching the pre-hub
// per-connection behavior). Tests use this to shrink the deadline so
// timeout-path assertions run in milliseconds.
func WithQuiescenceTimeout(d time.Duration) HubOption {
	return func(h *StreamHub) { h.quiescenceTimeout = d }
}

// WithQuiescenceQuietPeriod overrides how long a resize's quiescence-wait
// must see no update before declaring the reflow settled (default: 200ms).
func WithQuiescenceQuietPeriod(d time.Duration) HubOption {
	return func(h *StreamHub) { h.quiescenceQuietPeriod = d }
}

// WithBatchMaxWindow overrides the hub's BatchWindow ceiling (default:
// MaxBatchWindow, 20ms) — tests use this to shrink it so ceiling-flush
// assertions run in milliseconds.
func WithBatchMaxWindow(d time.Duration) HubOption {
	return func(h *StreamHub) { h.batchMaxWindow = d }
}

// WithOutputObserver installs a single pre-fan-out observer. It is invoked
// once per coalesced output unit, regardless of subscriber count.
func WithOutputObserver(fn func([]byte)) HubOption {
	return func(h *StreamHub) { h.outputObserver = fn }
}

// WithCaptureTap installs a capture tap that records raw output, drops,
// resizes and snapshots. A nil tap is a no-op.
func WithCaptureTap(t *CaptureTap) HubOption {
	return func(h *StreamHub) { h.tap = t }
}

// StreamHub is the single-owner runtime object for one tmux session's output
// stream: it fans output out to every attached subscriber over a
// Transport-agnostic interface, and is the sole caller of that session's
// resize/quiescence/capture-pane surface (Epic 1.3) via SessionController.
// Epic 1.2 implements the subscriber registry, fan-out, and
// lifecycle/teardown that this builds on.
type StreamHub struct {
	sessionName string
	controller  SessionController

	subscriberBufferSize  int
	slowSubscriberGrace   time.Duration
	firstPaintMaxAwait    time.Duration
	teardownGrace         time.Duration
	clock                 Clock
	interactive           interactivity // see qos.go
	qos                   *qos.Tracker
	activitySink          func(qos.Activity) error
	activity              activityState // see activity.go
	quiescenceTimeout     time.Duration
	resizeBudget          resizeBudget
	paneResized           func() // see RequestResizeNotify; guarded by resizeApplyMu
	resizeSettleDelay     time.Duration
	settle                settleState
	settleCaptures        atomic.Int64
	quiescenceQuietPeriod time.Duration
	batchMaxWindow        time.Duration
	outputObserver        func([]byte)
	tap                   *CaptureTap

	mu sync.Mutex
	// state only transitions to HubTornDown once ForceTeardown's close/
	// StopControlMode work has actually finished (see its doc comment) —
	// teardownInFlight is a separate exactly-once claim so a second,
	// concurrent ForceTeardown call is rejected immediately without
	// waiting for that work, instead of racing to call StopControlMode
	// twice.
	state            HubLifecycleState
	teardownInFlight bool
	// counted tracks whether this hub is currently included in streamhub_active_hubs;
	// registry-reused hubs re-enter the count when a subscriber re-attaches after teardown.
	counted bool
	// reactivatedDuringTeardown is set by AttachSubscriber when it observes
	// teardownInFlight, so ForceTeardown's final write can tell "genuinely
	// idle throughout" apart from "attached and detached again mid-
	// teardown" — len(subscribers)==0 alone can't distinguish those two
	// cases, and the latter can otherwise silently clobber a legitimate
	// HubDraining state (and its freshly-armed teardownTimer) that
	// removeSubscriber re-armed in response to the second detach.
	reactivatedDuringTeardown bool
	subscribers               map[SubscriberID]*subscriber
	teardownTimer             Timer

	// batchWindow is the hub's single opportunistic-with-ceiling
	// accumulation buffer and timer (Epic 2.1) — OnRawOutput feeds it
	// instead of broadcasting directly, so N attached subscribers share one
	// coalesce/flush pass per burst instead of each paying their own.
	batchWindow *BatchWindow

	// resizeMu guards negotiatedSize/resizing/resizeGeneration — kept
	// separate from mu (the subscriber-registry lock) so a slow
	// SessionController call (a real tmux ioctl/capture-pane) never blocks
	// AttachSubscriber/DetachSubscriber/Broadcast on unrelated subscribers.
	resizeMu       sync.Mutex
	negotiatedSize TerminalSize
	resizing       bool
	// suppressOutput makes OnRawOutput drop frames. It equals resizing, except that an in-stream
	// resync clears it just before splicing, so the spliced redraw and the output after the
	// capture are not themselves dropped.
	suppressOutput bool
	// resizeGeneration increments once per completed applyNegotiatedSize
	// call (success or failure), alongside resizing flipping back to
	// false. ForwardScroll (session package, via ResizeActivity) samples
	// this and resizing before/after its own independent pane-capture
	// window to detect a resize racing that capture (Fix 5) -- neither
	// StreamHub.RequestResize nor applyNegotiatedSize acquires
	// scrollForwardMu, so a resize can run fully concurrently with an
	// in-flight ForwardScroll; this counter is how that race is made
	// observable rather than silently corrupting ForwardScroll's
	// before/after content diff.
	resizeGeneration uint64

	// resizeApplyMu serializes RequestResize's full negotiate-then-apply
	// sequence end to end. Distinct from resizeMu (which only guards brief
	// negotiatedSize/resizing reads/writes) because it's held across
	// applyNegotiatedSize's whole SetWindowSize -> quiescence-wait ->
	// CapturePaneContent pipeline (can run for hundreds of ms) -- without
	// it, two subscribers voting for a resize near-simultaneously could
	// each observe changed == true under the brief resizeMu and both call
	// applyNegotiatedSize concurrently, violating its "exactly once per
	// call" contract.
	resizeApplyMu sync.Mutex

	// slowSubscriberDropsTotal counts slow-subscriber evictions (never
	// individual dropped frames — Story 1.4.2's AC is explicit that this must
	// increment once per eviction, not once per dropped frame). This is a
	// minimal internal counter standing in for the
	// streamhub_slow_subscriber_drops_total metric named in plan.md's
	// Observability Plan; wiring it to real Atlas/OTel metrics is Epic 3.2's
	// scope ("Registry consolidation & observability"), not this epic's.
	slowSubscriberDropsTotal atomic.Int64

	// resyncPending is true while a repaint for dropped frames is scheduled or running.
	resyncPending atomic.Bool
	// lastResyncNanos / lastResyncWarnNanos are clock times (UnixNano) of the last repaint pass and
	// its last failure log line; they rate-limit both.
	resyncFailures      atomic.Int32 // consecutive failed repaint captures
	lastResyncNanos     atomic.Int64
	lastResyncWarnNanos atomic.Int64

	// snapshotMu guards lastSnapshot — kept separate from mu (the
	// subscriber-registry lock) for the same reason resizeMu is separate:
	// AttachSubscriber reads it, and applyNegotiatedSize writes it, and
	// neither should contend with unrelated subscriber-registry operations.
	snapshotMu sync.Mutex

	// lastSnapshot is the most recent pane content captured by
	// applyNegotiatedSize's post-quiescence CapturePaneContent call, if any.
	// AttachSubscriber's CatchUpSnapshot (Story 1.2.1's AC) prefers this
	// cached value over issuing a fresh CapturePaneContent call, per this
	// project's root-cause concern about redundant capture-pane calls
	// (research/pitfalls.md) — nil until the first successful resize
	// quiescence cycle completes.
	lastSnapshot []byte

	// pumpActive tracks whether a production raw-output pump
	// (pumpControlModeOutputIntoHub, server/services) is currently running
	// for this hub. Guarded by mu, not a separate lock: TryStartPump/
	// MarkPumpExited are rare, non-blocking bookkeeping calls, not part of
	// any hot path this hub's other locks were split out to protect.
	// See TryStartPump's doc comment for why this exists.
	pumpActive bool

	// scrollForwardMu is the ScrollForwardAttachBarrier: held for the full
	// duration of an in-flight Instance.ForwardScroll call via
	// BeginScrollForward, and by AttachSubscriber across its entire attach
	// sequence (registration through sendCatchUpSnapshot's live capture) --
	// not just a point-in-time check, which would leave a window for a
	// forward to start after the check passed but before the catch-up
	// snapshot finished, letting a newly-attached subscriber's snapshot be
	// the mid-scroll pane content. Kept separate from mu so it's held only
	// across this rare, multi-hundred-ms path, never the hot broadcast
	// path. Always acquired before mu when both are needed
	// (AttachSubscriber -> registerSubscriberLocked), never the reverse.
	scrollForwardMu sync.Mutex
}

// BeginScrollForward claims the ScrollForwardAttachBarrier for the duration
// of one Instance.ForwardScroll call, returning a release func the caller
// must defer. See scrollForwardMu's doc comment.
func (h *StreamHub) BeginScrollForward() (release func()) {
	h.scrollForwardMu.Lock()
	return h.scrollForwardMu.Unlock
}

// NewStreamHub constructs a StreamHub for one tmux session, starting in
// HubStarting state with zero subscribers. controller is used by
// ForceTeardown and the resize/quiescence/capture pipeline; it may be nil in
// tests that never exercise either.
// WithFirstPaintMaxAwait overrides how long a ManualFirstPaint subscriber may wait for its
// FirstPaint before being evicted.
func WithFirstPaintMaxAwait(d time.Duration) HubOption {
	return func(h *StreamHub) { h.firstPaintMaxAwait = d }
}

func NewStreamHub(sessionName string, controller SessionController, opts ...HubOption) *StreamHub {
	h := &StreamHub{
		sessionName:           sessionName,
		controller:            controller,
		subscriberBufferSize:  defaultSubscriberBufferSize,
		slowSubscriberGrace:   defaultSlowSubscriberGrace,
		firstPaintMaxAwait:    defaultFirstPaintMaxAwait,
		teardownGrace:         DefaultHubTeardownGrace,
		clock:                 realClock{},
		quiescenceTimeout:     defaultQuiescenceTimeout,
		resizeSettleDelay:     defaultResizeSettleDelay,
		quiescenceQuietPeriod: defaultQuiescenceQuietPeriod,
		batchMaxWindow:        MaxBatchWindow,
		state:                 HubStarting,
		subscribers:           make(map[SubscriberID]*subscriber),
	}
	for _, opt := range opts {
		opt(h)
	}
	h.batchWindow = NewBatchWindow(h.onBatchFlush, WithMaxBatchWindow(h.batchMaxWindow), withBatchClock(h.clock))
	h.initQoS()

	incActiveHubs()
	recordHubCreated()
	h.counted = true
	log.Info("streamhub hub created", "session", sessionName, "resolved_path", "hub_owned")
	return h
}

// onBatchFlush is the hub's BatchWindow.onFlush callback: it broadcasts the
// flushed unit's bytes to every attached subscriber, after logging and
// recording the flush event (Story 3.2.2) — frames coalesced, byte count,
// and trigger reason, the same information an operator would otherwise only
// be able to reconstruct from `BatchWindow.FlushCount`/`TimersArmed`'s
// test-only instrumentation. Stamping unit.Seq/unit.Reason into the actual
// wire envelope a subscriber receives is Epic 2.2's WebSocketTransport
// scope, not this epic's.
func (h *StreamHub) onBatchFlush(unit BroadcastUnit) {
	// Debug, not Info: this fires on every coalesced flush (up to ~1/batch
	// window, i.e. many times per second per active session during
	// continuous output) — Story 3.2.2's flush telemetry is better read from
	// recordBatchFlushFramesCoalesced's metric than from a log line per flush.
	log.Debug("streamhub batch flushed",
		"session", h.sessionName,
		"frames_coalesced", unit.FramesCoalesced,
		"bytes", len(unit.Data),
		"reason", unit.Reason.String())
	recordBatchFlushFramesCoalesced(unit.FramesCoalesced)
	if h.outputObserver != nil {
		h.outputObserver(unit.Data)
	}
	h.Broadcast(unit.Data)
}

// State returns the hub's current HubLifecycleState.
func (h *StreamHub) State() HubLifecycleState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

// SubscriberCount returns the number of currently attached subscribers.
func (h *StreamHub) SubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subscribers)
}

// TryStartPump atomically claims the right to run this hub's raw-output
// pump, returning true for exactly one caller. AttachSubscriber's doc
// comment notes that reactivating a HubTornDown hub is HubRegistry's policy
// to own — this is that policy's missing half: a hub that has fully torn
// down (0 subscribers, grace period expired) has no pump goroutine left
// feeding it (MarkPumpExited already flipped this back to false), and
// nothing else restarts one on reattach, silently losing live output for
// the rest of the process's life. Callers (HubRegistry.GetOrCreate) should
// call this unconditionally after every LoadOrCompute — a healthy hub with
// pumpActive already true simply loses the CAS and spawns nothing, so this
// is safe to call on every reconnect, not just a detected cache-hit case.
func (h *StreamHub) TryStartPump() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pumpActive {
		return false
	}
	h.pumpActive = true
	return true
}

// MarkPumpExited records that this hub's raw-output pump has stopped
// running — called by pumpControlModeOutputIntoHub immediately before each
// of its return points, so TryStartPump's next caller can correctly restart
// one. See TryStartPump's doc comment.
func (h *StreamHub) MarkPumpExited() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pumpActive = false
}

// AttachSubscriber registers a new subscriber backed by transport, starts its
// writer goroutine, and returns its SubscriberID. Attaching during HubDraining
// cancels the pending teardown (Task 1.2.2a) and returns the hub to
// HubActive; attaching to a HubTornDown hub also reactivates it, since
// streamhub itself has no opinion on whether that's a legitimate reattach —
// that policy belongs to HubRegistry (Epic 3).
func (h *StreamHub) AttachSubscriber(transport Transport, capability SubscriberCapability) SubscriberID {
	// scrollForwardMu is held for the entire attach sequence, through
	// sendCatchUpSnapshot -- not just an initial lock-then-unlock barrier
	// check -- so a BeginScrollForward call that starts after this attach
	// has already passed the check can't begin until this attach's
	// catch-up snapshot has actually been captured and sent. A
	// point-in-time check alone left a window where an in-flight
	// ForwardScroll could still start after the check but before
	// sendCatchUpSnapshot's live pane capture, letting the newly-attached
	// subscriber's catch-up snapshot be the mid-scroll pane (Fix 4,
	// architecture-review BLOCKER). See scrollForwardMu's doc comment.
	h.scrollForwardMu.Lock()
	defer h.scrollForwardMu.Unlock()

	id := NewSubscriberID()
	sub := newSubscriber(id, transport, capability, h.subscriberBufferSize)
	count := h.registerSubscriberLocked(id, sub)

	// Story 1.2.1's AC: a newly-attached subscriber receives a CatchUpSnapshot
	// within this same call, not just the browser WebSocket path via its own
	// ad-hoc workaround (server/services/connectrpc_websocket.go) — every
	// Transport (MuxTransport, any future one) now gets the current pane
	// immediately instead of a blank pane until the next broadcast/resize.
	// This runs before startWriter so it is guaranteed to be the very first
	// Send call this transport ever receives, with no writer goroutine yet
	// running to race it.
	//
	// A ManualFirstPaint subscriber does neither: FirstPaint sends its paint and starts its
	// writer, so frames broadcast meanwhile queue behind it instead of racing it.
	if !capability.ManualFirstPaint {
		h.sendCatchUpSnapshot(sub)
		sub.startWriter(h.handleSubscriberSendError)
	} else {
		sub.armFirstPaintTimeout(h.clock, h.firstPaintMaxAwait, func() { h.removeSubscriber(id, errFirstPaintTimeout) })
	}

	log.Info("streamhub subscriber attached",
		"session", h.sessionName, "subscriber_id", string(id), "subscriber_count", count,
		"transport_type", fmt.Sprintf("%T", transport),
		"can_resize", capability.CanResize, "can_write", capability.CanWrite)
	recordSubscribersPerHub(count)
	recordSubscriberAttached()
	return id
}

// registerSubscriberLocked adds sub to the subscriber registry under mu,
// transitioning the hub's lifecycle state and canceling any pending
// teardown -- the mu-guarded portion of AttachSubscriber, split out so
// AttachSubscriber itself stays under this repo's function-length gate.
func (h *StreamHub) registerSubscriberLocked(id SubscriberID, sub *subscriber) (count int) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.subscribers[id] = sub
	h.cancelPendingTeardownLocked()
	if h.teardownInFlight {
		// ForceTeardown is mid-StopControlMode-call for this exact attach —
		// tell its final state write to skip claiming HubTornDown even if
		// this subscriber detaches again before that call returns (see
		// ForceTeardown's doc comment).
		h.reactivatedDuringTeardown = true
	}
	if !h.counted {
		h.counted = true
		incActiveHubs()
	}
	switch h.state {
	case HubStarting, HubActive, HubDraining, HubTornDown:
		h.state = HubActive
	default:
		panic("unhandled HubLifecycleState")
	}
	return len(h.subscribers)
}

// sendCatchUpSnapshot delivers the hub's current pane content directly to a
// newly-attached subscriber's Transport.Send (Story 1.2.1's AC), bypassing
// the subscriber's outbound queue/writer goroutine entirely — it runs before
// startWriter is ever called for sub, so there is no writer yet to race.
//
// A missing snapshot (h.controller is nil, as in most unit tests; or
// CapturePaneContent errors, most commonly because this is the very first
// subscriber of a brand-new hub and nothing has ever been captured yet) is
// graceful degradation, not a failure of AttachSubscriber: it is logged and
// skipped rather than treated as fatal.
func (h *StreamHub) sendCatchUpSnapshot(sub *subscriber) {
	content, ok := h.currentSnapshot()
	if !ok {
		return
	}
	if err := sub.transport.Send(content); err != nil {
		log.Warn("streamhub: CatchUpSnapshot send failed for newly-attached subscriber",
			"session", h.sessionName, "subscriber_id", string(sub.id), "error", err)
	}
}

// ErrUnknownSubscriber is returned by FirstPaint for a subscriber that already detached.
var ErrUnknownSubscriber = errors.New("streamhub: unknown subscriber")

// FirstPaint runs paint for a ManualFirstPaint subscriber, then starts its writer. paint captures
// and writes the subscriber's first snapshot directly (outside the hub's queue).
//
// Ordering: resizeApplyMu is held throughout, so no resize can capture-and-broadcast between
// paint's capture and its write. Frames broadcast before paint begins are dropped (the capture
// includes them, and replaying them would apply them twice, and nothing drains a queue then).
// Frames that arrive during paint are held, up to maxPaintBacklog, and the writer sends them
// right after the paint, so none is lost (those the capture already contains are duplicated).
// A paint that captured nothing loses the frames dropped before it; the caller decides whether
// that is worth failing the connection (the websocket handler paints blank). paint blocks resizes for its duration
// (one capture RPC plus one socket write), and is not given the hub's other locks.
func (h *StreamHub) FirstPaint(id SubscriberID, paint func() error) error {
	h.mu.Lock()
	sub, ok := h.subscribers[id]
	h.mu.Unlock()
	if !ok {
		return ErrUnknownSubscriber
	}

	h.resizeApplyMu.Lock()
	defer h.resizeApplyMu.Unlock()

	if !sub.beginFirstPaint() {
		return ErrUnknownSubscriber
	}
	err := paint()
	overflowed := sub.endFirstPaint()
	sub.startWriter(h.handleSubscriberSendError)
	if err == nil && overflowed {
		return errPaintBacklog
	}
	return err
}

// allAwaitingFirstPaint reports whether the hub has subscribers and every one is still waiting
// for its FirstPaint, so a resize broadcast would only be discarded.
func (h *StreamHub) allAwaitingFirstPaint() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subscribers) == 0 {
		return false
	}
	for _, sub := range h.subscribers {
		if !sub.awaitingFirstPaint.Load() {
			return false
		}
	}
	return true
}

// currentSnapshot returns the hub's best-known current pane content: the
// cached result of the most recent post-quiescence CapturePaneContent call
// if one exists, or a fresh on-demand capture otherwise (itself cached
// afterward) -- an attach never pays for a redundant capture-pane call when
// a recent one is already known-good.
//
// ok is false when no snapshot is available: h.controller is nil, the
// capture errors, or it succeeds with empty content.
func (h *StreamHub) currentSnapshot() (content []byte, ok bool) {
	// A full-state redraw is neither served from nor stored in the text cache: a cached one would
	// hand a later attacher the modes/title/cursor of whenever it was taken, and a later failed
	// capture would then fall back to a stale redraw dressed as the text snapshot.
	if redraw, ok := h.captureRedraw(); ok {
		return redraw, true
	}

	h.snapshotMu.Lock()
	cached := h.lastSnapshot
	h.snapshotMu.Unlock()
	if cached != nil {
		return cached, true
	}

	if h.controller == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
	defer cancel()
	captured, err := h.controller.CapturePaneContentRawContext(ctx)
	if err != nil {
		log.Info("streamhub: no CatchUpSnapshot available for newly-attached subscriber",
			"session", h.sessionName, "error", err)
		return nil, false
	}
	if captured == "" {
		return nil, false
	}

	prepared := ansiSnapshotPrefix + prepareSnapshotContent(captured)
	capturedBytes := []byte(withCursorSync(h.clock, prepared, h.controller))
	h.snapshotMu.Lock()
	h.lastSnapshot = capturedBytes
	h.snapshotMu.Unlock()
	return capturedBytes, true
}

// captureRedraw returns the controller's full-state redraw (modes, title, alt screen, cursor
// restored) as the complete snapshot bytes. ok is false when the controller has none — nil
// controller, no FullStateSnapshotter, a text-only backend, or a failed capture, which is logged
// and left to the caller's text-capture path.
func (h *StreamHub) captureRedraw() ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
	defer cancel()
	return h.captureRedrawContext(ctx)
}

func (h *StreamHub) captureRedrawContext(ctx context.Context) ([]byte, bool) {
	f, isCapable := h.controller.(FullStateSnapshotter)
	if !isCapable {
		return nil, false
	}
	snap, ok, err := f.CapturePaneRedraw(ctx)
	if err != nil {
		log.Info("streamhub: full-state redraw unavailable, falling back to text capture",
			"session", h.sessionName, "error", err)
		return nil, false
	}
	if !ok {
		return nil, false
	}
	return []byte(snap.Data), true
}

// DetachSubscriber removes the subscriber and stops its writer goroutine
// without leaking it. If this was the last subscriber, the hub schedules
// teardown after its grace period rather than tearing down immediately
// (Story 1.2.2). Detaching an unknown SubscriberID is a no-op.
func (h *StreamHub) DetachSubscriber(id SubscriberID) {
	h.removeSubscriber(id, nil)
}

// handleSubscriberSendError is the writer goroutine's callback for a failed
// Transport.Send (Task 1.2.1g). It evicts the subscriber via the exact same
// path as DetachSubscriber/slow-subscriber eviction, so the failure is
// reported and removed exactly once — never once per attempted frame, since
// the writer goroutine returns immediately after calling this.
func (h *StreamHub) handleSubscriberSendError(id SubscriberID, err error) {
	h.removeSubscriber(id, err)
}

// removeSubscriber is the single removal path shared by graceful detach,
// send-error eviction, and slow-subscriber eviction. reason is nil for a
// graceful detach and non-nil for an eviction, which only changes the log
// line — the registry/teardown-scheduling/close behavior is identical.
func (h *StreamHub) removeSubscriber(id SubscriberID, reason error) {
	h.mu.Lock()
	sub, ok := h.subscribers[id]
	if !ok {
		h.mu.Unlock()
		return
	}
	delete(h.subscribers, id)
	remaining := len(h.subscribers)
	if remaining == 0 && h.state != HubTornDown {
		h.scheduleTeardownLocked()
	}
	h.mu.Unlock()

	sub.close()
	recordSubscriberRemoved(reason != nil)

	if reason != nil {
		log.Warn("streamhub subscriber evicted",
			"session", h.sessionName, "subscriber_id", string(id), "subscriber_count", remaining, "error", reason)
		return
	}
	log.Info("streamhub subscriber detached",
		"session", h.sessionName, "subscriber_id", string(id), "subscriber_count", remaining)
}

// Broadcast fans data out to every attached subscriber via a non-blocking
// send. A subscriber whose outbound queue is observed full is never blocked
// on: the first observation arms a one-shot grace-period timer, independent
// of whether further frames are broadcast, and eviction (Task 1.2.1e) fires
// only if the queue is still full when that timer expires — a subscriber
// that merely had a momentary burst and drained in time is never evicted or
// re-armed for the same stall.
func (h *StreamHub) Broadcast(data []byte) {
	h.mu.Lock()
	subs := make([]*subscriber, 0, len(h.subscribers))
	for _, sub := range h.subscribers {
		subs = append(subs, sub)
	}
	grace := h.slowSubscriberGrace
	h.mu.Unlock()

	for _, sub := range subs {
		h.deliver(sub, data, grace)
	}
}

func (h *StreamHub) deliver(sub *subscriber, data []byte, grace time.Duration) {
	delivered, stalled := sub.trySend(data)
	if delivered && !stalled {
		return
	}
	if !delivered {
		h.tap.Record(TapDrop, DropCauseSubscriberUndelivered, data)
		if sub.hasDropped() {
			h.requestResync()
		}
	}

	if !sub.markSlow(h.clock.Now()) {
		// Already stalled and a timer is pending for it; this frame is
		// simply dropped, same as any frame that finds the queue full.
		return
	}

	progress := sub.sentFrames.Load()
	h.clock.AfterFunc(grace, func() {
		// A replaying writer that sent anything since the stall was seen is slow, not stalled;
		// the next stalled frame re-arms the check.
		if sub.isStillFull() && sub.sentFrames.Load() == progress {
			h.slowSubscriberDropsTotal.Add(1)
			recordSlowSubscriberDrop()
			h.removeSubscriber(sub.id, errSlowSubscriberEvicted)
			return
		}
		sub.clearSlow()
	})
}

const (
	// resyncDebounce lets one repaint cover a burst of drops, and gives the stalled writer a moment
	// to start draining before the repaint queues behind it.
	resyncDebounce = 50 * time.Millisecond
	// resyncMinInterval bounds how often repaint captures run, so a pane that cannot be captured,
	// or a subscriber that keeps losing frames, cannot turn the daemon into a capture loop.
	resyncMinInterval = 250 * time.Millisecond
	// resyncMaxBackoff caps the interval after consecutive failed captures (it doubles from
	// resyncMinInterval per failure), so a dead pane is probed rarely instead of forever at 4/s.
	resyncMaxBackoff = 8 * time.Second
	// resyncWarnInterval rate-limits the capture-failure log line.
	resyncWarnInterval = 5 * time.Second
)

// requestResync schedules one repaint of every subscriber that has lost a frame.
func (h *StreamHub) requestResync() {
	if !h.resyncPending.CompareAndSwap(false, true) {
		return
	}
	delay := resyncDebounce
	if last := h.lastResyncNanos.Load(); last != 0 {
		interval := resyncMinInterval
		for i := h.resyncFailures.Load(); i > 0 && interval < resyncMaxBackoff; i-- {
			interval *= 2
		}
		if wait := min(interval, resyncMaxBackoff) - h.clock.Now().Sub(time.Unix(0, last)); wait > delay {
			delay = wait
		}
	}
	h.clock.AfterFunc(delay, h.runResync)
}

// runResync repaints each subscriber that lost a frame with a fresh full-screen capture. A
// subscriber holds the frames that arrive during the capture and queues them behind its repaint,
// so a busy pane cannot make a repaint stale or lose output.
// Subscribers that lost nothing, or whose writer has not drained since the drop, are not touched.
// A capture that fails or a repaint that cannot be ordered re-flags its subscribers, and frames
// dropped meanwhile re-flag theirs; either way another rate-limited pass follows.
func (h *StreamHub) runResync() {
	h.lastResyncNanos.Store(h.clock.Now().UnixNano())
	defer func() {
		h.resyncPending.Store(false)
		h.mu.Lock()
		again := false
		for _, sub := range h.subscribers {
			again = again || sub.hasDropped()
		}
		h.mu.Unlock()
		if again && h.controller != nil && h.State() != HubTornDown {
			h.requestResync()
		}
	}()

	h.mu.Lock()
	var stale []*subscriber
	for _, sub := range h.subscribers {
		if sub.beginResync() {
			stale = append(stale, sub)
		}
	}
	h.mu.Unlock()
	if len(stale) == 0 {
		return
	}

	var repaint []byte
	if h.controller != nil {
		h.resizeApplyMu.Lock()
		ctx, cancel := context.WithTimeout(context.Background(), captureTimeout)
		repaint, _ = h.captureRepaint(ctx)
		cancel()
		h.resizeApplyMu.Unlock()
	}
	if repaint == nil {
		h.resyncFailures.Add(1)
	} else {
		h.resyncFailures.Store(0)
		log.Warn("streamhub: repainting subscribers after dropped frames", "session", h.sessionName, "subscribers", len(stale))
	}
	for _, sub := range stale {
		sub.finishResync(repaint)
	}
}

// warnRepaintFailed logs a failed repaint capture at most once per resyncWarnInterval.
func (h *StreamHub) warnRepaintFailed(err error) {
	now := h.clock.Now().UnixNano()
	last := h.lastResyncWarnNanos.Load()
	if last != 0 && now-last < int64(resyncWarnInterval) {
		return
	}
	if h.lastResyncWarnNanos.CompareAndSwap(last, now) {
		log.Warn("streamhub: repaint after dropped frames failed", "session", h.sessionName, "error", err)
	}
}

// captureRepaint returns a full-screen repaint: the controller's full-state redraw, else a
// prepared text capture.
func (h *StreamHub) captureRepaint(ctx context.Context) ([]byte, bool) {
	if redraw, ok := h.captureRedrawContext(ctx); ok {
		return redraw, true
	}
	content, err := h.controller.CapturePaneContentRawContext(ctx)
	if err != nil || content == "" {
		h.warnRepaintFailed(err)
		return nil, false
	}
	return []byte(withCursorSync(h.clock, ansiSnapshotPrefix+prepareSnapshotContent(content), h.controller)), true
}

// SlowSubscriberDropsTotal returns the number of times a subscriber has been
// evicted for staying slow past its grace period — incremented exactly once
// per eviction, never once per dropped frame. See the field doc comment on
// StreamHub for scoping notes (Epic 3.2 owns wiring this to a real metrics
// backend).
func (h *StreamHub) SlowSubscriberDropsTotal() int64 {
	return h.slowSubscriberDropsTotal.Load()
}

// cancelPendingTeardownLocked stops any in-flight teardown timer. Callers
// must hold h.mu.
func (h *StreamHub) cancelPendingTeardownLocked() {
	if h.teardownTimer != nil {
		h.teardownTimer.Stop()
		h.teardownTimer = nil
	}
}

// scheduleTeardownLocked transitions the hub to HubDraining and arms a timer
// that calls ForceTeardown after teardownGrace, unless a subscriber
// reattaches first and cancels it (Task 1.2.2a). Callers must hold h.mu.
func (h *StreamHub) scheduleTeardownLocked() {
	h.state = HubDraining
	h.cancelPendingTeardownLocked()
	h.teardownTimer = h.clock.AfterFunc(h.teardownGrace, h.onTeardownGraceExpired)
}

// onTeardownGraceExpired fires on the timer goroutine once teardownGrace has
// elapsed with no reattach. It re-checks state under the lock before tearing
// down, so a reattach that raced the timer (already stopped, but whose
// firing was already in flight) can't cause a spurious teardown of an active
// hub (Task 1.2.2c: single teardown path, no duplicate logic).
func (h *StreamHub) onTeardownGraceExpired() {
	h.mu.Lock()
	stillDraining := h.state == HubDraining && len(h.subscribers) == 0
	h.mu.Unlock()
	if !stillDraining {
		return
	}
	_ = h.forceTeardown(TeardownLastSubscriber)
}

// ForceTeardown tears the hub down unconditionally: every remaining
// subscriber is closed, SessionController.StopControlMode() is invoked
// exactly once, and only then does the hub transition to HubTornDown —
// callers polling State() must never observe HubTornDown before
// StopControlMode has actually returned (see
// TestStreamHub_should_NotReportHubTornDown_While_StopControlModeInFlight).
// It is the single teardown code path reached both by grace-period expiry
// (onTeardownGraceExpired) and an external trigger, e.g. Story 3.1.2's
// flag-flip-to-legacy case. Safe to call concurrently or more than once:
// teardownInFlight, not h.state, rejects a second caller, since h.state
// can't serve as that guard until the transition completes.
func (h *StreamHub) ForceTeardown() error { return h.forceTeardown(TeardownForced) }

func (h *StreamHub) forceTeardown(reason TeardownReason) error {
	h.mu.Lock()
	if h.state == HubTornDown || h.teardownInFlight {
		h.mu.Unlock()
		return nil
	}
	h.teardownInFlight = true
	h.reactivatedDuringTeardown = false
	h.cancelPendingTeardownLocked()
	subs := make([]*subscriber, 0, len(h.subscribers))
	for _, sub := range h.subscribers {
		subs = append(subs, sub)
	}
	subscriberCountAtTeardown := len(h.subscribers)
	h.subscribers = make(map[SubscriberID]*subscriber)
	// HubDraining, not left stale at whatever h.state was before this call
	// (e.g. HubActive) — every real subscriber is already committed to
	// closing at this point, so leaving HubActive's "at least one
	// subscriber is attached" invariant (types.go) visibly false for the
	// entire StopControlMode call below would be its own bug.
	h.state = HubDraining
	wasCounted := h.counted
	h.counted = false
	h.mu.Unlock()

	if wasCounted {
		decActiveHubs()
	}
	recordHubTeardown(reason)
	h.closeQoS()

	for _, sub := range subs {
		sub.close()
		recordSubscriberRemoved(false)
	}

	var stopErr error
	if h.controller != nil {
		stopErr = h.controller.StopControlMode()
	}

	// Only claim HubTornDown if nothing reattached-then-detached while
	// StopControlMode was running. len(h.subscribers)==0 alone can't tell
	// "genuinely idle throughout" apart from "attached and detached again
	// mid-teardown" (removeSubscriber re-arms a fresh HubDraining +
	// teardownTimer for that second detach, via scheduleTeardownLocked) —
	// reactivatedDuringTeardown is the explicit signal that distinguishes
	// them, so a legitimate re-armed grace period isn't silently clobbered
	// back to HubTornDown.
	h.mu.Lock()
	h.teardownInFlight = false
	reactivated := h.reactivatedDuringTeardown
	h.reactivatedDuringTeardown = false
	if !reactivated && len(h.subscribers) == 0 {
		h.state = HubTornDown
	}
	h.mu.Unlock()

	if stopErr != nil {
		log.Warn("streamhub force teardown: StopControlMode failed",
			"session", h.sessionName, "subscriber_count", subscriberCountAtTeardown, "error", stopErr)
		return stopErr
	}
	log.Info("streamhub torn down", "session", h.sessionName, "subscriber_count", subscriberCountAtTeardown)
	return nil
}

// streamEndedSentinel is broadcast to every subscriber when the hub's
// SessionController surfaces an error it cannot recover from inline (a
// SetWindowSize/ResizePTY/CapturePaneContent failure) — the same signal
// class as HubCrashed/TmuxProcessDied (research/architecture.md's
// EventStorming table), so a subscriber can tell "the stream ended for a
// real reason" apart from a mere disconnect.
var streamEndedSentinel = []byte("\x00STREAM_ENDED\x00")

// OnRawOutput is StreamHub's gate for raw tmux output once a caller (the
// production wiring that connects a StreamHub to its tmux session, outside
// Epic 1.3's scope) drives it with SessionController.SubscribeControlModeUpdates
// frames. It always counts the arrival toward quiescence via the resizing
// flag's readers, but suppresses broadcasting the frame itself while a
// resize is in progress (Task 1.3.2d) — mirroring
// server/services/connectrpc_websocket.go's existing resizeSettling-gated
// forwarding loop, which also drops rather than replays suppressed frames,
// relying on the post-quiescence capture-pane snapshot (applyNegotiatedSize)
// to bring every subscriber back in sync instead. Frames that pass the
// resize gate are fed into the hub's single BatchWindow (Epic 2.1) rather
// than broadcast directly, so N attached subscribers share one
// accumulation/coalesce pass per burst instead of each running their own.
func (h *StreamHub) OnRawOutput(data []byte) {
	h.resizeMu.Lock()
	suppress := h.suppressOutput
	h.resizeMu.Unlock()
	if suppress {
		h.noteSuppressedOutput()
		h.tap.Record(TapDrop, DropCauseResizeSettling, data)
		return
	}
	h.tap.Record(TapOutput, "", data)
	h.batchWindow.Add(data)
}

// TryFlush flushes the hub's BatchWindow immediately if anything is pending,
// with FlushOpportunistic as the reason. This is the hub-level hook a raw
// output feed (pumpControlModeOutputIntoHub) calls once it has drained every
// frame immediately available on its subscription channel — mirroring the
// `default: break coalesce` point in
// server/services/connectrpc_websocket.go's legacy per-connection coalesce
// loop, so a hub-owned burst is not forced to always pay MaxBatchWindow's
// full ceiling latency when the feed momentarily has nothing left to drain.
// A no-op if nothing is buffered (e.g. a resize is in progress and
// OnRawOutput has been suppressing every frame).
func (h *StreamHub) TryFlush() {
	if h.backgrounded() {
		return // the stretched ceiling flushes it; an idle pane must not race the typist's echo
	}
	h.batchWindow.TryFlush()
}

// applyNegotiatedSize is the hub's single call site for
// SessionController.SetWindowSize (Task 1.3.2c) — the only place any
// negotiated resize is actually applied to the underlying tmux session,
// regardless of how many subscriber votes triggered the change. It runs the
// full resize -> quiescence-wait -> capture -> broadcast pipeline exactly
// once per call: raw output arriving mid-pipeline is suppressed via the
// resizing flag (OnRawOutput, Task 1.3.2d), and once quiescence is reached
// the hub captures the pane exactly once and broadcasts the result to every
// attached subscriber (Task 1.3.2e), not just the one whose vote triggered
// the resize.
func (h *StreamHub) applyNegotiatedSize(ctx context.Context, size TerminalSize) {
	if h.controller == nil {
		return
	}

	// One shared, decreasing deadline for both controller calls below,
	// derived from the resize caller's ctx rather than two independently
	// manufactured timeouts — an early upstream disconnect (ctx canceled)
	// stops this pipeline immediately instead of waiting out a fixed
	// ceiling neither call could otherwise be told about.
	callerCtx := ctx
	budget := h.resizeBudget.current()
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	// published is true once a snapshot reached the subscribers; reachedCapture is true once the
	// pipeline got as far as capturing. Both feed the settle decision in the defer below.
	var published, reachedCapture bool
	started := h.clock.Now()
	h.settle.droppedSinceCapture.Store(false)

	h.resizeMu.Lock()
	h.resizing, h.suppressOutput = true, true
	h.resizeMu.Unlock()
	h.tap.RecordResize(size)
	defer func() {
		h.resizeMu.Lock()
		h.resizing, h.suppressOutput = false, false
		h.resizeGeneration++
		h.resizeMu.Unlock()
		h.finishResize(ctx, callerCtx, budget, h.clock.Now().Sub(started), published, reachedCapture)
	}()

	// resize.WithForcedRedraw nudges to (cols-1, rows) before the real size —
	// see its doc comment for why: tmux's resize-window is a no-op (no
	// SIGWINCH) when the pane is already at the requested size, which is
	// exactly what happens on the first reconnect after a service restart
	// with --tmux-keep-server, leaving the pane blank until enough
	// keystrokes force a repaint. This is the same helper
	// server/services/connectrpc_websocket.go's streamViaControlMode and
	// streamShellViaControlMode use, consolidated so every tmux-resizing
	// call site gets the fix instead of hand-rolling it separately.
	resizeErr := resize.WithForcedRedraw(func(cols, rows int) error {
		if err := callerCtx.Err(); err != nil {
			return err // the caller is gone: do not start another pane resize on its behalf
		}
		return h.controller.SetWindowSizeContext(ctx, cols, rows)
	}, size.cols, size.rows)
	if h.paneResized != nil {
		h.paneResized()
	}
	if err := resizeErr; err != nil {
		if errors.Is(err, ErrSessionNotStarted) {
			log.Info("streamhub: session not started yet, skipping this resize (will retry on the next negotiated size)", "session", h.sessionName)
			return
		}
		ownBudgetExpired := errors.Is(err, context.DeadlineExceeded) && callerCtx.Err() == nil
		if !ownBudgetExpired && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			log.Info("streamhub: resize caller disconnected or timed out, skipping this resize (will retry on the next negotiated size)", "session", h.sessionName, "error", err)
			return
		}
		if !ownBudgetExpired {
			log.Error("streamhub: SetWindowSize failed", "session", h.sessionName, "cols", size.cols, "rows", size.rows, "error", err)
			h.handleControllerError(err)
			return
		}
		// Output was suppressed for the whole attempt; fall through to capture whatever size the
		// pane has now so subscribers are not left on the pre-resize screen.
		log.Warn("streamhub: SetWindowSize exceeded its budget, capturing the pane as it is", "session", h.sessionName, "error", err)
	} else {
		subID, updates := h.controller.SubscribeControlModeUpdates()
		waitForQuiescence(h.clock, updates, h.quiescenceTimeout, h.quiescenceQuietPeriod, h.sessionName)
		h.controller.UnsubscribeControlModeUpdates(subID)
	}

	if h.allAwaitingFirstPaint() {
		// Everyone attached is waiting for a FirstPaint that supersedes this snapshot.
		return
	}

	reachedCapture = true
	h.settle.droppedSinceCapture.Store(false) // frames dropped before this point are in the capture
	if h.resyncInStream(ctx) {
		// The splice carries every frame after its capture, so nothing is stale.
		h.settle.droppedSinceCapture.Store(false)
		published = true
		return
	}
	if redraw, ok := h.captureRedrawContext(ctx); ok {
		h.publishSnapshot(redraw)
		published = true
		return
	}

	content, err := h.controller.CapturePaneContentRawContext(ctx)
	if errors.Is(err, context.DeadlineExceeded) && callerCtx.Err() == nil {
		// Our own budget ran out while the caller is still connected. Dropping the
		// capture would leave subscribers on the pre-resize screen (output was
		// suppressed during the resize and nothing re-arms a capture), so retry once.
		retryCtx, retryCancel := context.WithTimeout(callerCtx, h.resizeBudget.retry())
		content, err = h.controller.CapturePaneContentRawContext(retryCtx)
		retryCancel()
	}
	if err != nil {
		if errors.Is(err, ErrSessionNotStarted) {
			log.Info("streamhub: session not started yet, skipping this resize's capture (will retry on the next negotiated size)", "session", h.sessionName)
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			log.Info("streamhub: resize capture skipped (caller gone or budget spent)", "session", h.sessionName, "error", err)
			return
		}
		log.Error("streamhub: CapturePaneContentRaw failed after resize", "session", h.sessionName, "error", err)
		h.handleControllerError(err)
		return
	}

	// Raw capture-pane output must go through the same
	// erase+home/CRLF-normalize/cursor-sync pipeline as any other
	// full-screen snapshot (snapshot_prepare.go) before subscribers ever
	// see it — sending it unprepared, as this used to, staircased every
	// resize's new content diagonally across whatever the client was
	// already displaying (2026-08-25 reflow bug).
	h.publishCaptured(content)
	published = true
}

// finishResize runs when a resize stops suppressing output. It feeds the measured apply time to
// the adaptive budget (a resize that hit the budget reports the budget, a lower bound) and arms
// the repaint capture when subscribers may be stale: output was dropped after the snapshot was
// taken, or the snapshot never arrived.
func (h *StreamHub) finishResize(ctx, callerCtx context.Context, budget, took time.Duration, published, reachedCapture bool) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && callerCtx.Err() == nil {
		took = budget
	}
	h.resizeBudget.observe(took)
	if h.settle.droppedSinceCapture.Load() || (reachedCapture && !published) {
		h.armSettleFresh()
	}
}

// resyncInStream finishes a resize for a controller whose output is numbered: the capture is
// spliced into the raw-output stream as a redraw plus everything after it, so output that arrives
// between the capture and the end of this call is delivered once, in order, instead of dropped.
// Suppression ends first because the spliced frame travels the same OnRawOutput path. It reports
// false, having changed nothing, when the controller cannot (the caller takes the capture path).
func (h *StreamHub) resyncInStream(ctx context.Context) bool {
	r, ok := h.controller.(InStreamResyncer)
	if !ok || !r.SupportsInStreamResync() {
		return false
	}
	h.resizeMu.Lock()
	h.suppressOutput = false
	h.resizeMu.Unlock()
	if err := r.ResyncInStream(ctx); err != nil {
		log.Info("streamhub: in-stream resync unavailable, falling back to a capture",
			"session", h.sessionName, "error", err)
		h.resizeMu.Lock()
		h.suppressOutput = true // the capture fallback assumes output is dropped until it returns
		h.resizeMu.Unlock()
		return false
	}
	return true
}

// publishSnapshot sends prepared to every subscriber ahead of any queued raw output. It does not
// touch the text-snapshot cache.
func (h *StreamHub) publishSnapshot(prepared []byte) {
	// Bytes still waiting in the batch predate this snapshot and are already in it.
	h.batchWindow.Discard()
	// The post-resize CatchUpSnapshot bypasses the BatchWindow entirely
	// (Story 2.1.2, research/pitfalls.md §2c/§2d): it must never wait behind
	// whatever raw output happens to be mid-accumulation, since it is itself
	// the authoritative resync point every subscriber is waiting on.
	h.tap.Record(TapSnapshot, "", prepared)
	h.batchWindow.Bypass(prepared)
}

// handleControllerError is reached when SetWindowSize or CapturePaneContent
// errors while the hub is otherwise alive (Task 1.3.2g): every attached
// subscriber receives the same stream-ended sentinel used for
// HubCrashed/TmuxProcessDied, and the hub tears itself down so no pending
// ResizeVote/NegotiatedSize is left referencing a controller that can no
// longer act on it. Epic 1.3 does not implement session *restart* — that
// machinery (recreating a SessionController, re-attaching subscribers to a
// fresh instance) belongs to Epic 1.4's failure-mode suite and HubRegistry
// work. Until it lands, "attempt a restart, or clean teardown if restart is
// not possible" (Story 1.3.2's AC) always resolves to the teardown branch,
// which is the correct behavior today, not a partial implementation left
// unfinished.
func (h *StreamHub) handleControllerError(err error) {
	log.Error("streamhub: SessionController call failed, ending stream",
		"session", h.sessionName, "error", err)
	// The stream-ended sentinel is the same class of urgent control signal as
	// ResizeQuiescence/CatchUpSnapshot (Story 2.1.2): it must reach every
	// subscriber immediately, not wait behind a pending batch that a
	// now-dead controller will never help flush cleanly anyway.
	h.batchWindow.Bypass(streamEndedSentinel)
	_ = h.forceTeardown(TeardownControllerError)
}
