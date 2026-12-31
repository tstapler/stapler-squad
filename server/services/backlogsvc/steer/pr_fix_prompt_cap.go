package steer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

// maxPRFixPrompts bounds how often one session is prompted for the same kind of
// PR problem (or, for comment-only prompts, per comment author) before the item
// is handed to the owner.
const maxPRFixPrompts = 3

// commentPromptWindow is how long a comment prompt counts against its author, so
// a reviewer who spent the cap gets through again the next day.
const commentPromptWindow = 24 * time.Hour

func promptMarkerPrefix(sessionUUID string, reason reasonSignature) string {
	return sessionUUID + "|" + reason.key("") + "|"
}

// commentMarkerPrefix keeps comment-only prompts apart from the other caps, which
// a recovery marker resets.
func commentMarkerPrefix(sessionUUID string) string { return sessionUUID + "|comments|" }

// commentPromptCount is the fewest prompts any of authors has caused, so one
// author who still has budget gets through.
func commentPromptCount(markers []markerstore.FlowMarkerData, prNumber int, sessionUUID string, authors []string, now time.Time) int {
	perAuthor := map[string]int{}
	for _, m := range markers {
		rest, ok := strings.CutPrefix(m.Value, commentMarkerPrefix(sessionUUID))
		if !ok || m.PRNumber != prNumber || now.Sub(m.CreatedAt) > commentPromptWindow {
			continue
		}
		names, _, _ := strings.Cut(rest, "|")
		for _, a := range strings.Split(names, ",") {
			perAuthor[a]++
		}
	}
	fewest := perAuthor[authors[0]]
	for _, a := range authors[1:] {
		fewest = min(fewest, perAuthor[a])
	}
	return fewest
}

// promptCount is durable, so a service restart does not reset the cap. It counts
// only prompts about the item's current PR.
func (s *DeliveryHandlers) promptCount(ctx context.Context, itemID, sessionUUID string, reason reasonSignature) (int, int, error) {
	if s.storage == nil {
		return 0, 0, nil
	}
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return 0, 0, fmt.Errorf("load item: %w", err)
	}
	markers, err := s.storage.ListFlowMarkersForItem(ctx, itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
	if err != nil {
		return 0, 0, fmt.Errorf("list prompt markers: %w", err)
	}
	if authors := markerstore.CommentPromptAuthors(ctx); len(authors) > 0 {
		return commentPromptCount(markers, item.PrNumber, sessionUUID, authors, time.Now()), item.PrNumber, nil
	}
	n := 0
	for _, m := range markers {
		if strings.HasPrefix(m.Value, markerstore.PRFixPromptResetPrefix) {
			n = 0
		}
		if m.PRNumber == item.PrNumber && strings.HasPrefix(m.Value, promptMarkerPrefix(sessionUUID, reason)) {
			n++
		}
	}
	return n, item.PrNumber, nil
}

// promptCapOpen reports an unresolved prompt-cap row. A read error counts as
// none; holdRepeatPrompt holds on its own reads.
func (s *DeliveryHandlers) promptCapOpen(ctx context.Context, itemID string) bool {
	if s.storage == nil {
		return false
	}
	row, open, err := s.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	return err == nil && open && strings.HasPrefix(row.Context, markerstore.PromptCapContext)
}

// promptCapSilences reports an open cap row that already covers this prompt's
// problem. A comment cap covers only comments, not a later CI failure or conflict.
func (s *DeliveryHandlers) promptCapSilences(ctx context.Context, itemID string) bool {
	if !s.promptCapOpen(ctx, itemID) {
		return false
	}
	if len(markerstore.CommentPromptAuthors(ctx)) > 0 {
		return true
	}
	row, _, err := s.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	if err != nil {
		return false
	}
	_, other := markerstore.SplitPromptCaps(row.Context)
	return other != ""
}

func (s *DeliveryHandlers) recordPrompt(ctx context.Context, itemID, sessionUUID string, reason reasonSignature) {
	if s.storage == nil {
		return
	}
	prefix := promptMarkerPrefix(sessionUUID, reason)
	if authors := markerstore.CommentPromptAuthors(ctx); len(authors) > 0 {
		prefix = commentMarkerPrefix(sessionUUID) + strings.Join(authors, ",") + "|"
	}
	s.storage.RecordFlowMarkerForItemPR(ctx, itemID, markerstore.FlowMarkerPRFixPrompt, prefix+uuid.New().String())
}

func (s *DeliveryHandlers) quietPastStale(sessionUUID string) bool {
	return s.sessionQuietPastStale != nil && s.sessionQuietPastStale(sessionUUID)
}

// holdRepeatPrompt reports whether this tick must not prompt. A repeat needs the
// session to be quiet past the stale threshold; once the cap is spent, the item
// is surfaced to the owner instead. An unreadable count holds the prompt.
func (s *DeliveryHandlers) holdRepeatPrompt(ctx context.Context, itemID, itemTitle string, currentStatus domain.BacklogStatus, sessionUUID string, reason reasonSignature) bool {
	sent, prNumber, err := s.promptCount(ctx, itemID, sessionUUID, reason)
	if err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] read prompt count item=%s, holding: %v", itemID, err)
		return true
	}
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
	s.surfacePromptCap(ctx, itemID, itemTitle, currentStatus, sessionUUID, reason, prNumber)
	return true
}

