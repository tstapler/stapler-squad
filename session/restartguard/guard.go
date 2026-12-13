// Package restartguard is the crash-loop breaker of one session: it records restarts and
// refuses further starts for a cooldown once too many fall inside the window.
// session/instance holds a Guard by value. It never imports session/instance or server.
package restartguard

import (
	"fmt"
	"time"

	"github.com/linkdata/deadlock"
	"github.com/tstapler/stapler-squad/log"
)

// Guard is one session's restart history. The zero value allows every start. The title
// arguments are read only when a message is built.
type Guard struct {
	mu     deadlock.Mutex
	count  int64
	recent []time.Time
	// until blocks further starts until this time; zero means no active cooldown.
	until time.Time
}

// Window and Threshold bound how many restarts are
// tolerated before Check starts refusing further Start() calls —
// see its doc comment for why this must actually block, not just log.
const (
	Window    = 5 * time.Minute
	Threshold = 5
)

// cooldown is how long Check blocks Start() once a
// storm is detected. Deliberately equal to Window: by the time
// the cooldown expires, every timestamp that tripped the breaker has also
// aged out of recent, so the next Start() call sees a clean
// slate instead of immediately re-tripping on stale entries.
const cooldown = Window

// Track records a restart timestamp and, when the session has
// restarted Threshold+ times within Window, arms a
// cooldown that Check enforces. Previously this only logged a
// warning ("restart storm detected") with nothing actually stopping the
// loop -- a session whose Start() keeps failing (e.g. a wedged tmux server)
// would retry forever, every retry forking real tmux subprocesses and
// driving the exact fork/exec-under-memory-pressure failures that caused
// the crash loop in the first place (see docs/bugs or the incident this
// fixes: titus-soaktest-followup hit 89+ restarts in under 90 minutes).
func (g *Guard) Track(title func() string) {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count++

	// Drop timestamps outside the window.
	cutoff := now.Add(-Window)
	kept := g.recent[:0]
	for _, t := range g.recent {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	g.recent = append(kept, now)

	if int64(len(g.recent)) >= Threshold {
		g.until = now.Add(cooldown)
		log.Warn("restart storm detected, possible crash loop -- blocking further restarts until cooldown expires",
			"session", title(), "count", len(g.recent), "window", Window.Seconds(),
			"total", g.count, "cooldownUntil", g.until)
	}
}

// Check reports whether Start() should be refused right now
// because Track armed a cooldown. Must be called before any real
// work in startLocked --the whole point is to short-circuit before
// forking tmux subprocesses, not after.
func (g *Guard) Check(title func() string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.until.IsZero() || time.Now().After(g.until) {
		return nil
	}
	return fmt.Errorf("refusing to start %q: %d+ restarts within %s (crash loop) -- cooldown until %s",
		title(), Threshold, Window, g.until.Format(time.RFC3339))
}
