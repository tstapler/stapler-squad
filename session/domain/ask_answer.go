package domain

import (
	"slices"
	"strings"
)

const (
	maxAskAnswerText = 4000
	maxAskComment    = 2000
)

// AskAnswer is the owner's answer to one question (ask_answers_json holds a list).
type AskAnswer struct {
	QuestionID string   `json:"question_id"`
	Choices    []string `json:"choices,omitempty"`
	Text       string   `json:"text,omitempty"`
	Comment    string   `json:"comment,omitempty"`
}

// AskEffectStatus is what became of one answer's effect.
type AskEffectStatus string

const (
	AskEffectNone    AskEffectStatus = "none" // the choice changes nothing
	AskEffectPending AskEffectStatus = "pending"
	AskEffectApplied AskEffectStatus = "applied"
	AskEffectRefused AskEffectStatus = "refused"
)

// IsValid reports whether s is one of the statuses above.
func (s AskEffectStatus) IsValid() bool {
	switch s {
	case AskEffectNone, AskEffectPending, AskEffectApplied, AskEffectRefused:
		return true
	}
	return false
}

// AskEffectResult is one entry of ask_effects_json.
type AskEffectResult struct {
	QuestionID string          `json:"question_id"`
	Status     AskEffectStatus `json:"status"`
	Reason     string          `json:"reason,omitempty"`
}

// ValidateAnswers checks that answers cover every question exactly once with
// values that question offers, and returns them in question order.
func (s AskSpec) ValidateAnswers(answers []AskAnswer) ([]AskAnswer, error) {
	byID := make(map[string]AskAnswer, len(answers))
	for _, a := range answers {
		if _, dup := byID[a.QuestionID]; dup {
			return nil, askErrorf("question %q is answered twice", a.QuestionID)
		}
		byID[a.QuestionID] = a
	}
	out := make([]AskAnswer, 0, len(s.Questions))
	for _, q := range s.Questions {
		a, ok := byID[q.ID]
		if !ok {
			return nil, askErrorf("question %q has no answer", q.ID)
		}
		if err := q.validateAnswer(a); err != nil {
			return nil, err
		}
		delete(byID, q.ID)
		out = append(out, a)
	}
	for id := range byID {
		return nil, askErrorf("no question %q", id)
	}
	return out, nil
}

func (q AskQuestion) validateAnswer(a AskAnswer) error {
	if len(a.Text) > maxAskAnswerText || len(a.Comment) > maxAskComment {
		return askErrorf("question %q: answer is too long", q.ID)
	}
	notNow := slices.Equal(a.Choices, []string{ChoiceNotNow})
	if q.Kind == AskKindText {
		hasText := strings.TrimSpace(a.Text) != ""
		if (hasText && len(a.Choices) == 0) || (!hasText && notNow) {
			return nil
		}
		return askErrorf("question %q: send text, or choose not_now", q.ID)
	}
	if a.Text != "" {
		return askErrorf("question %q: only a text question takes text", q.ID)
	}
	if len(a.Choices) == 0 || (len(a.Choices) > 1 && (q.Kind != AskKindMulti || slices.Contains(a.Choices, ChoiceNotNow))) {
		return askErrorf("question %q: wrong number of choices", q.ID)
	}
	for i, c := range a.Choices {
		if !q.offers(c) || slices.Contains(a.Choices[:i], c) {
			return askErrorf("question %q: %q is not one of its choices", q.ID, c)
		}
	}
	// Rejecting a plan requires a reason.
	if q.Kind == AskKindPlanReview && a.Choices[0] == ChoiceRevise && strings.TrimSpace(a.Comment) == "" {
		return askErrorf("question %q: say what to change in the comment", q.ID)
	}
	return nil
}
