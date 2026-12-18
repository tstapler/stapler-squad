package wsconn

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/streamhubrollout"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/streamhub"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

// prewarmTimeout bounds one prewarm: a resize that hangs must not hold a stream or the hub's resize lock.
const prewarmTimeout = 3 * time.Second

// discardTransport is the prewarm subscriber's sink; a ManualFirstPaint subscriber is never sent anything
// before its FirstPaint, which a prewarm never runs.
type discardTransport struct{}

func (discardTransport) Send([]byte) error { return nil }
func (discardTransport) Close() error      { return nil }

// errPrewarmSkipped ends a prewarm stream with an error so the client does not count it as warmed.
var errPrewarmSkipped = errors.New("prewarm skipped")

// prewarmEnabled reads review_queue_prefetch server-side: the prewarm path is reachable by any client,
// so the flag cannot be a web-only switch. A handler without a registry fails closed.
func (h *ConnectRPCWebSocketHandler) prewarmEnabled() bool {
	return h.flags != nil && h.flags.Enabled(config.LoadConfig(), featureflags.ReviewQueuePrefetchFlagName)
}

// prewarmTerminal pays a live session's first-attach resize (the hub's resize and quiet-period wait,
// ~200 ms) before anyone is looking at it, so the operator's real attach finds the size negotiated.
// It never restores, starts or resumes a session, stamps no last-viewed time and sends no output.
// It returns nil only when the hub holds the requested size afterwards; every other outcome is
// errPrewarmSkipped. ctx ends the work early (client gone); a real attach to the session cancels it too.
func (h *ConnectRPCWebSocketHandler) prewarmTerminal(ctx context.Context, inst *instance.Instance, req *sessionv1.CurrentPaneRequest) error {
	if !h.prewarmEnabled() {
		return errPrewarmSkipped
	}
	cols, rows, ok := handshakeSize(req)
	if !ok {
		return errPrewarmSkipped
	}
	size, err := streamhub.NewTerminalSize(cols, rows)
	if err != nil {
		return errPrewarmSkipped
	}
	ctx, cancel := context.WithTimeout(ctx, prewarmTimeout) // from here on, so a slow probe or start cannot outlive the budget
	defer cancel()
	// Before the liveness probe, which costs a backend round trip, so the cap bounds that too.
	select {
	case prewarmSlots <- struct{}{}:
		defer func() { <-prewarmSlots }()
	default:
		return errPrewarmSkipped // already warming the most we allow; the client retries on its next pass
	}
	// Before the liveness check: once held, the hibernation sweeper skips the session, so it cannot be
	// hibernated mid-warm. Releasing the hold does not reset the idle clock (a warm is not activity).
	releaseHold, err := inst.AcquireHibernationHold()
	if err != nil {
		return errPrewarmSkipped // already being hibernated
	}
	defer releaseHold()
	snap := inst.Snapshot()
	if !alreadyLive(inst) || !hubPathFor(inst) || ctx.Err() != nil {
		return errPrewarmSkipped
	}
	// A read-only attach casts no resize vote, so there is nothing to warm.
	writer, _ := h.writerDecision(inst)
	if writer == nil {
		return errPrewarmSkipped
	}
	tmuxName := streamhubrollout.StreamHubSessionKey(snap.TmuxNameTitle(), snap.TmuxPrefix)
	if !registerPrewarm(tmuxName, cancel) {
		return errPrewarmSkipped
	}
	defer unregisterPrewarm(tmuxName)

	if err := inst.Terminal().StartControlMode(); err != nil || ctx.Err() != nil {
		if err == nil {
			_ = inst.Terminal().StopControlMode()
		}
		return errPrewarmSkipped
	}
	defer func() { _ = inst.Terminal().StopControlMode() }()

	hub, err := HubRegistry.GetOrCreate(tmuxName, streamhub.TapName(snap.Title), newInstanceHubController(inst))
	if err != nil {
		return errPrewarmSkipped // ownership resolved to the legacy path: nothing to warm
	}
	if hub.SubscriberCount() > 0 {
		return errPrewarmSkipped // a live viewer's pane must not be shrunk by a throwaway vote
	}
	if hub.NegotiatedSize() == size {
		return nil
	}
	start := time.Now()
	if !sizeHubAhead(ctx, hub, size, writer) {
		return errPrewarmSkipped // a viewer attached after the check above
	}
	if ctx.Err() != nil {
		return errPrewarmSkipped // SizeIdleHub already forgot the size, so the next attach redoes the resize
	}
	log.Info("[prewarm] hub sized ahead of attach", "session", snap.Title, "cols", cols, "rows", rows, "took_ms", time.Since(start).Milliseconds())
	return nil
}

