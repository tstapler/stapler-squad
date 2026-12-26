package qareply

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/tmux"
)

func awaitSignal[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal(what)
		panic("unreachable")
	}
}

type answerReturn struct {
	res questionkit.ActionResult
	err error
}

// parkFirstAnswer holds the first answer in the human-active check, after it has
// been admitted and read the question.
func parkFirstAnswer(t *testing.T, e *routerEnv) (parked chan struct{}, resume func()) {
	t.Helper()
	parked, resumed := make(chan struct{}), make(chan struct{})
	resume = sync.OnceFunc(func() { close(resumed) })
	t.Cleanup(resume)
	var checks atomic.Int32
	e.router.guard = access.NewHumanActiveGuard(e.activity, func(context.Context, string) ([]tmux.ClientActivity, error) {
		if checks.Add(1) == 1 {
			close(parked)
			<-resumed
		}
		return nil, nil
	})
	return parked, resume
}

// Two answers with their own reply_ids overlap before either claims the
// question. The one that writes nothing must not decide the row's delivery state.
func TestAnswerRouter_ShouldKeepTheRowSent_WhenTwoAnswersOverlap(t *testing.T) {
	e := newRouterEnv(t)
	inst, pm := e.addVisible("visible-overlap")
	qid := e.hookRow(inst, colorDialog)
	parked, resume := parkFirstAnswer(t, e)
	ctx := e.localCtx()
	first := make(chan answerReturn, 1)
	go func() {
		res, err := e.router.ReplyToQuestion(ctx, notifyactions.QuestionAnswer{
			SessionID: inst.UUID, QuestionID: qid, OptionLabel: replyColorLabel, ReplyID: "r-" + uuid.NewString(),
		})
		first <- answerReturn{res, err}
	}()
	awaitSignal(t, parked, "the first answer never read the question")

	second := e.answer(inst, qid, replyColorLabel)
	resume()
	winner := awaitSignal(t, first, "the first answer never finished")

	assert.Equal(t, sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, second.Outcome)
	assert.Equal(t, detailAnswerInFlight, second.Detail)
	require.NoError(t, winner.err)
	assert.Equal(t, outApplied, winner.res.Outcome)
	assert.Equal(t, []string{"2"}, pm.writes())
	row := e.row(qid)
	assert.Equal(t, domain.DeliveryStateSent, row.DeliveryState)
	require.NotNil(t, row.AnsweredAt)
}

func TestAnswerRouter_ShouldRefuseASequenceAndLeaveTheRow_WhenTheQuestionIsBeingTyped(t *testing.T) {
	e := newRouterEnv(t)
	inst, pm := e.addTabbed("seq-overlap", tabbedFrames(t))
	qid := e.twoQuestionRow(inst, false)
	before := e.row(qid)
	done, ok := e.router.startTyping(qid)
	require.True(t, ok)
	defer done()

	res := e.answer(inst, qid, redisAndAB)

	assert.Equal(t, sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, res.Outcome)
	assert.Equal(t, detailAnswerInFlight, res.Detail)
	assert.Empty(t, pm.writes())
	after := e.row(qid)
	assert.Equal(t, before.DeliveryState, after.DeliveryState)
	assert.Equal(t, before.DeliveryAttempts, after.DeliveryAttempts)
}
