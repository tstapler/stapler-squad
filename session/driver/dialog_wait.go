package driver

import (
	"context"
	"errors"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// dialogReportAfter is how long automated text may be refused before the operator is told.
const dialogReportAfter = 10 * time.Minute

// dialogWait tracks one piece of automated text that a dialog keeps from being sent.
type dialogWait struct {
	since    time.Time
	reported bool
}

// refused records a refusal and, once they have gone on too long, marks the session.
func (w *dialogWait) refused(inst *instance.Instance, what string) {
	if w.since.IsZero() {
		w.since = time.Now()
	}
	if !w.reported && time.Since(w.since) >= dialogReportAfter {
		instance.MarkSessionNeedsAttention(inst, what+": a dialog or approval is waiting")
		w.reported = true
	}
}

// promptState carries one automated message's dialog wait across ticks. typed means the
// text is in the composer and only Enter is owed.
type promptState struct {
	typed bool
	wait  dialogWait
}

// held records why err kept a message back. It reports false for an ordinary failure.
func (p *promptState) held(inst *instance.Instance, what string, err error) bool {
	withheld := errors.Is(err, writelease.ErrEnterWithheld)
	if !withheld && !errors.Is(err, writelease.ErrDialogPending) {
		return false
	}
	p.typed = p.typed || withheld
	p.wait.refused(inst, what)
	return true
}

// pressEnter submits a typed message without typing it again. done is true once nothing is
// owed, whether Enter was sent or a person dealt with the text.
func (p *promptState) pressEnter(ctx context.Context, inst *instance.Instance, typed string, writer, what string) (done bool) {
	lease, ok := inst.TryTerminalWriteLease(writer)
	if !ok {
		return false
	}
	err := writelease.SubmitPendingEnter(ctx, inst, lease, typed)
	if p.held(inst, what, err) || errors.Is(err, writelease.ErrLeaseBusy) {
		return false
	}
	if err != nil && !errors.Is(err, writelease.ErrNothingPending) {
		log.Warn("SessionDriver: could not submit typed text", "session", inst.Title, "err", err)
		instance.MarkSessionNeedsAttention(inst, what+": "+err.Error())
	}
	*p = promptState{}
	return true
}
