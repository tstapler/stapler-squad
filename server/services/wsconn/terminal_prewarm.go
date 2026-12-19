package wsconn

import (
	"context"
	"errors"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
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
// It starts a refcounted control-mode client for the warm only, undone by the deferred StopControlMode.
// It returns nil only when the hub holds the requested size afterwards; every other outcome is
// errPrewarmSkipped. ctx ends the work early (client gone); a real attach to the session cancels it too.
func (h *ConnectRPCWebSocketHandler) prewarmTerminal(ctx context.Context, inst *instance.Instance, req *sessionv1.CurrentPaneRequest) error {
	skip := func(reason string) error {
		log.Debug("[prewarm] skipped", "session", inst.GetTitle(), "reason", reason)
		return errPrewarmSkipped
	}
	if !h.prewarmEnabled() {
		return skip("flag off")
	}
	size, ok := parsePrewarmSize(req)
	if !ok {
		return skip("no usable size")
	}
	ctx, cancel := context.WithTimeout(ctx, prewarmTimeout) // from here on, so a slow probe or start cannot outlive the budget
	defer cancel()
	lease, reason := h.acquirePrewarm(ctx, cancel, inst)
	if reason != "" {
		return skip(reason)
	}
	defer lease.release()

	if err := inst.Terminal().StartControlMode(); err != nil || ctx.Err() != nil {
		if err == nil {
			_ = inst.Terminal().StopControlMode()
		}
		return skip("control mode did not start")
	}
	defer func() { _ = inst.Terminal().StopControlMode() }()

	snap := inst.Snapshot()
	hub, err := HubRegistry.GetOrCreate(lease.tmuxName, streamhub.TapName(snap.Title), newInstanceHubController(inst))
	if err != nil {
		return skip("hub ownership is the legacy path") // nothing to warm
	}
	if hub.SubscriberCount() > 0 {
		return skip("hub has a viewer") // a live viewer's pane must not be shrunk by a throwaway vote
	}
	if hub.NegotiatedSize() == size {
		return nil
	}
	start := time.Now()
	if !sizeHubAhead(ctx, hub, size) {
		return skip("a viewer attached during the warm")
	}
	if ctx.Err() != nil {
		return skip("cancelled mid-resize") // SizeIdleHub already forgot the size, so the next attach redoes the resize
	}
	log.Info("[prewarm] hub sized ahead of attach", "session", snap.Title, "cols", size.Cols(), "rows", size.Rows(), "took_ms", time.Since(start).Milliseconds())
	return nil
}

// parsePrewarmSize reads the handshake's target size; ok is false when it is absent or not a valid size.
func parsePrewarmSize(req *sessionv1.CurrentPaneRequest) (streamhub.TerminalSize, bool) {
	cols, rows, ok := handshakeSize(req)
	if !ok {
		return streamhub.TerminalSize{}, false
	}
	size, err := streamhub.NewTerminalSize(cols, rows)
	return size, err == nil
}

// prewarmLease is what a prewarm holds while it runs; release undoes everything acquirePrewarm took.
type prewarmLease struct {
	release  func()
	tmuxName string
}

// acquirePrewarm takes, in order, a process-wide slot, the hibernation hold and the per-session claim,
// checking liveness, hub ownership and write access between them. A non-empty reason means the prewarm
// must be skipped and nothing is held. cancel is what a real attach calls to stop this prewarm.
func (h *ConnectRPCWebSocketHandler) acquirePrewarm(ctx context.Context, cancel context.CancelFunc, inst *instance.Instance) (prewarmLease, string) {
	var undo []func()
	release := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}
	fail := func(reason string) (prewarmLease, string) {
		release()
		return prewarmLease{}, reason
	}
	// Before the liveness probe, which costs a backend round trip, so the cap bounds that too.
	releaseSlot, ok := h.prewarms.TryAcquireSlot()
	if !ok {
		return fail("all prewarm slots taken") // the client retries on its next pass
	}
	undo = append(undo, releaseSlot)
	// Before the liveness check: once held, the hibernation sweeper skips the session, so it cannot be
	// hibernated mid-warm. Releasing the hold does not reset the idle clock (a warm is not activity).
	releaseHold, err := inst.AcquireHibernationHold()
	if err != nil {
		return fail("session is being hibernated")
	}
	undo = append(undo, releaseHold)
	if !alreadyLive(inst) {
		return fail("session is not live")
	}
	if !hubPathFor(inst) {
		return fail("session is not hub-owned")
	}
	if ctx.Err() != nil {
		return fail("cancelled")
	}
	// A read-only attach casts no resize vote, so there is nothing to warm.
	if writer, _ := h.writerDecision(inst); writer == nil {
		return fail("read-only session")
	}
	snap := inst.Snapshot()
	tmuxName := streamhubrollout.StreamHubSessionKey(snap.TmuxNameTitle(), snap.TmuxPrefix)
	releaseClaim, ok := h.prewarms.Register(tmuxName, cancel)
	if !ok {
		return fail("prewarm already running or a real attach just started")
	}
	undo = append(undo, releaseClaim)
	return prewarmLease{release: release, tmuxName: tmuxName}, ""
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

// sizeHubAhead sizes an idle hub via hub.SizeIdleHub; the hub keeps the result. It reports false
// when it voted nothing because a viewer is attached. The caller has already refused read-only attaches.
func sizeHubAhead(ctx context.Context, hub *streamhub.StreamHub, size streamhub.TerminalSize) bool {
	return hub.SizeIdleHub(ctx, size, discardTransport{})
}

// alreadyLive reports whether inst is running now, so warming it needs no restore, start or resume.
func alreadyLive(inst *instance.Instance) bool {
	return !inst.IsHibernated() && inst.Started() && inst.Terminal().IsBackendProcessAlive()
}