// inflightPrewarms maps a hub's tmux name to the cancel of its running prewarm: one per session, and a
// real attach cancels it so a prewarm never delays the attach it exists to speed up.
var inflightPrewarms sync.Map

// recentAttaches maps a hub's tmux name to when a real attach last started, so a prewarm that registers
// just after it (while the attach is still in its setup, before it subscribes) backs off instead of racing it.
var recentAttaches sync.Map

const attachBackoff = 5 * time.Second

// afterPrewarmClaim is a test seam: it runs between claiming the slot and the final back-off re-check.
var afterPrewarmClaim func(tmuxName string)

func registerPrewarm(tmuxName string, cancel context.CancelFunc) bool {
	if at, ok := recentAttaches.Load(tmuxName); ok {
		if time.Since(at.(time.Time)) < attachBackoff {
			return false
		}
		recentAttaches.CompareAndDelete(tmuxName, at) // not Delete: a fresh attach stamp must survive
	}
	if _, loaded := inflightPrewarms.LoadOrStore(tmuxName, cancel); loaded {
		return false
	}
	if afterPrewarmClaim != nil {
		afterPrewarmClaim(tmuxName)
	}
	// A real attach may have stamped recentAttaches and found no prewarm to cancel between the
	// check above and the store; re-check so that prewarm does not run on, uncancelled.
	if at, ok := recentAttaches.Load(tmuxName); ok && time.Since(at.(time.Time)) < attachBackoff {
		inflightPrewarms.Delete(tmuxName)
		return false
	}
	return true
}

func unregisterPrewarm(tmuxName string) { inflightPrewarms.Delete(tmuxName) }

// cancelPrewarm is called by a real attach before it attaches: it stops the session's running prewarm
// and keeps a later one from starting for attachBackoff.
func cancelPrewarm(tmuxName string) {
	recentAttaches.Store(tmuxName, time.Now())
	if cancel, ok := inflightPrewarms.Load(tmuxName); ok {
		cancel.(context.CancelFunc)()
	}
}

// watchClientGone returns a context that ends when the stream's client disconnects, and a stop func that
// releases the watcher. The prewarm client sends one message and then only listens, so a read error is a disconnect.
func watchClientGone(stream *connectWebSocketStream) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := stream.conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()
	return ctx, func() {
		_ = stream.conn.SetReadDeadline(time.Now()) // unblocks the reader
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		cancel()
	}
}

// servePrewarm runs a prewarm stream; the stream sends no output.
func (h *ConnectRPCWebSocketHandler) servePrewarm(stream *connectWebSocketStream, inst *instance.Instance, req *sessionv1.CurrentPaneRequest) error {
	ctx, stop := watchClientGone(stream)
	defer stop()
	return h.prewarmTerminal(ctx, inst, req)
}

// prewarmSlots bounds concurrent prewarms process-wide; they bypass the attach limiter.
var prewarmSlots = make(chan struct{}, 2)

// sizeHubAhead sizes an idle hub via hub.SizeIdleHub; the hub keeps the result. It reports false
// when it voted nothing (read-only caller, or a viewer is attached).
func sizeHubAhead(ctx context.Context, hub *streamhub.StreamHub, size streamhub.TerminalSize, writer access.TerminalWriter) bool {
	if writer == nil {
		return false // only a writable attach may resize the pane
	}
	return hub.SizeIdleHub(ctx, size, discardTransport{})
}

// alreadyLive reports whether inst is running now, so warming it needs no restore, start or resume.
func alreadyLive(inst *instance.Instance) bool {
	return !inst.IsHibernated() && inst.Started() && inst.Terminal().IsBackendProcessAlive()
}

// hubOwned resolves (once per session, sticky) whether inst's streams run on the stream hub.
func hubOwned(inst *instance.Instance) bool {
	return streamhub.AcquireOwnershipLock(streamhubrollout.TmuxSessionNameForStreamPath(inst)).Resolve(useStreamHub()) == streamhub.PathHubOwned
}

// hubPathFor reports whether a main-terminal attach for inst would be served by the stream hub.
func hubPathFor(inst *instance.Instance) bool {
	snap := inst.Snapshot()
	return controlModeStreamingFor(os.Getenv("STAPLER_SQUAD_USE_CONTROL_MODE"), snap.IsManaged, snap.Backend) && hubOwned(inst)
}
