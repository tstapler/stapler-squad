package record

import (
	"context"
	"sync"
)

// mailboxCapacity is the buffered-channel capacity for each mailbox. 32 was chosen per ADR-027: it
// absorbs short bursts without back-pressure while keeping per-instance memory negligible.
const mailboxCapacity = 32

// Mailbox is a session's actor queue: commands run one at a time on a goroutine started by Attach,
// and the snapshot is republished after each one. The owner builds it with NewMailbox, publishes
// it where senders can find it, then calls Attach; a command enqueued before Attach waits in the
// buffer, so no sender can observe a half-built actor.
type Mailbox struct {
	ch        chan func()
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once
}

// NewMailbox returns a mailbox whose goroutine is not running yet.
func NewMailbox() *Mailbox {
	ctx, cancel := context.WithCancel(context.Background())
	return &Mailbox{ch: make(chan func(), mailboxCapacity), ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

// Err reports the mailbox context's error: non-nil once the actor was stopped or cancelled.
func (m *Mailbox) Err() error { return m.ctx.Err() }

// Pending is the number of enqueued commands the actor has not taken yet.
func (m *Mailbox) Pending() int { return len(m.ch) }

// Cancel signals the actor to exit without waiting for it (Stop waits).
func (m *Mailbox) Cancel() { m.cancel() }

// Stop cancels the actor and blocks until its goroutine exits. Idempotent.
func (m *Mailbox) Stop() {
	m.closeOnce.Do(func() {
		m.cancel()
		<-m.done
	})
}

// Attach publishes r's first snapshot and starts the actor goroutine for m. The post-command
// rebuild takes the instance read lock around BuildSnapshot: actor commands rely on goroutine
// confinement and take no lock, but a handful of legacy setters (MarkViewed, ForceStatus and the
// like) mutate fields directly under the write lock from other goroutines, and BuildSnapshot reads
// every mutable field in one pass. Caught by -race through a concurrent MarkViewed/ForceStatus during
// CreateSession.
func Attach(r *Record, m *Mailbox) {
	publish(r)
	go run(r, m)
}

func publish(r *Record) {
	r.core.mu.RLock()
	snap := BuildSnapshot(r)
	r.core.snapshot.Store(snap)
	r.core.mu.RUnlock()
}

func run(r *Record, m *Mailbox) {
	defer close(m.done)
	for {
		select {
		case <-m.ctx.Done():
			return
		case cmd := <-m.ch:
			cmd()
			publish(r)
		}
	}
}

// actorReply carries a command's result from the actor goroutine back to the waiting caller. It
// travels through a buffered channel, so the caller never aliases memory the still-running command
// writes.
type actorReply[T any] struct {
	val T
	err error
}

// Call runs fn on m's actor goroutine and returns its result. A done or cancelled mailbox context or
// caller context returns the zero value and that context's error at once; if the command was
// already enqueued it may still run, so a context error means "outcome unknown", not "not applied".
// A caller that wants fn's results must take them from the return value: assigning to a captured
// variable and reading it after an early return races with the actor's write. callerCtx may be
// context.Background().
func Call[T any](callerCtx context.Context, m *Mailbox, fn func() (T, error)) (T, error) {
	var zero T
	// A select over a buffered mailbox and ctx.Done() picks randomly when both are ready, so check
	// first: otherwise a send to a stopped actor can enqueue and report success.
	if err := m.ctx.Err(); err != nil {
		return zero, err
	}
	if err := callerCtx.Err(); err != nil {
		return zero, err
	}
	reply := make(chan actorReply[T], 1)
	cmd := func() {
		v, err := fn()
		reply <- actorReply[T]{val: v, err: err}
	}
	select {
	case <-m.ctx.Done():
		return zero, m.ctx.Err()
	case <-callerCtx.Done():
		return zero, callerCtx.Err()
	case m.ch <- cmd:
	}
	select {
	case <-m.ctx.Done():
		return zero, m.ctx.Err()
	case <-callerCtx.Done():
		return zero, callerCtx.Err()
	case r := <-reply:
		return r.val, r.err
	}
}

// Send enqueues fn without blocking the caller: the enqueue happens on its own goroutine and is
// dropped if the actor stops first. Used for callbacks that must not block (PTY reader, tmux exit).
func Send(m *Mailbox, fn func()) {
	go func() {
		select {
		case <-m.ctx.Done():
		case m.ch <- fn:
		}
	}()
}

// SendSync enqueues cmd and blocks until the actor has executed it, or returns the mailbox
// context's error if the actor is stopped or stops while waiting. cmd must not write variables the
// caller reads after an early return; see Call.
func SendSync(m *Mailbox, cmd func()) error {
	if err := m.ctx.Err(); err != nil {
		return err
	}
	reply := make(chan struct{}, 1)
	wrapped := func() { cmd(); close(reply) }
	select {
	case <-m.ctx.Done():
		return m.ctx.Err()
	case m.ch <- wrapped:
	}
	select {
	case <-m.ctx.Done():
		return m.ctx.Err()
	case <-reply:
		return nil
	}
}
