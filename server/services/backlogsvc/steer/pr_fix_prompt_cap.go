package steer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

// maxPRFixPrompts bounds how often one session is prompted for the same kind of
// PR problem before the item is handed to the owner.
const maxPRFixPrompts = 3

const promptCapContext = "PR-fix prompt cap reached"

func promptMarkerPrefix(sessionUUID string, reason reasonSignature) string {
	return sessionUUID + "|" + reason.key("") + "|"
}

// promptCount is durable, so a service restart does not reset the cap. A read
// error counts as zero: the next tick retries.
func (s *DeliveryHandlers) promptCount(ctx context.Context, itemID, sessionUUID string, reason reasonSignature) int {
	if s.storage == nil {
		return 0
	}
	markers, err := s.storage.ListFlowMarkersForItem(ctx, itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
	if err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] read prompt count item=%s: %v", itemID, err)
		return 0
	}
	n := 0
	for _, m := range markers {
		if strings.HasPrefix(m.Value, markerstore.PRFixPromptResetPrefix) {
			n = 0
		}
		if strings.HasPrefix(m.Value, promptMarkerPrefix(sessionUUID, reason)) {
			n++
		}
	}
	return n
}

func (s *DeliveryHandlers) recordPrompt(ctx context.Context, itemID, sessionUUID string, reason reasonSignature) {
	if s.storage == nil {
		return
	}
	s.storage.RecordFlowMarkerForItemPR(ctx, itemID, markerstore.FlowMarkerPRFixPrompt,
		promptMarkerPrefix(sessionUUID, reason)+uuid.New().String())
}

func (s *DeliveryHandlers) quietPastStale(sessionUUID string) bool {
	return s.sessionQuietPastStale != nil && s.sessionQuietPastStale(sessionUUID)
}

// holdRepeatPrompt reports whether this tick must not prompt. A repeat needs the
// session to be quiet past the stale threshold; once the cap is spent, the item
// is surfaced to the owner instead.
func (s *DeliveryHandlers) holdRepeatPrompt(ctx context.Context, itemID, itemTitle string, currentStatus domain.BacklogStatus, sessionUUID string, reason reasonSignature) bool {
	sent := s.promptCount(ctx, itemID, sessionUUID, reason)
	switch {
	case sent == 0:
		return false
	case !s.quietPastStale(sessionUUID):
		if sent < maxPRFixPrompts {
			s.degradeToRespawnBlocked(ctx, itemID, itemTitle, currentStatus, sessionUUID)
		}
		return true
	case sent < maxPRFixPrompts:
		return false
	}
	s.surfacePromptCap(ctx, itemID, itemTitle, currentStatus, sessionUUID, reason)
	return true
}

// surfacePromptCap marks the item stuck and notifies the owner once per episode.
func (s *DeliveryHandlers) surfacePromptCap(ctx context.Context, itemID, itemTitle string, currentStatus domain.BacklogStatus, sessionUUID string, reason reasonSignature) {
	row, open, err := s.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	if err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] read steer_failed item=%s: %v", itemID, err)
		return
	}
	if open && strings.HasPrefix(row.Context, promptCapContext) {
		return
	}
	body := fmt.Sprintf("%s: session %s was prompted %d times for %s and is idle again while the PR still needs fixes.",
		promptCapContext, sessionUUID, maxPRFixPrompts, humanReadableReasonSet(reason))
	applied, err := s.storage.MarkStuck(ctx, itemID, domain.StuckReasonSteerFailed, currentStatus, body)
	if err != nil || !applied {
		log.WarningLog().Printf("[AutoReopenForPRFix] MarkStuck(prompt cap) item=%s applied=%t: %v", itemID, applied, err)
		return
	}
	s.resolveRespawnBlockedActiveLogged(ctx, "AutoReopenForPRFix", itemID)
	if s.eventBus() == nil {
		return
	}
	s.eventBus().Publish(events.NewNotificationEvent(
		itemID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		notify.DerivePriority(true, true), // urgent, important — automation gave up
		fmt.Sprintf("Needs you — %s: PR still failing after %d prompts", itemTitle, maxPRFixPrompts),
		itemTitle+" — "+body,
		map[string]string{"item_id": itemID},
	))
}
