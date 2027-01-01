package driver

import (
	"errors"
	"time"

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
		why := "the screen could not be read or recognised, so nothing was typed"
		if inst.WaitingOnPerson() {
			why = "a dialog, approval or plan review is waiting"
		}
		instance.MarkSessionNeedsAttention(inst, what+": "+why)
		w.reported = true
	}
}

// promptState carries one automated message's dialog state across ticks. unsent means the
// text was typed but Enter was withheld; it is never retyped and Enter is never pressed.
type promptState struct {
	unsent bool
	wait   dialogWait
	// intoExistingConversation marks a continuation, which an existing conversation must not suppress.
	intoExistingConversation bool
}

// held records why err kept a message back. It reports false for an ordinary failure.
func (p *promptState) held(inst *instance.Instance, what string, err error) bool {
	if errors.Is(err, writelease.ErrEnterWithheld) {
		p.unsent = true
		instance.ReportUnsentText(inst, what)
		return true
	}
	if !errors.Is(err, writelease.ErrDialogPending) {
		return false
	}
	p.wait.refused(inst, what)
	return true
}
