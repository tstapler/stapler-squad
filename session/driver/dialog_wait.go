package driver

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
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
	// relaunchedAt is when a continuation's process started: a later user turn supersedes it.
	relaunchedAt time.Time
	turns        userTurnWatch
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

// newContinuationAttempt counts user turns from the relaunch, or from now without one.
func newContinuationAttempt(inst *instance.Instance, now time.Time) driverAttempt {
	since := inst.RelaunchedAt()
	if since.IsZero() {
		since = now
	}
	return driverAttempt{startedAt: now, prompt: promptState{intoExistingConversation: true, relaunchedAt: since}}
}

// continuationSuperseded skips a continuation once somebody has submitted a turn to the
// relaunched process. Nothing is typed or persisted as sent.
func (a *driverAttempt) continuationSuperseded(ctx context.Context, inst *instance.Instance, now time.Time) bool {
	p := &a.prompt
	if !p.intoExistingConversation || p.unsent || !p.turns.since(ctx, inst.GetConversationUUID(), p.relaunchedAt) {
		return false
	}
	log.Info("SessionDriver: a user turn followed the relaunch, skipping continuation", "session", inst.Title)
	a.skipSend(now)
	return true
}

// skipSend leaves the send phase. initialPromptSentAt is set in memory only: without it an
// early crash reads as completion and is not retried.
func (a *driverAttempt) skipSend(now time.Time) {
	a.sentInitial = true
	a.startedAt = now
	a.initialPromptSentAt = now
}

// settleUnsentContinuation ends the wait on a continuation whose Enter was withheld, on a new
// user turn or after wait, so the rest of the driver loop runs. Nothing is typed or persisted as
// sent.
func (a *driverAttempt) settleUnsentContinuation(ctx context.Context, inst *instance.Instance, wait time.Duration, now time.Time) {
	if !a.prompt.unsent || !a.prompt.intoExistingConversation {
		return
	}
	submitted := a.prompt.turns.since(ctx, inst.GetConversationUUID(), a.prompt.withheldAt)
	if !submitted && now.Sub(a.prompt.withheldAt) < wait {
		return
	}
	a.skipSend(now)
	a.prompt.unsent = !submitted
	// The composer may still hold the text, and a nudge's Enter would submit it.
	a.nudge.unsent = !submitted
}

// releaseSubmittedContinuation lifts the nudge hold that an expired wait left, once a user turn
// shows the composer was submitted. Nothing is typed.
func (a *driverAttempt) releaseSubmittedContinuation(ctx context.Context, inst *instance.Instance) {
	p := &a.prompt
	if !p.unsent || !p.intoExistingConversation || !p.turns.since(ctx, inst.GetConversationUUID(), p.withheldAt) {
		return
	}
	p.unsent = false
	a.nudge.unsent = false
}

// userTurnWatch looks for a typed user message, rereading the conversation only when it changes.
type userTurnWatch struct {
	size       int64
	modTime    time.Time
	checkedFor time.Time
}

// userTurnFirstRead is the first read's message count; it grows until the read reaches back past t.
const userTurnFirstRead = 200

// since reports whether the conversation gained a typed user message after t.
func (w *userTurnWatch) since(ctx context.Context, conversationID string, t time.Time) bool {
	if conversationID == "" {
		return false
	}
	path, err := claudehistory.FindConversationFilePath(ctx, conversationID)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || (info.Size() == w.size && info.ModTime().Equal(w.modTime) && t.Equal(w.checkedFor)) {
		return false
	}
	found, err := typedTurnAfter(path, t)
	if err != nil || found {
		return found
	}
	w.size, w.modTime, w.checkedFor = info.Size(), info.ModTime(), t
	return false
}

// typedTurnAfter reads the conversation backwards as far as t.
func typedTurnAfter(path string, t time.Time) (bool, error) {
	for n := userTurnFirstRead; ; n *= 4 {
		messages, err := claudeproc.ReadLastNMessagesFromFile(path, n)
		if err != nil {
			return false, err
		}
		for _, m := range messages {
			// A tool result is a "user" entry with no text.
			if m.Role == "user" && !m.Synthetic && strings.TrimSpace(m.Content) != "" && m.Timestamp.After(t) {
				return true, nil
			}
		}
		if len(messages) < n || !messages[0].Timestamp.After(t) {
			return false, nil
		}
	}
}
