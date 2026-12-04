package instance

// actor.go routes Instance state changes through the session's actor mailbox (IAC Epics 3-4). The
// mailbox, its goroutine and the snapshot republish live in internal/record; this file keeps the
// instance-typed helpers around it.
//
//   - instanceState: capability token proving a closure runs inside an actor command.
//   - sendSyncValue/sendCtxValue/sendSyncErr/send: route a command through the mailbox,
//     or run it inline on the calling goroutine when the instance has no LiveInstance yet.
//   - LiveInstance.sendSync: synchronous send of a command that takes the *Instance (tests).

import (
	"context"

	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// command is a closure executed by the actor goroutine on the owning Instance.
type command func(i *Instance)

// instanceState is a capability token that proves a function is executing
// inside an actor command (or the nil-actor fallback path used by tests).
// Only constructed inside sendSyncErr/send/sendCtxValue closures — never copied out.
// Functions that accept *instanceState ("Locked" twins) access Instance fields
// directly without stateMutex.
type instanceState struct {
	inst *Instance
}

// callActor runs fn on the actor goroutine and returns its result. Before NewLiveInstance (or in
// tests) fn runs directly on the calling goroutine without locking. The cancellation contract is
// record.Call's.
func callActor[T any](callerCtx context.Context, i *Instance, fn func(*instanceState) (T, error)) (T, error) {
	return record.Do(callerCtx, &i.rec, func() (T, error) {
		return fn(&instanceState{inst: i})
	})
}

// sendSyncValue is callActor with no caller deadline: it blocks until the actor
// executes fn or the actor stops. Prefer it over sendSyncErr plus a captured
// variable whenever the command produces a result.
func sendSyncValue[T any](i *Instance, fn func(*instanceState) (T, error)) (T, error) {
	return callActor(context.Background(), i, fn)
}

// sendCtxValue is callActor bounded by ctx.
func sendCtxValue[T any](ctx context.Context, i *Instance, fn func(*instanceState) (T, error)) (T, error) {
	return callActor(ctx, i, fn)
}

// sendSyncErr enqueues fn on the actor mailbox and blocks until it executes.
// Without a mailbox (e.g. before NewLiveInstance, or in tests), fn runs
// directly on the calling goroutine without locking. fn must not write caller
// variables that the caller reads after sendSyncErr returns: on actor shutdown
// the call returns early while fn may still be running. Use sendSyncValue to
// return a result.
func (i *Instance) sendSyncErr(fn func(*instanceState) error) error {
	_, err := sendSyncValue(i, func(s *instanceState) (struct{}, error) {
		return struct{}{}, fn(s)
	})
	return err
}

// send enqueues fn on the actor mailbox in a fire-and-forget goroutine.
// Without a mailbox, fn runs directly on the calling goroutine.
// Used for callbacks that must not block the caller (e.g. PTY reader, tmux exit).
func (i *Instance) send(fn func(*instanceState)) {
	record.Post(&i.rec, func() { fn(&instanceState{inst: i}) })
}

// sendSync enqueues cmd on li's mailbox and blocks until the actor executes it. Returns the
// mailbox context's error if the actor has already stopped or stops while waiting. Used by tests.
// cmd must not write variables the caller reads after an early return; see record.Call.
func (li *LiveInstance) sendSync(cmd command) error {
	return record.SendSync(li.mb, func() { cmd(li.Instance) })
}
