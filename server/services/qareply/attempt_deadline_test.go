package qareply

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

// replyBounded sends one digit and fails the test if the call does not return:
// without the attempt deadline a stuck pane would hold it for as long as the pane is stuck.
func replyBounded(t *testing.T, e *routerEnv, qid, replyID string) *sessionv1.ReplyToPendingQuestionResponse {
	t.Helper()
	type result struct {
		resp *sessionv1.ReplyToPendingQuestionResponse
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := e.reply(e.inst.UUID, qid, "2", replyID)
		done <- result{resp, err}
	}()
	select {
	case r := <-done:
		require.NoError(t, r.err)
		return r.resp
	case <-time.After(10 * time.Second):
		t.Fatal("the attempt never gave up")
		return nil
	}
}

// The deadline fires before the digit is handed to the pane: nothing was typed,
// so the claim and the rate-limit token go back.
func TestRun_ShouldReleaseTheClaim_WhenTheAttemptDeadlineHitsBeforeTheByte(t *testing.T) {
	e := newRouterEnv(t)
	e.svc.attemptTimeout = 100 * time.Millisecond
	qid := e.hookRow(e.inst, colorDialog)
	unblock := make(chan struct{})
	release := sync.OnceFunc(func() { close(unblock) })
	t.Cleanup(release)
	e.controllerActive = func(*instance.Instance) bool { <-unblock; return true }

	resp := replyBounded(t, e, qid, "r-early")

	assert.Equal(t, sessionv1.ReplyOutcome_REPLY_OUTCOME_NOT_SENT, resp.Outcome)
	assert.Empty(t, e.pm.writes())
	_, offered := e.svc.PendingQuestions().Peek(questionkit.QuestionKey{SessionUUID: e.inst.UUID, QuestionID: qid})
	assert.True(t, offered, "the claim was released")
	token, _, ok := e.svc.limiters.reserve(e.inst.UUID)
	assert.True(t, ok, "the rate-limit token was given back")
	token.cancel()
	assert.Equal(t, domain.DeliveryStateFailed, e.row(qid).DeliveryState)
}

// The deadline fires while the write is inside the pane: the digit may have
// landed, so the claim is spent and the row is sent but unconfirmed.
func TestRun_ShouldSpendTheClaim_WhenTheAttemptDeadlineHitsAfterTheByte(t *testing.T) {
	e := newRouterEnv(t)
	e.svc.attemptTimeout = 400 * time.Millisecond
	qid := e.hookRow(e.inst, colorDialog)
	e.pm.gate, e.pm.entered = make(chan struct{}), make(chan struct{}, 2)
	release := sync.OnceFunc(func() { close(e.pm.gate) })
	t.Cleanup(release)

	resp := replyBounded(t, e, qid, "r-late")

	assert.Equal(t, sessionv1.ReplyOutcome_REPLY_OUTCOME_SEND_INDETERMINATE, resp.Outcome)
	assert.Zero(t, e.svc.PendingQuestions().Len(), "the claim was spent")
	assert.Equal(t, domain.DeliveryStateSent, e.row(qid).DeliveryState)
}

// The audit line names the option the operator picked, never a secret in it.
func TestAuditLine_ShouldNotCarryASecretInTheOptionLabel(t *testing.T) {
	e := newRouterEnv(t)
	secret := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	dialog := colorDialog
	dialog.Labels = []string{"Red", "use " + secret, "Blue"}
	id := e.register(e.inst, dialog)
	claim, res := e.svc.PendingQuestions().Claim(questionkit.QuestionKey{SessionUUID: e.inst.UUID, QuestionID: id})
	require.Equal(t, questionkit.ClaimOK, res)

	line := e.svc.paneReplyCore().auditLine(replyInput{sessionUUID: e.inst.UUID, questionID: id, digit: '2'}, claim, e.inst, access.SteerRequestFacts{})

	assert.NotContains(t, line.OptionLabel, secret)
	assert.Contains(t, line.OptionLabel, "use ")
}

func TestSequenceAuditLine_ShouldNotCarryASecretInTheSummary(t *testing.T) {
	e := newRouterEnv(t)
	secret := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

	line := e.svc.paneReplyCore().sequenceAuditLine(sequenceInput{summary: "use " + secret + " | B", question: "Q?"}, e.inst, access.SteerRequestFacts{})

	assert.NotContains(t, line.OptionLabel, secret)
	assert.Contains(t, line.OptionLabel, "use ")
}
