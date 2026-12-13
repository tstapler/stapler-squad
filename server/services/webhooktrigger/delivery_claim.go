package webhooktrigger

import (
	"context"

	"github.com/tstapler/stapler-squad/log"
)

// claimDelivery reserves a body key while it is being processed, so the
// check-then-act on stored rows cannot run twice at once. release must be called
// after the delivery's row is persisted. ok is false when the key is already being
// processed or has been recorded; a lookup error does not block the delivery.
func (h *GitHubWebhookHandler) claimDelivery(ctx context.Context, key string) (release func(), ok bool) {
	if _, busy := h.inFlight.LoadOrStore(key, struct{}{}); busy {
		return nil, false
	}
	release = func() { h.inFlight.Delete(key) }
	if h.fireEvents == nil {
		return release, true
	}
	seen, err := h.fireEvents.ExistsByDeliveryID(ctx, key)
	if err != nil {
		log.Warn("[GitHubWebhookHandler] delivery-dedup check failed, proceeding without dedup", "dedup_key", key, "err", err)
		return release, true
	}
	if seen {
		release()
		return nil, false
	}
	return release, true
}
