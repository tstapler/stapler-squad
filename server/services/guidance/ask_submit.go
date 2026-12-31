package guidance

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/launch"
)

// SubmitAsk answers every question of a batched ask at once, then applies the effects of
// the server-written choices. The answers and their pending effects are stored before any
// effect runs, so FinishPendingAskEffects can complete them after a crash.
// +api: guidance-request:submit-ask
func (s *GuidanceRequestService) SubmitAsk(
	ctx context.Context,
	req *connect.Request[sessionv1.SubmitAskRequest],
) (*connect.Response[sessionv1.SubmitAskResponse], error) {
	id, err := uuid.Parse(req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid id: %w", err))
	}
	if launch.IsAgentRequest(req.Header()) {
		ctx = domain.WithAcActor(ctx, domain.AcActor{Class: domain.AcActorAgentSession, Source: "api"})
	}
	data, spec, err := s.loadAsk(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeAskAnswer(ctx, data, spec); err != nil {
		return nil, err
	}
	// Past this point the owner's answer must not be lost to a closed browser tab.
	ctx = context.WithoutCancel(ctx)
	applied, err := s.recordAskAnswers(ctx, id, data, spec, answersFromProto(req.Msg.GetAnswers()))
	if err != nil {
		return nil, err
	}
	if applied {
		s.applyAskEffects(ctx, id)
	}
	if data, err = s.storage.GetGuidanceRequest(ctx, id); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if applied {
		s.afterAskAnswered(ctx, data, spec)
	}
	out := s.toProto(data)
	return connect.NewResponse(&sessionv1.SubmitAskResponse{Request: out, Applied: applied, Results: out.GetAskEffects()}), nil
}

func (s *GuidanceRequestService) loadAsk(ctx context.Context, id uuid.UUID) (*domain.GuidanceRequestData, domain.AskSpec, error) {
	data, err := s.storage.GetGuidanceRequest(ctx, id)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, domain.AskSpec{}, connect.NewError(connect.CodeNotFound, err)
	case err != nil:
		return nil, domain.AskSpec{}, connect.NewError(connect.CodeInternal, err)
	case data.AskVersion == 0:
		return nil, domain.AskSpec{}, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("this request is not a batched ask; answer it with AnswerGuidanceRequest"))
	}
	spec, err := domain.ParseStoredAskSpec(data.AskSpecJSON, data.ContextJSON)
	if err != nil {
		return nil, domain.AskSpec{}, connect.NewError(connect.CodeInternal, err)
	}
	return data, spec, nil
}

// authorizeAskAnswer is AnswerGuidanceRequest's caller check: an ask with any server-written
// choice decides something only the owner may, so it needs a signed-in browser and no agent
// identity. Refusals are audited.
func (s *GuidanceRequestService) authorizeAskAnswer(ctx context.Context, data *domain.GuidanceRequestData, spec domain.AskSpec) error {
	if err := HumanAnswerer().authorize(data); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	if !hasOwnerOnlyQuestion(spec) {
		return nil
	}
	if domain.AcActorFrom(ctx).Class == domain.AcActorAgentSession {
		s.auditAskRefusal(ctx, data, spec, "agent_session")
		return connect.NewError(connect.CodePermissionDenied, domain.ErrAnswererForbidden)
	}
	if err := middleware.RequireOwner(ctx); err != nil {
		s.auditAskRefusal(ctx, data, spec, "owner_sign_in")
		return err
	}
	return nil
}

func hasOwnerOnlyQuestion(spec domain.AskSpec) bool {
	for _, q := range spec.Questions {
		if q.Kind.HasServerChoices() {
			return true
		}
	}
	return false
}

func (s *GuidanceRequestService) auditAskRefusal(ctx context.Context, data *domain.GuidanceRequestData, spec domain.AskSpec, why string) {
	log.Warn("[GuidanceRequest] refused to answer an ask", "id", data.ID, "reason", why)
	if data.ItemID == nil {
		return
	}
	itemID := data.ItemID.String()
	for _, q := range spec.Questions {
		if q.Kind != domain.AskKindWaiveCriterion {
			continue
		}
		if err := s.storage.RecordAcAudit(ctx, backlogdto.AcAuditEventData{
			ItemID: itemID, CriterionIndex: *q.Criterion, NewStatus: string(domain.AcStatusWaived),
			Reason: "answer to ask " + data.ID, Outcome: "denied:" + why,
		}); err != nil {
			log.Warn("[GuidanceRequest] failed to record denied waiver", "id", data.ID, "err", err)
		}
	}
	s.note(ctx, itemID, fmt.Sprintf("Refused an answer to ask %s: %s", data.ID, why))
}

