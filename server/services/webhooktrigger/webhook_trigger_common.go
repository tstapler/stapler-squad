package webhooktrigger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/workflows"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
)

// MaxWebhookBodyBytes bounds the inbound webhook request body for both
// GitHubWebhookHandler and GenericWebhookHandler — a DoS guard (webhook-triggers
// plan.md pitfalls §1.3).
const MaxWebhookBodyBytes = 5 << 20 // 5 MiB

// bodyKeyPrefix namespaces the keys derived from a signed body.
const bodyKeyPrefix = "sha256:"

// bodyDeliveryKey is the delivery_id of a signature-verified delivery. It is derived
// from the signed bytes, so it does not depend on any request header.
func bodyDeliveryKey(body []byte) string { return bodyKeyPrefix + sha256Hex(body) }

// headerDeliveryID is the delivery_id recorded for a delivery that has not been
// verified: the sender's header, kept out of the body-key namespace.
func headerDeliveryID(header string) string {
	if strings.HasPrefix(header, bodyKeyPrefix) {
		return "header:" + header
	}
	return header
}

// decryptWorkflowSecret decrypts wf.WebhookSecretEncrypted using the machine
// encryption key. Shared by both webhook handlers.
func decryptWorkflowSecret(cfg *config.Config, wf *ent.Workflow) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config unavailable")
	}
	if wf.WebhookSecretEncrypted == "" {
		return "", fmt.Errorf("workflow %q has no webhook secret configured", wf.Slug)
	}
	key, err := cfg.GetOrCreateEncryptionKey()
	if err != nil {
		return "", fmt.Errorf("get encryption key: %w", err)
	}
	secret, err := domain.DecryptToken(key, wf.WebhookSecretEncrypted)
	if err != nil {
		return "", fmt.Errorf("decrypt webhook secret: %w", err)
	}
	return secret, nil
}

// persistTriggerFireEvent writes a TriggerFireEvent row, logging (not propagating) any
// error — an audit-trail write failure must never block or mask the handler's own HTTP
// response, mirroring Scheduler.recordFireEvent's fire-and-forget shape.
func persistTriggerFireEvent(ctx context.Context, repo session.TriggerFireEventRepository, input session.TriggerFireEventInput) {
	if repo == nil {
		return
	}
	if err := repo.Create(ctx, input); err != nil {
		log.Warn("[WebhookReceiver] failed to record trigger fire event",
			"outcome", input.Outcome, "delivery_id", input.DeliveryID, "err", err)
	}
}

// readAndDecodeWebhookBody reads r.Body (capped at MaxWebhookBodyBytes) and decodes it
// as JSON, shared by GitHubWebhookHandler and GenericWebhookHandler — both handlers ran
// an identical read-then-decode prologue before this extraction. On any failure, it
// writes the HTTP error response and persists the "rejected" TriggerFireEvent itself;
// callers just check ok and return without any further handling. workflowID is nil for
// GitHub's pre-match call (no Workflow resolved yet) and non-nil for generic webhooks'
// post-slug-resolution call, matching this file's existing parameter idiom.
func readAndDecodeWebhookBody(w http.ResponseWriter, r *http.Request, fireEvents session.TriggerFireEventRepository, deliveryID string, workflowID *uuid.UUID) (payload map[string]interface{}, body []byte, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxWebhookBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return nil, nil, false
		}
		persistTriggerFireEvent(r.Context(), fireEvents, session.TriggerFireEventInput{
			WorkflowID: workflowID, Outcome: "rejected", DeliveryID: deliveryID, ErrorMessage: "failed to read request body",
		})
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return nil, nil, false
	}

	if err := json.Unmarshal(body, &payload); err != nil {
		persistTriggerFireEvent(r.Context(), fireEvents, session.TriggerFireEventInput{
			WorkflowID: workflowID, Outcome: "rejected", DeliveryID: deliveryID, ErrorMessage: "malformed JSON",
		})
		http.Error(w, "malformed JSON", http.StatusBadRequest)
		return nil, nil, false
	}

	return payload, body, true
}

