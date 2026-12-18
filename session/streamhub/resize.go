package streamhub

import (
	"context"
	"sync"

	"github.com/tstapler/stapler-squad/log"
)

// ResizeVote is a {SubscriberID, TerminalSize} tuple submitted by a
// capability-eligible Subscriber toward the hub's NegotiatedSize (Task
// 1.3.1b).
type ResizeVote struct {
	SubscriberID SubscriberID
	Size         TerminalSize
}

// NegotiatedSize returns the hub's current resolved TerminalSize: the
// component-wise minimum across every CanResize subscriber that has ever
// called RequestResize (ADR-002's smallest-common-size model). It is the
// zero TerminalSize until the first accepted vote.
func (h *StreamHub) NegotiatedSize() TerminalSize {
	h.resizeMu.Lock()
	defer h.resizeMu.Unlock()
	return h.negotiatedSize
}

// ForgetNegotiatedSizeIfIdle clears the negotiated size of a hub nobody is attached to, so the next
// attach renegotiates and resizes again. It is for a resize that was cut short (its caller went away),
// which leaves the size recorded but the pane possibly not at it. A hub with subscribers is untouched.
func (h *StreamHub) ForgetNegotiatedSizeIfIdle() {
	h.resizeApplyMu.Lock()
	defer h.resizeApplyMu.Unlock()
	if h.SubscriberCount() > 0 {
		return
	}
	h.resizeMu.Lock()
	h.negotiatedSize = TerminalSize{}
	h.resizeMu.Unlock()
}

