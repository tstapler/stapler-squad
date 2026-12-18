package wsconn

import (
	"context"
	"os"
	"time"

	"github.com/tstapler/stapler-squad/log"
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

// prewarmTerminal pays a live session's first-attach resize (the hub's resize and quiet-period wait,
// ~200 ms) before anyone is looking at it, so the operator's real attach finds the size negotiated.
// It never restores, starts or resumes a session, stamps no last-viewed time and sends no output: a
// session that is not already live on the hub path is skipped silently. The hub keeps its negotiated
// size after the last subscriber leaves, so a later attach at the same size skips the resize entirely.
func (h *ConnectRPCWebSocketHandler) prewarmTerminal(inst *instance.Instance, req *sessionv1.CurrentPaneRequest) error {
	cols, rows, ok := handshakeSize(req)
	if !ok {
		return nil
	}
	size, err := streamhub.NewTerminalSize(cols, rows)
	if err != nil {
		return nil
	}
	snap := inst.Snapshot()
	if !alreadyLive(inst) || !hubPathFor(inst) {
		return nil
	}
	// A read-only attach casts no resize vote, so there is nothing to warm.
	if writer, _ := h.writerDecision(inst); writer == nil {
		return nil
	}
	select {
	case prewarmSlots <- struct{}{}:
		defer func() { <-prewarmSlots }()
	default:
		return nil // already warming the most we allow; the client retries on its next pass
	}
	if err := inst.Terminal().StartControlMode(); err != nil {
		return nil
	}
	defer func() { _ = inst.Terminal().StopControlMode() }()

	tmuxName := streamhubrollout.StreamHubSessionKey(snap.TmuxNameTitle(), snap.TmuxPrefix)
	hub, err := HubRegistry.GetOrCreate(tmuxName, streamhub.TapName(snap.Title), newInstanceHubController(inst))
	if err != nil {
		return nil // ownership resolved to the legacy path: nothing to warm
	}
	if hubNeedsNoWarm(hub, size) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), prewarmTimeout)
	defer cancel()
	start := time.Now()
	sizeHubAhead(ctx, hub, size)
	log.Info("[prewarm] hub sized ahead of attach", "session", snap.Title, "cols", cols, "rows", rows, "took_ms", time.Since(start).Milliseconds())
	return nil
}

// hubNeedsNoWarm: a live viewer's pane must not be shrunk by a throwaway vote (detach does not
// renegotiate), and an already-negotiated size has nothing left to pay.
func hubNeedsNoWarm(hub *streamhub.StreamHub, size streamhub.TerminalSize) bool {
	return hub.SubscriberCount() > 0 || hub.NegotiatedSize() == size
}

// prewarmSlots bounds concurrent prewarms process-wide; they bypass the attach limiter.
var prewarmSlots = make(chan struct{}, 2)

// sizeHubAhead votes size as a throwaway resize-capable subscriber and leaves; the hub keeps the result.
func sizeHubAhead(ctx context.Context, hub *streamhub.StreamHub, size streamhub.TerminalSize) {
	id := hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	defer hub.DetachSubscriber(id)
	hub.RequestResize(ctx, id, size)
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
