package qareply

import (
	"context"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/panereply"
)

// pane_reply_delivery.go records the durable delivery state of a keystroke
// answer. Only the holder of the right to type calls it (the pending-question
// claim, or the write lease of a multi-key answer), so an attempt that writes
// nothing can never decide what the row says.

// beginDelivery marks the attempt pending on the question's durable row, if it has one.
func (c *PaneReplyCore) beginDelivery(ctx context.Context, questionID string) questionkit.DeliveryTrack {
	track := questionkit.BeginDelivery(ctx, c.rows, c.acks, questionID)
	track.Pending(ctx)
	return track
}

// finishDelivery records how a single-digit attempt ended. The context is
// detached: a caller that goes away must not leave a written digit unrecorded.
func (c *PaneReplyCore) finishDelivery(ctx context.Context, track questionkit.DeliveryTrack, in replyInput, dialog panereply.QuestionDialog, res questionkit.ReplyOutcomeResult) {
	result := mapReplyOutcomeValue(res.Outcome, res.RetryAfter)
	label := ""
	if i := int(in.digit - '1'); i >= 0 && i < len(dialog.Labels) {
		label = dialog.Labels[i]
	}
	track.Finish(context.WithoutCancel(ctx), result, res.Err, questionkit.SentDelivery{
		RowID: in.questionID, SessionUUID: in.sessionUUID, Dialog: dialog, Route: domain.DeliveryRouteLiveKeystroke,
		Indeterminate: result.Outcome == sessionv1.ActionOutcome_ACTION_OUTCOME_SEND_INDETERMINATE,
	}, label)
}

// finishSequenceDelivery is finishDelivery for a multi-key answer.
func (c *PaneReplyCore) finishSequenceDelivery(ctx context.Context, track questionkit.DeliveryTrack, in sequenceInput, out sequenceOutcome) {
	result := sequenceActionResult(out)
	track.Finish(context.WithoutCancel(ctx), result, out.Err, questionkit.SentDelivery{
		RowID: in.questionID, SessionUUID: in.sessionUUID, Route: domain.DeliveryRouteLiveKeystroke,
		Indeterminate: result.Outcome == sessionv1.ActionOutcome_ACTION_OUTCOME_SEND_INDETERMINATE,
		Matches:       in.matches,
	}, in.answer)
}
