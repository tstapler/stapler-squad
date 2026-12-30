package guidance

import (
	"context"
	"encoding/json"
	"errors"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// SubmitAsk answers a batched ask. Not implemented until the submit path lands.
// +api: guidance-request:submit-ask
func (s *GuidanceRequestService) SubmitAsk(
	context.Context,
	*connect.Request[sessionv1.SubmitAskRequest],
) (*connect.Response[sessionv1.SubmitAskResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("SubmitAsk is not implemented yet"))
}

// setAskFields fills the batched-ask fields of a row with ask_version > 0. A column
// that does not parse is logged and left empty, so the row still lists.
func setAskFields(out *sessionv1.GuidanceRequest, d *domain.GuidanceRequestData) {
	if d.AskVersion == 0 {
		return
	}
	out.AskVersion = int32(d.AskVersion)
	spec, err := domain.ParseStoredAskSpec(d.AskSpecJSON, d.ContextJSON)
	if err != nil {
		log.Warn("[GuidanceRequest] unreadable ask spec", "id", d.ID, "error", err)
	} else {
		out.Ask = askToProto(spec)
	}
	var answers []domain.AskAnswer
	var effects []domain.AskEffectResult
	decodeAskColumn(d.ID, "ask_answers_json", d.AskAnswersJSON, &answers)
	decodeAskColumn(d.ID, "ask_effects_json", d.AskEffectsJSON, &effects)
	for _, a := range answers {
		out.AskAnswers = append(out.AskAnswers, &sessionv1.AskAnswer{
			QuestionId: a.QuestionID, Choices: a.Choices, Text: a.Text, Comment: a.Comment,
		})
	}
	for _, e := range effects {
		out.AskEffects = append(out.AskEffects, &sessionv1.AskEffectResult{
			QuestionId: e.QuestionID, Status: string(e.Status), Reason: e.Reason,
		})
	}
}

func decodeAskColumn(id, column, raw string, into any) {
	if raw == "" {
		return
	}
	if err := json.Unmarshal([]byte(raw), into); err != nil {
		log.Warn("[GuidanceRequest] unreadable ask column", "id", id, "column", column, "error", err)
	}
}

func askToProto(spec domain.AskSpec) *sessionv1.Ask {
	out := &sessionv1.Ask{
		Title:   spec.Title,
		Context: &sessionv1.AskContext{Markdown: spec.Context.Markdown, Diff: spec.Context.Diff, Links: spec.Context.Links},
	}
	for _, q := range spec.Questions {
		p := &sessionv1.AskQuestion{
			Id: q.ID, Kind: string(q.Kind), Prompt: q.Prompt, Why: q.Why,
			Evidence: q.Evidence, Recommended: q.Recommended,
		}
		if q.Criterion != nil {
			n := int32(*q.Criterion)
			p.Criterion = &n
		}
		for _, c := range q.Choices() {
			p.Choices = append(p.Choices, &sessionv1.AskChoice{
				Value: c.Value, Label: c.Label, Effect: c.Effect,
				Preselectable: domain.ChoicePreselectable(q.Kind, c.Value),
			})
		}
		out.Questions = append(out.Questions, p)
	}
	return out
}
