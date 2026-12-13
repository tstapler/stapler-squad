package record

import "context"

// actor.go routes a session's commands to its mailbox. It only forwards caller closures, so the
// captured-write gate (session/instance/actor_cancel_test.go) skips this one file in record.

// Bind publishes m as r's actor mailbox and then calls announce, which publishes whatever tells
// senders the actor exists: every sender that has seen the announcement therefore queues on m.
// Every sender loads m to choose between queueing and running inline. The owner calls Attach
// afterwards.
func Bind(r *Record, m *Mailbox, announce func()) {
	r.core.mb.Store(m)
	announce()
}

// Do runs fn on r's actor and returns its result, or runs it on the calling goroutine, without
// looking at callerCtx, when r has no mailbox. The cancellation contract is Call's.
func Do[T any](callerCtx context.Context, r *Record, fn func() (T, error)) (T, error) {
	m := r.core.mb.Load()
	if m == nil {
		return fn()
	}
	return Call(callerCtx, m, fn)
}

// Post runs fn on r's actor without blocking the caller, or inline when r has no mailbox.
func Post(r *Record, fn func()) {
	m := r.core.mb.Load()
	if m == nil {
		fn()
		return
	}
	Send(m, fn)
}
