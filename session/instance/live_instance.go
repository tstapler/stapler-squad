package instance

import (
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// LiveInstance is the actor-owning handle for a session. It wraps *Instance with
// lifecycle fields for the actor goroutine (IAC Epic 3). Supported construction
// paths from outside this package:
//   - Registry.Acquire(sessionID) — load-or-construct for an existing persisted session
//   - Registry.Register(inst)     — for brand-new sessions in CreateSession (R2.18a)
//   - NewLiveInstance(inst)       — direct wrap when the caller already holds *Instance
//
// The actor goroutine (record.Attach) is started by NewLiveInstance and exits when
// Stop()/StopActor() cancels its mailbox.
type LiveInstance struct {
	*Instance
	mb *record.Mailbox
}

// NewLiveInstance wraps an already-constructed *Instance in a LiveInstance and
// starts its actor goroutine. Use Registry.Acquire or Registry.Register where
// possible; call this directly only when the caller already holds a freshly-
// constructed *Instance (e.g. CreateSession, which builds its own via NewInstance
// and then passes it to Registry.Register).
func NewLiveInstance(inst *Instance) *LiveInstance { return newLiveInstance(inst, nil) }

// newLiveInstance builds the handle in the order that keeps every sender safe: the mailbox is bound
// to the record before the back-pointer is published, and the goroutine starts only after the
// back-pointer, so a sender that sees the LiveInstance always queues on a real mailbox and a
// command on the actor always sees LiveInstance(). between runs after the back-pointer store and
// before the goroutine starts (nil in production; tests use it to observe that window).
func newLiveInstance(inst *Instance, between func(*LiveInstance)) *LiveInstance {
	mb := record.NewMailbox()
	li := &LiveInstance{Instance: inst, mb: mb}
	record.Bind(&inst.rec, mb)
	inst.liveInstance.Store(li)
	if between != nil {
		between(li)
	}
	record.Attach(&inst.rec, mb)
	return li
}

// Stop signals this instance's actor to exit and waits for it to drain.
// Idempotent: safe to call multiple times; the second and subsequent calls return
// immediately once the first call's wait completes.
func (l *LiveInstance) Stop() { l.StopActor() }

// StopActor is the internal teardown called by Registry.release and ForceRelease.
// Cancels the actor's context and blocks until its goroutine exits. Safe to call multiple times.
func (l *LiveInstance) StopActor() { l.mb.Stop() }