// surfacePromptCap marks the item stuck and notifies the owner once per PR (and
// per newly capped comment author) until it recovers. Capped comments are then left to the owner: the watermark moves
// past them, or they would keep the PR from ever reading as healthy.
func (s *DeliveryHandlers) surfacePromptCap(ctx context.Context, itemID, itemTitle string, currentStatus domain.BacklogStatus, sessionUUID string, reason reasonSignature, prNumber int) {
	authors := markerstore.CommentPromptAuthors(ctx)
	prefix := fmt.Sprintf("%s for PR #%d:", markerstore.PromptCapContext, prNumber)
	body := fmt.Sprintf("%s session %s was prompted %d times for %s and is idle again while the PR still needs fixes.",
		prefix, sessionUUID, maxPRFixPrompts, humanReadableReasonSet(reason))
	if len(authors) > 0 {
		prefix = fmt.Sprintf("%s on PR #%d:", markerstore.CommentPromptCapContext, prNumber)
		body = commentCapLine(prefix, sessionUUID, authors)
	}
	if !s.markPromptCap(ctx, itemID, itemTitle, currentStatus, sessionUUID, prefix, body) || len(authors) == 0 {
		return
	}
	latest := markerstore.CommentPromptLatestAt(ctx)
	if _, err := s.storage.UpdateBacklogItem(ctx, itemID, backlogdto.BacklogItemUpdate{PrFeedbackAddressedAt: &latest}, nil); err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] advance feedback watermark past capped comments item=%s: %v", itemID, err)
	}
}

// commentAuthorsLead precedes the comment-cap line's author list, which ends at
// the next "."; sanitized logins contain neither "." nor ",".
const commentAuthorsLead = " for comments from "

func commentCapLine(prefix, sessionUUID string, authors []string) string {
	return fmt.Sprintf("%s session %s was prompted %d times in a day%s%s. Read the newer comments yourself; they are not sent to the session.",
		prefix, sessionUUID, maxPRFixPrompts, commentAuthorsLead, strings.Join(authors, ", "))
}

// withNewAuthors adds authors to those line already names. ok is false when
// there is nobody new, or when line has no author list to compare against.
func withNewAuthors(line string, authors []string) (all []string, ok bool) {
	_, rest, found := strings.Cut(line, commentAuthorsLead)
	if !found {
		return nil, false
	}
	names, _, _ := strings.Cut(rest, ".")
	listed := strings.Split(names, ", ")
	all = slices.Concat(listed, authors)
	slices.Sort(all)
	all = slices.Compact(all)
	return all, len(all) > len(listed)
}

// markPromptCap reports whether the owner has been told, now or earlier.
func (s *DeliveryHandlers) markPromptCap(ctx context.Context, itemID, itemTitle string, currentStatus domain.BacklogStatus, sessionUUID, prefix, body string) bool {
	row, open, err := s.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	if err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] read steer_failed item=%s: %v", itemID, err)
		return false
	}
	var comments, other string
	if open {
		comments, other = markerstore.SplitPromptCaps(row.Context)
	}
	line := &other
	if strings.HasPrefix(prefix, markerstore.CommentPromptCapContext) {
		line = &comments
	}
	if strings.HasPrefix(*line, prefix) {
		all, ok := withNewAuthors(*line, markerstore.CommentPromptAuthors(ctx))
		if !ok {
			return true
		}
		body = commentCapLine(prefix, sessionUUID, all)
	}
	*line = body
	applied, err := s.storage.MarkStuck(ctx, itemID, domain.StuckReasonSteerFailed, currentStatus, markerstore.JoinPromptCaps(comments, other))
	if err != nil || !applied {
		log.WarningLog().Printf("[AutoReopenForPRFix] MarkStuck(prompt cap) item=%s applied=%t: %v", itemID, applied, err)
		return false
	}
	s.resolveRespawnBlockedActiveLogged(ctx, "AutoReopenForPRFix", itemID)
	if s.eventBus() == nil {
		return true
	}
	s.eventBus().Publish(events.NewNotificationEvent(
		itemID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		notify.DerivePriority(true, true), // urgent, important — automation gave up
		fmt.Sprintf("Needs you — %s: PR still needs work after %d prompts", itemTitle, maxPRFixPrompts),
		itemTitle+" — "+body,
		map[string]string{"item_id": itemID},
	))
	return true
}

// resolveCommentCap drops the comment cap once a comment prompt gets through, so
// the next time the cap is spent the owner is told again. Another cap stays open.
func (s *DeliveryHandlers) resolveCommentCap(ctx context.Context, itemID string, currentStatus domain.BacklogStatus) {
	if s.storage == nil || len(markerstore.CommentPromptAuthors(ctx)) == 0 {
		return
	}
	row, open, err := s.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	if err != nil || !open {
		return
	}
	comments, other := markerstore.SplitPromptCaps(row.Context)
	switch {
	case comments == "":
		return
	case other == "":
		_, err = s.storage.ResolveStuck(ctx, itemID, domain.StuckReasonSteerFailed)
	default:
		_, err = s.storage.MarkStuck(ctx, itemID, domain.StuckReasonSteerFailed, currentStatus, other)
	}
	if err != nil {
		log.WarningLog().Printf("[AutoReopenForPRFix] drop comment cap item=%s: %v", itemID, err)
	}
}