// SizeIdleHub votes size as a throwaway resize-capable subscriber on a hub nobody is viewing and leaves,
// so the hub keeps the negotiated size for the next real attach. The idle check, the vote and the leave all
// happen under resizeApplyMu: a viewer that attaches meanwhile cannot vote until the throwaway is gone,
// so its size is never min-ed against ours and the pane is never left smaller than it asked for.
// It reports false, voting nothing, when another subscriber is already attached.
func (h *StreamHub) SizeIdleHub(ctx context.Context, size TerminalSize, transport Transport) bool {
	id := h.AttachSubscriber(transport, SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	h.resizeApplyMu.Lock()
	defer h.resizeApplyMu.Unlock()
	defer h.DetachSubscriber(id) // runs before the unlock: the leave is inside the critical section
	if h.SubscriberCount() != 1 {
		return false
	}
	h.mu.Lock()
	sub, ok := h.subscribers[id]
	h.mu.Unlock()
	if !ok {
		return false // evicted (first-paint timeout) before we got the lock
	}
	sub.recordResizeVote(size)
	h.renegotiateLocked(ctx)
	return true
}

// ResizeActivity returns the hub's current resize bookkeeping: resizing
// reports whether applyNegotiatedSize is running right now, and generation
// is a monotonically increasing counter incremented once per completed
// applyNegotiatedSize call (success or failure). Callers with their own
// independent pane-capture window that must not race a resize (Fix 5 --
// session.Instance.ForwardScroll's captureViaRedrawQuiescence) sample this
// before and after their capture: a changed generation, or resizing true at
// either end, means a resize may have reflowed the pane mid-capture, and the
// capture's result cannot be trusted.
func (h *StreamHub) ResizeActivity() (generation uint64, resizing bool) {
	h.resizeMu.Lock()
	defer h.resizeMu.Unlock()
	return h.resizeGeneration, h.resizing
}

// RequestResize records subscriber id's vote for size and re-runs
// negotiation, but only if that subscriber was attached with
// SubscriberCapability.CanResize == true (Task 1.3.1c) — a read-only sink's
// vote is rejected and logged, never applied. Requesting resize for an
// unknown SubscriberID is a no-op.
//
// ctx should be scoped to the calling connection's lifetime (canceled when
// that caller disconnects), not a fixed background timeout — it becomes the
// deadline applyNegotiatedSize bounds its SetWindowSize/CapturePaneContentRaw
// calls with, so an early disconnect stops those calls instead of always
// waiting out a fixed ceiling.
func (h *StreamHub) RequestResize(ctx context.Context, id SubscriberID, size TerminalSize) {
	h.RequestResizeNotify(ctx, id, size, nil)
}

// RequestResizeNotify is RequestResize that also calls paneResized exactly once: right after the
// pane has been resized (before the repaint capture, which can take seconds), or when the call
// returns without resizing (unchanged size, rejected vote, unknown subscriber). A caller that
// must order input after the resize waits for this, not for the capture. paneResized runs on the
// resizing goroutine and must not block. nil is allowed.
func (h *StreamHub) RequestResizeNotify(ctx context.Context, id SubscriberID, size TerminalSize, paneResized func()) {
	signal := sync.OnceFunc(func() {
		if paneResized != nil {
			paneResized()
		}
	})
	defer signal()
	h.mu.Lock()
	sub, ok := h.subscribers[id]
	h.mu.Unlock()
	if !ok {
		return
	}
	if !sub.currentCapability().CanResize {
		log.Info("streamhub resize vote rejected: subscriber cannot resize",
			"session", h.sessionName, "subscriber_id", string(id))
		return
	}

	// resizeApplyMu is held across the entire negotiate-then-apply
	// sequence below (vote recording through applyNegotiatedSize's
	// return), not just the negotiatedSize read/write — otherwise two
	// concurrent callers can each observe changed == true and both invoke
	// applyNegotiatedSize at once. See resizeApplyMu's doc comment in
	// hub.go for the full race this closes.
	h.resizeApplyMu.Lock()
	defer h.resizeApplyMu.Unlock()
	h.paneResized = signal // guarded by resizeApplyMu, which applyNegotiatedSize runs under
	defer func() { h.paneResized = nil }()

	sub.recordResizeVote(size)
	h.renegotiateLocked(ctx)
}

// renegotiateLocked recomputes the negotiated size from current votes and applies it if it
// changed. The caller must hold resizeApplyMu.
func (h *StreamHub) renegotiateLocked(ctx context.Context) {
	votes := h.preferInteractive(h.collectResizeVotes())
	negotiated := negotiateSize(votes)

	h.resizeMu.Lock()
	previous := h.negotiatedSize
	if negotiated != (TerminalSize{}) {
		h.negotiatedSize = negotiated
	}
	current := h.negotiatedSize
	h.resizeMu.Unlock()

	changed := current != previous
	log.Info("streamhub resize negotiated",
		"session", h.sessionName, "votes", len(votes),
		"negotiated_cols", current.Cols(), "negotiated_rows", current.Rows(), "changed", changed)
	recordResizeNegotiation(changed)

	if changed {
		h.applyNegotiatedSize(ctx, current)
	}
}

// collectResizeVotes gathers one ResizeVote per attached CanResize
// subscriber that has ever voted, skipping never-voted subscribers entirely
// (Task 1.3.1e) — their absence from the vote set is exactly what lets them
// default to "no constraint" instead of a hardcoded size.
func (h *StreamHub) collectResizeVotes() []ResizeVote {
	h.mu.Lock()
	defer h.mu.Unlock()

	votes := make([]ResizeVote, 0, len(h.subscribers))
	for id, sub := range h.subscribers {
		if !sub.currentCapability().CanResize {
			continue
		}
		if size, voted := sub.currentResizeVote(); voted {
			votes = append(votes, ResizeVote{SubscriberID: id, Size: size})
		}
	}
	return votes
}

// negotiateSize reduces votes to the component-wise minimum across Cols and
// Rows independently (Task 1.3.1d, ADR-002). It returns the zero
// TerminalSize if votes is empty — callers must treat that as "no
// negotiation input available," never as a legitimate 0x0 target.
func negotiateSize(votes []ResizeVote) TerminalSize {
	if len(votes) == 0 {
		return TerminalSize{}
	}
	result := votes[0].Size
	for _, v := range votes[1:] {
		if v.Size.cols < result.cols {
			result.cols = v.Size.cols
		}
		if v.Size.rows < result.rows {
			result.rows = v.Size.rows
		}
	}
	return result
}

// UpgradeSubscriber replaces an attached subscriber's capability, so a viewer
// that attached read-only can start voting on size once it is allowed to write.
// It reports false for an unknown SubscriberID.
func (h *StreamHub) UpgradeSubscriber(id SubscriberID, capability SubscriberCapability) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	sub, ok := h.subscribers[id]
	if !ok {
		return false
	}
	capability.ManualFirstPaint = sub.capability.ManualFirstPaint // attach-time only
	sub.upgraded.Store(&capability)
	log.Info("streamhub subscriber capability upgraded",
		"session", h.sessionName, "subscriber_id", string(id),
		"can_resize", capability.CanResize, "can_write", capability.CanWrite)
	return true
}
