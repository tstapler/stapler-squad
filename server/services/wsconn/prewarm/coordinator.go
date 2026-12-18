// Package prewarm coordinates the terminal prewarm path with real attaches: at most one prewarm per
// session, a process-wide cap on concurrent prewarms, and a back-off after a real attach.
package prewarm

import (
	"context"
	"sync"
	"time"
)

// AttachBackoff is how long after a real attach starts that a prewarm for the same session is refused.
const AttachBackoff = 5 * time.Second

// MaxSlots bounds concurrent prewarms process-wide; they bypass the attach limiter.
const MaxSlots = 2

// Coordinator is safe for concurrent use and its zero value is ready. Do not copy it after first use.
type Coordinator struct {
	mu       sync.Mutex
	inflight map[string]*inflight
	recent   map[string]time.Time // session -> when a real attach last started
	slots    int
	pruneAt  time.Time

	now func() time.Time // nil means time.Now (tests inject)
}

type inflight struct{ cancel context.CancelFunc }

func (c *Coordinator) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// TryAcquireSlot takes one of MaxSlots; ok is false when all are in use. release is idempotent.
func (c *Coordinator) TryAcquireSlot() (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.slots >= MaxSlots {
		return nil, false
	}
	c.slots++
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			c.slots--
			c.mu.Unlock()
		})
	}, true
}

// Register claims the session for a prewarm whose cancel a real attach will call. It refuses when a
// prewarm already runs for the session or a real attach started within AttachBackoff. The check and the
// claim share one critical section with NoteAttach, so an attach either finds this prewarm to cancel
// or is seen here: a registered prewarm is never left running past an attach that began after it.
// release is idempotent and removes only this registration.
func (c *Coordinator) Register(name string, cancel context.CancelFunc) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	if at, seen := c.recent[name]; seen {
		if now.Sub(at) < AttachBackoff {
			return nil, false
		}
		delete(c.recent, name)
	}
	if _, running := c.inflight[name]; running {
		return nil, false
	}
	if c.inflight == nil {
		c.inflight = make(map[string]*inflight)
	}
	mine := &inflight{cancel: cancel}
	c.inflight[name] = mine
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.inflight[name] == mine {
				delete(c.inflight, name)
			}
		})
	}, true
}

// NoteAttach is called by a real attach before it attaches: it stamps the session, cancels its running
// prewarm and keeps a later one from starting for AttachBackoff. Stamps older than AttachBackoff are pruned.
func (c *Coordinator) NoteAttach(name string) {
	c.mu.Lock()
	now := c.clock()
	c.pruneLocked(now)
	if c.recent == nil {
		c.recent = make(map[string]time.Time)
	}
	c.recent[name] = now
	var cancel context.CancelFunc
	if run, ok := c.inflight[name]; ok {
		cancel = run.cancel
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel() // outside the lock: a cancel func must never be able to re-enter the coordinator
	}
}

func (c *Coordinator) pruneLocked(now time.Time) {
	if now.Sub(c.pruneAt) < AttachBackoff {
		return
	}
	c.pruneAt = now
	for name, at := range c.recent {
		if now.Sub(at) >= AttachBackoff {
			delete(c.recent, name)
		}
	}
}

// Tracked reports how many back-off stamps are retained (tests and metrics).
func (c *Coordinator) Tracked() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.recent)
}