// claimTriggerFireEvent atomically claims (workflow_id, delivery_id) via
// fireEvents.Create("pending"). Returns alreadyClaimed=true when
// session.ErrDuplicateDelivery is returned — this specific workflow already processed
// this delivery, which the caller should treat as "nothing more to do," not an error (a
// sibling matched candidate in the same request may still be new, per Task 2.2.1c/d's
// pre-mortem correction: dedup happens per matched candidate, not once upfront). Any
// other error is logged and also reported via alreadyClaimed=false, ok=false so the
// caller doesn't proceed to fire on an unconfirmed claim.
func claimTriggerFireEvent(ctx context.Context, fireEvents session.TriggerFireEventRepository, wf *ent.Workflow, deliveryID string) (ok, alreadyClaimed bool) {
	wfID := wf.ID
	claimErr := fireEvents.Create(ctx, session.TriggerFireEventInput{
		WorkflowID: &wfID,
		DeliveryID: deliveryID,
		Outcome:    "pending",
	})
	if claimErr == nil {
		return true, false
	}
	if errors.Is(claimErr, session.ErrDuplicateDelivery) {
		return false, true
	}
	log.Warn("[WebhookReceiver] failed to claim trigger fire event", "slug", wf.Slug, "delivery_id", deliveryID, "err", claimErr)
	return false, false
}

// renderAndFireTrigger renders wf.PromptTemplate against payload (via
// workflows.RenderTriggerPrompt — real inert-data-block framing + sanitize/truncate,
// per Task 3.1.1a) and fires it (via scheduler.FireTrigger, Task 3.2.1a), updating the
// already-claimed (workflow_id, delivery_id) TriggerFireEvent row (see
// claimTriggerFireEvent) to its final outcome. Callers must have already claimed the
// row as "pending" before calling this.
func renderAndFireTrigger(ctx context.Context, fireEvents session.TriggerFireEventRepository, scheduler *workflows.Scheduler, wf *ent.Workflow, deliveryID string, payload map[string]interface{}) {
	wfID := wf.ID

	renderedPrompt, err := workflows.RenderTriggerPrompt(wf.PromptTemplate, payload)
	if err != nil {
		log.Warn("[WebhookReceiver] failed to render prompt template", "slug", wf.Slug, "err", err)
		if updErr := fireEvents.UpdateOutcome(ctx, wfID, deliveryID, "fired_failed", "", err.Error()); updErr != nil {
			log.Warn("[WebhookReceiver] failed to update trigger fire event outcome", "slug", wf.Slug, "err", updErr)
		}
		return
	}

	if scheduler == nil {
		log.Warn("[WebhookReceiver] no scheduler wired, cannot fire", "slug", wf.Slug)
		if updErr := fireEvents.UpdateOutcome(ctx, wfID, deliveryID, "fired_failed", "", "scheduler unavailable"); updErr != nil {
			log.Warn("[WebhookReceiver] failed to update trigger fire event outcome", "slug", wf.Slug, "err", updErr)
		}
		return
	}

	sessionID, fireErr := scheduler.FireTrigger(ctx, wf, renderedPrompt, deliveryID)
	if fireErr != nil {
		if updErr := fireEvents.UpdateOutcome(ctx, wfID, deliveryID, "fired_failed", "", fireErr.Error()); updErr != nil {
			log.Warn("[WebhookReceiver] failed to update trigger fire event outcome", "slug", wf.Slug, "err", updErr)
		}
		return
	}

	if updErr := fireEvents.UpdateOutcome(ctx, wfID, deliveryID, "fired_success", sessionID, ""); updErr != nil {
		log.Warn("[WebhookReceiver] failed to update trigger fire event outcome", "slug", wf.Slug, "err", updErr)
	}
}

// claimAndFireTrigger composes claimTriggerFireEvent + renderAndFireTrigger — used by
// GitHubWebhookHandler, where matching is fully resolved before dedup claiming (repo +
// branch + signature all checked per candidate first).
func claimAndFireTrigger(ctx context.Context, fireEvents session.TriggerFireEventRepository, scheduler *workflows.Scheduler, wf *ent.Workflow, deliveryID string, payload map[string]interface{}) {
	ok, _ := claimTriggerFireEvent(ctx, fireEvents, wf, deliveryID)
	if !ok {
		return
	}
	renderAndFireTrigger(ctx, fireEvents, scheduler, wf, deliveryID, payload)
}

// uuidPtr returns a pointer to v — used at call sites persisting a TriggerFireEvent
// with a known Workflow ID.
func uuidPtr(v uuid.UUID) *uuid.UUID {
	return &v
}
