package domain

import "fmt"

// AskKind is the kind of one question in a batched ask.
type AskKind string

const (
	AskKindSingle          AskKind = "single"
	AskKindMulti           AskKind = "multi"
	AskKindText            AskKind = "text"
	AskKindWaiveCriterion  AskKind = "waive_criterion"
	AskKindPlanReview      AskKind = "plan_review"
	AskKindItemDisposition AskKind = "item_disposition"
)

// IsValid reports whether k is a known kind.
func (k AskKind) IsValid() bool {
	switch k {
	case AskKindSingle, AskKindMulti, AskKindText, AskKindWaiveCriterion, AskKindPlanReview, AskKindItemDisposition:
		return true
	}
	return false
}

// HasServerChoices reports a kind whose choices, labels and effects the server
// writes: the agent sends none, and it needs a resolved target and an item.
func (k AskKind) HasServerChoices() bool {
	return k == AskKindWaiveCriterion || k == AskKindPlanReview || k == AskKindItemDisposition
}

// Choice values of the server-written kinds. ChoiceNotNow is offered on every kind.
const (
	ChoiceWaive   = "waive"
	ChoiceKeep    = "keep"
	ChoiceApprove = "approve"
	ChoiceRevise  = "revise"
	ChoiceClose   = "close"
	ChoiceRetry   = "retry"
	ChoiceNotNow  = "not_now"
)

// AskChoice is one selectable answer. Effect is the sentence saying what picking
// it does; it is empty for agent-written options, which change nothing.
type AskChoice struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Effect string `json:"effect,omitempty"`
}

// ChoicePreselectable reports whether a recommendation may be preselected or
// bulk-accepted: never for waive, approve or close (plan decision D3).
func ChoicePreselectable(kind AskKind, value string) bool {
	if !kind.HasServerChoices() {
		return true
	}
	return value != ChoiceWaive && value != ChoiceApprove && value != ChoiceClose
}

// ChoiceHasEffect reports whether picking value changes stored state.
func ChoiceHasEffect(kind AskKind, value string) bool {
	return kind.HasServerChoices() && value != ChoiceNotNow
}

// Choices returns the question's answers with server-written labels and effect lines.
func (q AskQuestion) Choices() []AskChoice {
	notNow := AskChoice{Value: ChoiceNotNow, Label: "Not now", Effect: "Nothing changes."}
	switch q.Kind {
	case AskKindWaiveCriterion:
		n := 0
		if q.Criterion != nil {
			n = CriterionNumber(*q.Criterion)
		}
		return []AskChoice{
			{ChoiceWaive, "Waive", fmt.Sprintf("Criterion %d is waived and no longer blocks completion.", n)},
			{ChoiceKeep, "Keep", fmt.Sprintf("Criterion %d stays required and is not asked about again while its text is unchanged.", n)},
			notNow,
		}
	case AskKindPlanReview:
		return []AskChoice{
			{ChoiceApprove, "Approve plan", "The plan is approved and work can start."},
			{ChoiceRevise, "Send back", "The plan is rejected with your comment."},
			notNow,
		}
	case AskKindItemDisposition:
		return []AskChoice{
			{ChoiceClose, "Close item", "The item is closed without further work."},
			{ChoiceRetry, "Retry", "Work on the item is started again."},
			notNow,
		}
	default:
		out := make([]AskChoice, 0, len(q.Options)+1)
		for _, o := range q.Options {
			out = append(out, AskChoice{Value: o, Label: o})
		}
		notNow.Effect = ""
		return append(out, notNow)
	}
}

func (q AskQuestion) offers(value string) bool {
	for _, c := range q.Choices() {
		if c.Value == value {
			return true
		}
	}
	return false
}
