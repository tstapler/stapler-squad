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
	"github.com/tstapler/stapler-squad/session/instance"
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

// overlap holds one answer just after it has read the question (parked in the
// human-active check) and a second one while it types.
type overlap struct {
	peeked, typing       chan struct{}
	resume, finishTyping func()
}

func parkAnswers(t *testing.T, e *routerEnv) overlap {
	t.Helper()
	o := overlap{peeked: make(chan struct{}), typing: make(chan struct{})}
	resumed, finished := make(chan struct{}), make(chan struct{})
	o.resume = sync.OnceFunc(func() { close(resumed) })
	o.finishTyping = sync.OnceFunc(func() { close(finished) })
	t.Cleanup(func() { o.resume(); o.finishTyping() })
	var checks atomic.Int32
	e.router.guard = access.NewHumanActiveGuard(e.activity, func(context.Context, string) ([]tmux.ClientActivity, error) {
		if checks.Add(1) == 1 {
			close(o.peeked)
			<-resumed
		}
		return nil, nil
	})
	e.controllerActive = func(*instance.Instance) bool {
		close(o.typing)
		<-finished
		return true
	}
	return o
}

// Two answers with their own reply_ids both read the question before either
// claims it. The one that writes nothing must not decide the row's delivery state.
func TestAnswerRouter_ShouldKeepTheRowSent_WhenTwoAnswersOverlap(t *testing.T) {
	e := newRouterEnv(t)
	inst, pm := e.addVisible("visible-overlap")
	qid := e.hookRow(inst, colorDialog)
	o := parkAnswers(t, e)
	ctx := e.localCtx()
	start := func() chan answerReturn {
		ch := make(chan answerReturn, 1)
		go func() {
			res, err := e.router.ReplyToQuestion(ctx, notifyactions.QuestionAnswer{
				SessionID: inst.UUID, QuestionID: qid, OptionLabel: replyColorLabel, ReplyID: "r-" + uuid.NewString(),
			})
			ch <- answerReturn{res, err}
		}()
		return ch
	}

	early := start()
	awaitSignal(t, o.peeked, "the first call never read the question")
	late := start()
	awaitSignal(t, o.typing, "the second call never reached the pane")
	o.resume()
	loser := awaitSignal(t, early, "the losing answer never returned")
	o.finishTyping()
	winner := awaitSignal(t, late, "the typing answer never finished")

	require.NoError(t, loser.err)
	assert.Equal(t, sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, loser.res.Outcome)
	assert.Equal(t, detailAnswerInFlight, loser.res.Detail)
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
