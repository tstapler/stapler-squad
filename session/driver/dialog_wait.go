package driver

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/claudehistory"
	"github.com/tstapler/stapler-squad/session/claudeproc"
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
	unsent     bool
	withheldAt time.Time
	wait       dialogWait
	// intoExistingConversation marks a continuation, which an existing conversation must not suppress.
	intoExistingConversation bool
}

// held records why err kept a message back. It reports false for an ordinary failure.
func (p *promptState) held(inst *instance.Instance, what string, err error) bool {
	if errors.Is(err, writelease.ErrEnterWithheld) {
		p.unsent = true
		p.withheldAt = time.Now()
		instance.ReportUnsentText(inst, what)
		return true
	}
	if !errors.Is(err, writelease.ErrDialogPending) {
		return false
	}
	p.wait.refused(inst, what)
	return true
}

// settleUnsentContinuation ends the wait on a continuation whose Enter was withheld, on a new
// user turn or after wait, so the rest of the driver loop runs. Nothing is typed and no delivery
// time is recorded.
func (a *driverAttempt) settleUnsentContinuation(ctx context.Context, inst *instance.Instance, wait time.Duration, now time.Time) {
	if !a.prompt.unsent || !a.prompt.intoExistingConversation {
		return
	}
	submitted := userTurnSince(ctx, inst.GetConversationUUID(), a.prompt.withheldAt)
	if !submitted && now.Sub(a.prompt.withheldAt) < wait {
		return
	}
	a.sentInitial = true
	a.startedAt = now
	// The composer may still hold the text, and a nudge's Enter would submit it.
	a.nudge.unsent = !submitted
}

// userTurnSince reports whether the conversation gained a typed user message after since.
func userTurnSince(ctx context.Context, conversationID string, since time.Time) bool {
	if conversationID == "" {
		return false
	}
	path, err := claudehistory.FindConversationFilePath(ctx, conversationID)
	if err != nil {
		return false
	}
	messages, err := claudeproc.ReadLastNMessagesFromFile(path, 20)
	if err != nil {
		return false
	}
	for _, m := range messages {
		// A tool result is a "user" entry with no text.
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" && m.Timestamp.After(since) {
			return true
		}
	}
	return false
}
