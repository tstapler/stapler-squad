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
	"github.com/tstapler/stapler-squad/server/services/auditkit"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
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

// With no audit line nothing is attempted, so single-digit and multi-key answers
// leave the row as it was.
func TestAnswerRouter_ShouldLeaveTheRowAlone_WhenTheAuditLogIsUnavailable(t *testing.T) {
	for name, answer := range map[string]func(e *routerEnv) (inst *instance.Instance, pm *replyPM, qid, label string){
		"single digit": func(e *routerEnv) (*instance.Instance, *replyPM, string, string) {
			inst, pm := e.addVisible("visible-no-audit")
			return inst, pm, e.hookRow(inst, colorDialog), replyColorLabel
		},
		"multi key": func(e *routerEnv) (*instance.Instance, *replyPM, string, string) {
			inst, pm := e.addTabbed("seq-no-audit", tabbedFrames(t))
			return inst, pm, e.twoQuestionRow(inst, false), redisAndAB
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRouterEnv(t)
			inst, pm, qid, label := answer(e)
			e.sink = nil

			_, err := e.router.ReplyToQuestion(e.localCtx(), notifyactions.QuestionAnswer{
				SessionID: inst.UUID, QuestionID: qid, OptionLabel: label, ReplyID: "r-" + uuid.NewString(),
			})

			assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
			assert.Empty(t, pm.writes())
			row := e.row(qid)
			assert.Empty(t, row.DeliveryState)
			assert.Zero(t, row.DeliveryAttempts)
		})
	}
}

// A reply that finds another prompt on screen releases the claim, so the next
// reply can still send; the row must follow it.
func TestAnswerRouter_ShouldRecordTheSecondReply_WhenAStalePromptReplyCameFirst(t *testing.T) {
	e := newRouterEnv(t)
	qid := e.hookRow(e.inst, colorDialog)
	shown := e.pm.dialog
	e.pm.dialog = "unrelated pane content\n❯ \n"
	first, err := e.reply(e.inst.UUID, qid, "2", "r-stale")
	require.NoError(t, err)
	require.Equal(t, sessionv1.ReplyOutcome_REPLY_OUTCOME_STALE_PROMPT, first.Outcome)
	require.Equal(t, domain.DeliveryStateStale, e.row(qid).DeliveryState)
	e.pm.dialog = shown
	e.clock.Advance(10 * time.Second)

	second, err := e.reply(e.inst.UUID, qid, "2", "r-sent")

	require.NoError(t, err)
	assert.Equal(t, sessionv1.ReplyOutcome_REPLY_OUTCOME_SENT, second.Outcome)
	assert.Equal(t, domain.DeliveryStateSent, e.row(qid).DeliveryState)
}

// A holder gives up long before its claim can lapse and let a second writer in.
func TestAttemptContext_ShouldEndWellBeforeTheClaimExpires(t *testing.T) {
	t.Parallel()
	ctx, cancel := attemptContext(context.Background(), 0)
	defer cancel()

	deadline, ok := ctx.Deadline()

	require.True(t, ok)
	assert.Positive(t, time.Until(deadline))
	assert.LessOrEqual(t, time.Until(deadline), questionkit.ClaimTTL/2)
}

// An attempt that dies while holding the claim may have reached the pane, so its
// claim is spent, not released.
func TestReply_ShouldSpendTheClaim_WhenTheAttemptPanics(t *testing.T) {
	e := newReplyEnv(t)
	e.svc.ports.AuditSink = func() *auditkit.AuditSink { panic("audit sink gone") }

	require.Panics(t, func() { _, _ = e.reply(e.inst.UUID, e.qid, "2", "r-panic") })

	assert.Zero(t, e.svc.PendingQuestions().Len(), "a claim left behind would block the question until a restart")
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
