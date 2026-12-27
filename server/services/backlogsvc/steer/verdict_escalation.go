package steer

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// ownerChoiceFixed means the owner has resolved the gap outside the app (environment repaired,
// criterion text corrected); the item then reopens for rework like any failed review.
const (
	ownerChoiceFixed = "I fixed it, retry"
	ownerChoiceLeave = "Leave it"
)

// FlaggedForOwner returns the verdicts of the latest review that more rework cannot resolve
// and whose criterion is still unmet (a waiver or completion since then clears the flag).
func FlaggedForOwner(perCriterionJSON string, criteria []domain.AcCriterion) []domain.CriterionVerdict {
	var verdicts []domain.CriterionVerdict
	if err := json.Unmarshal([]byte(perCriterionJSON), &verdicts); err != nil {
		return nil
	}
	var out []domain.CriterionVerdict
	for _, v := range verdicts {
		if !v.NeedsOwner() || v.CriterionIndex < 0 || v.CriterionIndex >= len(criteria) {
			continue
		}
		if st := criteria[v.CriterionIndex].Status; st == domain.AcStatusDone || st == domain.AcStatusWaived {
			continue
		}
		out = append(out, v)
	}
	return out
}

// EscalateVerdictToOwner raises one owner-action request naming every flagged criterion
// instead of reopening the worker blindly. It returns true when the item should stay in
// review (a request is pending or was just raised). With nothing flagged it returns false.
func (s *DeliveryHandlers) EscalateVerdictToOwner(ctx context.Context, item *backlogdto.BacklogItemData, flagged []domain.CriterionVerdict) bool {
	if len(flagged) == 0 {
		return false
	}
	id, err := uuid.Parse(item.ID)
	if err != nil {
		return false
	}
	question, responses := escalationQuestion(flagged)
	questionText := domain.OwnerActionQuestionPrefix + question
	if prior, found := s.priorEscalation(ctx, item.ID, questionText, responses); found {
		return prior.Answer != ownerChoiceFixed
	}
	if len(flagged) == 1 {
		// Rows raised before numbers became 1-based must not be asked a second time.
		legacy := domain.OwnerActionQuestionPrefix + legacyQuestion(flagged[0])
		if prior, found := s.priorEscalation(ctx, item.ID, legacy, responses); found {
			return prior.Answer != ownerChoiceFixed
		}
	}
	row, err := s.storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope:        domain.RequestScopeBacklogItem,
		ItemID:       &id,
		QuestionText: questionText,
		QuestionType: domain.QuestionTypeMultipleChoice,
		Options:      mustJSON(responses),
	})
	if err != nil {
		// A pending request already covers this item; keep it parked either way.
		log.Info("[AutoReopenAfterFailedReview] owner escalation not created", "item", item.ID, "error", err)
		return true
	}
	if bus := s.eventBus(); bus != nil {
		bus.Publish(events.NewNotificationEvent(
			item.ID, "", uuid.New().String(),
			int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED),
			int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_HIGH),
			"Review needs your decision", question,
			map[string]string{"item_id": item.ID, "guidance_request_id": row.ID},
		))
	}
	return true
}

// escalationQuestion names each flagged criterion and marks the ones the owner may waive.
func escalationQuestion(flagged []domain.CriterionVerdict) (question string, responses []string) {
	responses = []string{ownerChoiceFixed, ownerChoiceLeave}
	var waivable []int
	parts := make([]string, len(flagged))
	for i, v := range flagged {
		parts[i] = fmt.Sprintf("Reviewer says criterion %d cannot be fixed by more rework (%s). %s", domain.CriterionNumber(v.CriterionIndex), classLabel(v), v.Evidence)
		if waivableVerdict(v) {
			waivable = append(waivable, v.CriterionIndex)
		}
	}
	question = strings.Join(parts, "\n")
	if len(waivable) > 0 {
		responses = append([]string{domain.OwnerActionWaiveResponse}, responses...)
		question = domain.FormatOwnerActionWaiver(waivable...) + question
	}
	return question, responses
}

// legacyQuestion is the single-criterion text earlier releases wrote, numbered from 0.
func legacyQuestion(v domain.CriterionVerdict) string {
	q := fmt.Sprintf("Reviewer says criterion %d cannot be fixed by more rework (%s). %s", v.CriterionIndex, classLabel(v), v.Evidence)
	if waivableVerdict(v) {
		q = fmt.Sprintf("[waive AC %d] ", v.CriterionIndex) + q
	}
	return q
}

func waivableVerdict(v domain.CriterionVerdict) bool {
	return v.ProposedWaiver || v.FailureClass == domain.FailureClassUnattainable || v.FailureClass == domain.FailureClassUnrelatedFailure
}

// priorEscalation finds an earlier request with the same text, so a sweep that re-runs the
// router neither re-asks a pending question nor re-asks one the owner already answered.
// An answer that is none of responses applied nothing, so that row does not count.
func (s *DeliveryHandlers) priorEscalation(ctx context.Context, itemID, questionText string, responses []string) (*domain.GuidanceRequestData, bool) {
	rows, _, _, err := s.storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, itemID, 0)
	if err != nil {
		return nil, false
	}
	for _, r := range rows {
		unapplied := r.Answer != "" && !slices.Contains(responses, r.Answer)
		if r.QuestionText == questionText && !unapplied {
			return r, true
		}
	}
	return nil, false
}

func classLabel(v domain.CriterionVerdict) string {
	if v.FailureClass == "" {
		return "proposed waiver"
	}
	return strings.ToLower(strings.ReplaceAll(string(v.FailureClass), "_", " "))
}

func mustJSON(v []string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ResumeAfterOwnerWaiver continues an item parked in review once the owner waived the
// criterion that blocked it. The waived criterion no longer counts as unmet, so the normal
// failed-review reopen runs; if the item moved on already this is a no-op.
func (s *DeliveryHandlers) ResumeAfterOwnerWaiver(ctx context.Context, itemID string) {
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	if err != nil || domain.BacklogStatus(item.Status) != domain.BacklogStatusReview {
		return
	}
	if err := s.autoReopenAfterFailedReview(ctx, itemID); err != nil {
		log.Warn("[ResumeAfterOwnerWaiver] reopen failed", "item", itemID, "error", err)
	}
}
