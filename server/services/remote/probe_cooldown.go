package remote

import (
	"sync"
	"time"
)

// DefaultProbeCooldown is the minimum gap between RPC-triggered probes of one saved command remote
// (ADR-002 item 8), so Test connection is not an unbounded process-spawn trigger.
const DefaultProbeCooldown = 10 * time.Second

// probeCooldown remembers when each remote was last probed. now is injectable so tests need no sleeps.
type probeCooldown struct {
	mu     sync.Mutex
	window time.Duration
	now    func() time.Time
	last   map[string]time.Time
}

func newProbeCooldown(window time.Duration, now func() time.Time) *probeCooldown {
	return &probeCooldown{window: window, now: now, last: map[string]time.Time{}}
}

// allow records a probe of name and reports whether it is outside the cooldown of the previous one.
func (c *probeCooldown) allow(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if prev, ok := c.last[name]; ok && now.Sub(prev) < c.window {
		return false
	}
	c.last[name] = now
	return true
}

// trustCooldownKey is the bucket of Trust, separate from Test connection's (the bare name).
func trustCooldownKey(name string) string { return name + "\x00trust" }

// reset clears name's Test connection record only; Trust keeps its own.
func (c *probeCooldown) reset(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, name)
}

// forget drops name's records, so a deleted remote recreated under the same name starts clean.
func (c *probeCooldown) forget(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, name)
	delete(c.last, trustCooldownKey(name))
}
