package qareply

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/session/domain"
)

// A direct ReplyToPendingQuestion claims the question while a notification
// answer is between reading it and claiming it. One digit is written, and the
// row must say so.
func TestAnswerRouter_ShouldKeepTheRowSent_WhenADirectReplyClaimsFirst(t *testing.T) {
	e := newRouterEnv(t)
	qid := e.hookRow(e.inst, colorDialog)
	routed := e.router.hidden
	e.router.hidden = func(ctx context.Context, req *connect.Request[sessionv1.ReplyToPendingQuestionRequest]) (*connect.Response[sessionv1.ReplyToPendingQuestionResponse], error) {
		direct, err := e.reply(e.inst.UUID, qid, "2", "r-direct")
		require.NoError(t, err)
		require.Equal(t, sessionv1.ReplyOutcome_REPLY_OUTCOME_SENT, direct.Outcome)
		e.clock.Advance(10 * time.Second) // past the per-session reply interval
		return routed(ctx, req)
	}

	res := e.answer(e.inst, qid, replyColorLabel)

	assert.Equal(t, outStale, res.Outcome)
	assert.Equal(t, []string{"2"}, e.pm.writes())
	row := e.row(qid)
	assert.Equal(t, domain.DeliveryStateSent, row.DeliveryState)
	assert.Equal(t, 1, row.DeliveryAttempts)
	assert.Equal(t, replyColorLabel, row.Answer)
}

// An attempt that holds the claim but cannot be audited must not stay "pending".
func TestAnswerRouter_ShouldRecordDeliveryFailed_WhenTheAuditLogIsUnavailable(t *testing.T) {
	e := newRouterEnv(t)
	inst, pm := e.addVisible("visible-no-audit")
	qid := e.hookRow(inst, colorDialog)
	e.sink = nil

	_, err := e.router.ReplyToQuestion(e.localCtx(), notifyactions.QuestionAnswer{
		SessionID: inst.UUID, QuestionID: qid, OptionLabel: replyColorLabel, ReplyID: "r-" + uuid.NewString(),
	})

	assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	assert.Empty(t, pm.writes())
	assert.Equal(t, domain.DeliveryStateFailed, e.row(qid).DeliveryState)
}

// "Retry anyway" declares a sent row failed, so it must not run while another
// attempt on the question is in progress.
func TestAnswerRouter_ShouldLeaveASentRowAlone_WhenAConfirmedRetryOverlapsAnotherAttempt(t *testing.T) {
	e := newRouterEnv(t)
	inst, pm := e.addVisible("visible-confirm-overlap")
	qid := e.hookRow(inst, colorDialog)
	pm.keepOpen = true
	require.Equal(t, sessionv1.ActionOutcome_ACTION_OUTCOME_SEND_INDETERMINATE, e.answer(inst, qid, replyColorLabel).Outcome)
	require.Equal(t, domain.DeliveryStateSent, e.row(qid).DeliveryState)
	e.clock.Advance(10 * time.Second)
	done, ok := e.router.startTyping(qid)
	require.True(t, ok)
	defer done()

	res, err := e.router.ReplyToQuestion(e.localCtx(), notifyactions.QuestionAnswer{
		SessionID: inst.UUID, QuestionID: qid, OptionLabel: replyColorLabel, ReplyID: "r-" + uuid.NewString(), Confirm: true,
	})

	require.NoError(t, err)
	assert.Equal(t, sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, res.Outcome)
	assert.Equal(t, detailAnswerInFlight, res.Detail)
	assert.Equal(t, domain.DeliveryStateSent, e.row(qid).DeliveryState)
	assert.Len(t, pm.writes(), 1)
}
