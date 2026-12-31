package guidance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

const waiverFormatHint = `type "waive AC 1, 3" or "waive AC 1-4", numbered as on the item's criteria list`

// errTypedWaiveResponse keeps the request pending: recording the typed button label would
// look like a waiver to the asker and to the escalation router.
var errTypedWaiveResponse = connect.NewError(connect.CodeInvalidArgument,
	fmt.Errorf("typed text never waives a criterion; use the %q button", domain.OwnerActionWaiveResponse))

// errBatchedAsk keeps a batched ask answerable only through SubmitAsk's per-question validation.
var errBatchedAsk = connect.NewError(connect.CodeFailedPrecondition,
	errors.New("this request is a batched ask; answer it with SubmitAsk"))

func isWaiverRequest(data *domain.GuidanceRequestData) bool {
	_, ok := domain.ParseOwnerActionWaiver(data.QuestionText)
	return ok
}

func isOwnerAction(data *domain.GuidanceRequestData) bool {
	return strings.HasPrefix(data.QuestionText, domain.OwnerActionQuestionPrefix)
}

// denyAgentOwnerAction refuses an owner-action answer from a request carrying an agent
// identity: only the owner may decide, and the attempt is audited.
func (s *GuidanceRequestService) denyAgentOwnerAction(ctx context.Context, data *domain.GuidanceRequestData, answer string) error {
	if !isOwnerAction(data) || domain.AcActorFrom(ctx).Class != domain.AcActorAgentSession {
		return nil
	}
	if data.ItemID != nil {
		indices, _ := waiverTargets(data, answer)
		for _, idx := range indices {
			if err := s.storage.RecordAcAudit(ctx, backlogdto.AcAuditEventData{
				ItemID: data.ItemID.String(), CriterionIndex: idx, NewStatus: string(domain.AcStatusWaived),
				Reason: "answer to owner-action request " + data.ID, Outcome: "denied:agent_session",
			}); err != nil {
				log.Warn("[GuidanceRequest] failed to record denied waiver", "id", data.ID, "err", err)
			}
		}
	}
	return domain.ErrAnswererForbidden
}

// waiverTargets returns the criteria answer names: the marked ones for the waive button,
// otherwise those typed in a waiver directive.
func waiverTargets(data *domain.GuidanceRequestData, answer string) ([]int, bool) {
	if answer == domain.OwnerActionWaiveResponse {
		return domain.ParseOwnerActionWaiver(data.QuestionText)
	}
	return domain.ParseWaiverDirective(answer)
}

// applyOwnerAnswer acts on the owner's answer to a backlog item request. It runs before the
// answer wake fires so the woken worker already sees the waivers. It returns why the answer
// changed nothing (also noted on the item), or "" when there was nothing to report.
// Best-effort: a failure never fails the already-durable answer.
func (s *GuidanceRequestService) applyOwnerAnswer(ctx context.Context, data *domain.GuidanceRequestData, freeForm bool) string {
	if data.ItemID == nil {
		return ""
	}
	itemID := data.ItemID.String()
	indices, named := waiverTargets(data, data.Answer)
	var waived []int
	var refused []string
	switch {
	case freeForm && isWaiverRequest(data):
		// The asker reads the text itself; with no asker, say that nothing will.
		if data.AskerSessionUUID == "" && unrecognised(data) {
			refused = []string{"typed text on a waiver request waives nothing and no agent is waiting to read it; choose one of the offered responses"}
		}
	case named && isOwnerAction(data):
		waived, refused = s.waive(ctx, data, itemID, indices)
	case named:
		refused = []string{"this question is not an owner-action request, so it cannot waive criteria"}
	case unrecognised(data):
		refused = []string{fmt.Sprintf("%q is not one of the offered responses or a waiver directive; %s", data.Answer, waiverFormatHint)}
	default:
		return ""
	}
	if len(waived) > 0 {
		s.note(ctx, itemID, fmt.Sprintf("Owner waived acceptance criteria %s via owner-action request %s", joinNumbers(waived), data.ID))
	}
	reason := strings.Join(refused, "; ")
	if reason != "" {
		s.note(ctx, itemID, fmt.Sprintf("Owner answer was not applied: %s (request %s)", reason, data.ID))
		title := "Your answer was not applied"
		if len(waived) > 0 {
			title = "Part of your answer was not applied"
		}
		if s.notifier != nil {
			s.notifier.Notify(itemID, title, truncateForNotification(reason),
				int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED), true, true)
		}
	}
	// An escalation has no asking session to wake, so re-run the review router: it reopens
	// after a waiver, and re-asks when the answer was not one of the offered ones.
	if len(waived) > 0 || (reason != "" && data.AskerSessionUUID == "" && isOwnerAction(data)) {
		if fn := s.waiverResumer.Load(); fn != nil && *fn != nil {
			(*fn)(context.WithoutCancel(ctx), itemID)
		}
	}
	return reason
}

// unrecognised reports an owner-action answer nothing will act on: waiver talk that did not
// parse, or free text on an escalation, which has no asking session to read it.
func unrecognised(data *domain.GuidanceRequestData) bool {
	if !isOwnerAction(data) {
		return false
	}
	var options []string
	if err := json.Unmarshal([]byte(data.Options), &options); err == nil && slices.Contains(options, data.Answer) {
		return data.Answer == domain.OwnerActionWaiveResponse // offered, but no criterion is marked
	}
	return domain.MentionsWaiver(data.Answer) || data.AskerSessionUUID == ""
}

// waive waives each named criterion, returning those waived and why the rest were refused.
func (s *GuidanceRequestService) waive(ctx context.Context, data *domain.GuidanceRequestData, itemID string, indices []int) (waived []int, refused []string) {
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	switch {
	case err != nil:
		return nil, []string{fmt.Sprintf("could not load the item: %v", err)}
	case item.ArchivedAt != nil || item.Status == string(domain.BacklogStatusDone) || item.Status == string(domain.BacklogStatusArchived):
		return nil, []string{fmt.Sprintf("the item is %s; its criteria can no longer be waived", item.Status)}
	}
	actor := domain.AcActor{Class: domain.AcActorSystem, Source: "owner_action_answer"}
	reason := fmt.Sprintf("owner answered %q to owner-action request %s: %s", data.Answer, data.ID, data.QuestionText)
	for _, idx := range indices {
		if err := s.storage.WaiveAcCriterion(domain.WithAcActor(ctx, actor), itemID, idx, reason); err != nil {
			log.Warn("[GuidanceRequest] waiver refused", "item", itemID, "criterion", idx, "err", err)
			why := err.Error()
			if errors.Is(err, backlogdto.ErrAcCriterionOutOfRange) {
				why = "the item has no such criterion" // the error text carries the 0-based index
			}
			refused = append(refused, fmt.Sprintf("criterion %d: %s", domain.CriterionNumber(idx), why))
			continue
		}
		waived = append(waived, idx)
	}
	return waived, refused
}

func (s *GuidanceRequestService) note(ctx context.Context, itemID, text string) {
	if err := s.storage.AppendActivityNote(ctx, itemID, "", "Owner Action", text); err != nil {
		log.Warn("[GuidanceRequest] failed to note owner answer on item", "item", itemID, "err", err)
	}
}

func joinNumbers(indices []int) string {
	out := make([]string, len(indices))
	for i, idx := range indices {
		out[i] = strconv.Itoa(domain.CriterionNumber(idx))
	}
	return strings.Join(out, ", ")
}
