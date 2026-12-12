package movetranscript

import (
	"context"
	"time"
)

// SummaryDeadline is how long quiesce waits for the handoff summary.
const SummaryDeadline = 20 * time.Second

// SummaryPort produces the handoff summary on the source before the fence. It is
// best effort: the move never depends on it.
type SummaryPort interface {
	Summarize(ctx context.Context) (string, error)
}

// SummaryResult is what quiesce records.
type SummaryResult struct {
	Text  string
	Ready bool
}

// GenerateSummary runs the port under deadline. It skips generation when the
// session has no conversation, and returns Ready=false on timeout, error or an
// empty summary; it never fails the move. The port runs in its own goroutine so a
// generator that ignores ctx cannot hold the caller past the deadline.
func GenerateSummary(ctx context.Context, p SummaryPort, hasConversation bool, deadline time.Duration) SummaryResult {
	if !hasConversation || p == nil {
		return SummaryResult{}
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	type outcome struct {
		text string
		err  error
	}
	done := make(chan outcome, 1)
	go func() {
		text, err := p.Summarize(ctx)
		done <- outcome{text, err}
	}()
	select {
	case o := <-done:
		if o.err != nil || o.text == "" {
			return SummaryResult{}
		}
		return SummaryResult{Text: o.text, Ready: true}
	case <-ctx.Done():
		return SummaryResult{}
	}
}
