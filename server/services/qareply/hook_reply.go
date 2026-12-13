package qareply

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
)

// hook_reply.go is ADR-005 rung 1: when an AskUserQuestion PreToolUse hook fires
// for a question the operator already answered, the hook returns allow plus
// updatedInput.answers and Claude never draws the dialog. It is CLOSED until
// spike S1 is recorded as reviewed (spikeS1HookReplyPassed): every entry point
// asks flags.Answer(routeHookReply), which composes that constant.
//
// The wire shape is the one spike S1 measured: updatedInput echoes the
// questions unchanged and adds answers keyed by the full question text.

// HookReplyRows is the durable question store the hook answerer reads and marks.
type HookReplyRows interface {
	ListGuidanceByDelivery(ctx context.Context, route domain.DeliveryRoute, state domain.DeliveryState) ([]*domain.GuidanceRequestData, error)
	AnswerGuidanceRequest(ctx context.Context, id uuid.UUID, answer string) (bool, error)
	SetGuidanceDelivery(ctx context.Context, id uuid.UUID, route domain.DeliveryRoute, state domain.DeliveryState, addAttempts int) (bool, error)
}

// HookReplyResolver answers an AskUserQuestion hook from a pre-answered row.
type HookReplyResolver struct {
	rows  HookReplyRows
	flags AnswerFlags
	acks  questionkit.DeliverySink
}

// NewHookReplyResolver builds the answerer; a nil acks interface records no delivery.
func NewHookReplyResolver(rows HookReplyRows, flags AnswerFlags, acks questionkit.DeliverySink) *HookReplyResolver {
	return &HookReplyResolver{rows: rows, flags: flags, acks: acks}
}

// InlineActionEnabledForTest reports the inline-action flag the resolver was wired with.
func (r *HookReplyResolver) InlineActionEnabledForTest(decisionPoint string) bool {
	return r.flags.(interface{ Inline(string) bool }).Inline(decisionPoint)
}

// PreAnswer records answer on a still-open single-question row for a hook to
// serve later (a peer or agent answer that arrives before the dialog is asked).
// It reports false when the row was already answered or cancelled.
func (r *HookReplyResolver) PreAnswer(ctx context.Context, rowID, answer string) (bool, error) {
	id, err := uuid.Parse(rowID)
	if err != nil {
		return false, err
	}
	stored, err := r.rows.AnswerGuidanceRequest(ctx, id, answer)
	if err != nil || !stored {
		return false, err
	}
	return r.rows.SetGuidanceDelivery(ctx, id, domain.DeliveryRouteHookReply, domain.DeliveryStatePending, 0)
}

// Reply serves the oldest matching pre-answered row of the session.
func (r *HookReplyResolver) Reply(ctx context.Context, sessionUUID string, toolInput map[string]interface{}) *hookipc.HookOutput {
	if sessionUUID == "" || !r.flags.Answer(flagsvc.RouteHookReply) {
		return nil
	}
	asked := questionkit.ParseAskUserQuestion(toolInput)
	if !asked.Replyable {
		return nil
	}
	rows, err := r.rows.ListGuidanceByDelivery(ctx, domain.DeliveryRouteHookReply, domain.DeliveryStatePending)
	if err != nil {
		log.Warn("[HookReply] could not list pre-answered questions", "err", err)
		return nil
	}
	for _, row := range slices.Backward(rows) { // oldest first
		if out := r.serve(ctx, row, sessionUUID, asked, toolInput); out != nil {
			return out
		}
	}
	return nil
}

func (r *HookReplyResolver) serve(ctx context.Context, row *domain.GuidanceRequestData, sessionUUID string, asked questionkit.AskedQuestion, toolInput map[string]interface{}) *hookipc.HookOutput {
	if row.AnsweredAt == nil || row.CancelledAt != nil || (row.AskerSessionUUID != sessionUUID && row.SessionUUID != sessionUUID) {
		return nil
	}
	payload, err := domain.ParseQuestionPayload([]byte(row.QuestionsJSON))
	if err != nil {
		return nil
	}
	qs := payload.Questions()
	if len(qs) != 1 || qs[0].MultiSelect || qs[0].Text != asked.Question {
		return nil
	}
	answer, ok := labelStoredAs(asked.Labels, row.Answer)
	if !ok {
		return nil
	}
	key := rawQuestionText(toolInput)
	if key == "" {
		return nil
	}
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return nil
	}
	won, err := r.rows.SetGuidanceDelivery(ctx, id, domain.DeliveryRouteHookReply, domain.DeliveryStateSent, 1)
	if err != nil || !won {
		return nil // another hook took it, or the row moved: leave the dialog to the operator
	}
	if r.acks != nil {
		r.acks.Sent(questionkit.SentDelivery{RowID: row.ID, SessionUUID: sessionUUID, Route: domain.DeliveryRouteHookReply})
	}
	return hookAllowWithAnswers(toolInput, map[string]string{key: answer})
}

// labelStoredAs finds the asked label (sanitised, not redacted) that the stored
// answer was made from. Labels that store alike, such as two with different
// secrets, cannot be told apart, so the match must be unique.
func labelStoredAs(labels []string, stored string) (string, bool) {
	var found []string
	for _, l := range labels {
		if l == stored || questionkit.StoredAnswerForm(l) == stored {
			found = append(found, l)
		}
	}
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// rawQuestionText is the unmodified text of question 1: the answers object is
// keyed by it, not by the sanitized copy ParseAskUserQuestion returns.
func rawQuestionText(toolInput map[string]interface{}) string {
	qs, _ := toolInput["questions"].([]interface{})
	if len(qs) == 0 {
		return ""
	}
	first, _ := qs[0].(map[string]interface{})
	text, _ := first["question"].(string)
	return text
}

// hookAllowWithAnswers is the PreToolUse output that answers the dialog.
func hookAllowWithAnswers(toolInput map[string]interface{}, answers map[string]string) *hookipc.HookOutput {
	updated := make(map[string]any, len(toolInput)+1)
	for k, v := range toolInput {
		updated[k] = v
	}
	updated["answers"] = answers
	return &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
		HookEventName:      "PreToolUse",
		PermissionDecision: "allow",
		UpdatedInput:       updated,
	}}
}