// recordAskAnswers validates the answers and stores them with one effect entry per question.
func (s *GuidanceRequestService) recordAskAnswers(ctx context.Context, id uuid.UUID, data *domain.GuidanceRequestData, spec domain.AskSpec, answers []domain.AskAnswer) (bool, error) {
	// A row is answered once: a repeat submit reports the stored state, whatever it sends.
	if data.Status() != domain.GuidanceRequestStatusPending {
		return false, nil
	}
	valid, err := spec.ValidateAnswers(answers)
	if err != nil {
		return false, connect.NewError(connect.CodeInvalidArgument, err)
	}
	effects := make([]domain.AskEffectResult, len(spec.Questions))
	for i, q := range spec.Questions {
		effects[i] = domain.AskEffectResult{QuestionID: q.ID, Status: domain.AskEffectNone}
		// Only a server-written choice has an effect, so typed text and comments never do.
		if q.Kind.HasServerChoices() && domain.ChoiceHasEffect(q.Kind, valid[i].Choices[0]) {
			effects[i].Status = domain.AskEffectPending
		}
	}
	applied, err := s.storage.AnswerAsk(ctx, id, valid, effects, summarizeAsk(spec, valid))
	if err != nil {
		return false, connect.NewError(connect.CodeInternal, err)
	}
	return applied, nil
}

// summarizeAsk is the row's answer column for old readers. It holds only server-written
// words: typed text there could be read as a waiver directive.
func summarizeAsk(spec domain.AskSpec, answers []domain.AskAnswer) string {
	parts := make([]string, len(spec.Questions))
	for i, q := range spec.Questions {
		label := "answered"
		switch {
		case len(answers[i].Choices) == 1 && answers[i].Choices[0] == domain.ChoiceNotNow:
			label = "Not now"
		case q.Kind.HasServerChoices():
			label = choiceLabel(q, answers[i].Choices[0])
		}
		parts[i] = fmt.Sprintf("%d %s", i+1, label)
	}
	return fmt.Sprintf("Answered %d question(s): %s", len(parts), strings.Join(parts, "; "))
}

func choiceLabel(q domain.AskQuestion, value string) string {
	for _, c := range q.Choices() {
		if c.Value == value {
			return c.Label
		}
	}
	return value
}

// afterAskAnswered is what follows a stored answer and its effects: the asker is woken only
// now, so it already sees the results.
func (s *GuidanceRequestService) afterAskAnswered(ctx context.Context, data *domain.GuidanceRequestData, spec domain.AskSpec) {
	s.saveForLaterIfSessionEnded(ctx, data)
	s.notifyAnswered(data)
	if data.ItemID != nil {
		s.noteAndResumeTriage(data.ItemID.String(), askNote(data, spec), !movedItemOn(data))
	}
	s.notifyAnswerListener(ctx, data.ID)
}

// movedItemOn reports an applied approve, close or retry. Resuming triage then would send a
// queued item back to idea and discard what the owner just decided.
func movedItemOn(data *domain.GuidanceRequestData) bool {
	var answers []domain.AskAnswer
	var effects []domain.AskEffectResult
	decodeAskColumn(data.ID, "ask_answers_json", data.AskAnswersJSON, &answers)
	decodeAskColumn(data.ID, "ask_effects_json", data.AskEffectsJSON, &effects)
	for i, e := range effects {
		if e.Status != domain.AskEffectApplied || i >= len(answers) || len(answers[i].Choices) == 0 {
			continue
		}
		switch answers[i].Choices[0] {
		case domain.ChoiceApprove, domain.ChoiceClose, domain.ChoiceRetry:
			return true
		}
	}
	return false
}

// askNote writes the answers out for the item's next session, which may not be the asker.
func askNote(data *domain.GuidanceRequestData, spec domain.AskSpec) string {
	var answers []domain.AskAnswer
	var effects []domain.AskEffectResult
	decodeAskColumn(data.ID, "ask_answers_json", data.AskAnswersJSON, &answers)
	decodeAskColumn(data.ID, "ask_effects_json", data.AskEffectsJSON, &effects)
	var b strings.Builder
	fmt.Fprintf(&b, "Questions answered (request %s): %q", data.ID, spec.Title)
	for i, q := range spec.Questions {
		if i >= len(answers) || i >= len(effects) {
			break
		}
		a := answers[i]
		values := make([]string, len(a.Choices))
		for j, c := range a.Choices {
			values[j] = choiceLabel(q, c)
		}
		if a.Text != "" {
			values = append(values, a.Text)
		}
		fmt.Fprintf(&b, "\n%d. %q → %q", i+1, q.Prompt, strings.Join(values, ", "))
		if a.Comment != "" {
			fmt.Fprintf(&b, " (comment: %q)", a.Comment)
		}
		if effects[i].Status != domain.AskEffectNone {
			fmt.Fprintf(&b, " [%s %s]", effects[i].Status, effects[i].Reason)
		}
	}
	return b.String()
}

func answersFromProto(in []*sessionv1.AskAnswer) []domain.AskAnswer {
	out := make([]domain.AskAnswer, len(in))
	for i, a := range in {
		out[i] = domain.AskAnswer{
			QuestionID: a.GetQuestionId(), Choices: a.GetChoices(), Text: a.GetText(), Comment: a.GetComment(),
		}
	}
	return out
}
