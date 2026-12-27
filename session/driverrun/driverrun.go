// Package driverrun owns the single session-driver slot of a session: claiming it, the stop
// signal, retry continuations and the join. session/instance holds a State by value and
// hands out a Driver view from Driver(). It never imports session/instance or server.
package driverrun

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/internal/syncutil"
	"github.com/tstapler/stapler-squad/log"
)

// Host is what driverrun reads from the session that owns the slot.
type Host interface {
	// Title names the session in log lines.
	Title() string
	// JoinTimeout bounds Join.
	JoinTimeout() time.Duration
}

// stopper carries the stop signal for one driver run (including any retry continuations of
// that same run, which reuse it). once guards against a racing double-close if Stop is
// called concurrently.
//
// It deliberately has no `done` channel: one closed by the original run's goroutine let Stop
// return while a retry continuation was still alive. State.wg (Add/Done'd across the initial
// run and every continuation) is the join point; see Stop and Join.
type stopper struct {
	stop chan struct{}
	once sync.Once
}

// State is one session's driver slot, held by value on the session. The zero value is a free
// slot.
type State struct {
	// running tracks whether a driver goroutine is active, guarded by CompareAndSwap.
	running atomic.Bool
	// stopper is the stop signal of the current run, if one was ever started.
	stopper atomic.Pointer[stopper]
	// mu serializes access to running/stopper/destroyed as one unit. Without it, session
	// creation's async goroutine can call Begin *after* a fast-following delete already ran
	// Stop and found no stopper, orphaning a goroutine nothing will ever signal.
	mu sync.Mutex
	// destroyed is set by Stop under mu and checked by Begin under the same lock: after
	// Stop, no later Begin may start a driver however late it arrives.
	destroyed bool
	// goroutines counts live driver goroutines (the initial one plus any continuation) so
	// running clears only when the last one exits. Guarded by mu.
	goroutines int
	// wg tracks the driver goroutines so Stop and Join can wait for them.
	wg sync.WaitGroup
}

// View binds s to the session it belongs to.
func (s *State) View(host Host) Driver {
	return Driver{state: s, host: host}
}

// Driver is the driver-slot operations of one session. It is a view: copies share the same State.
type Driver struct {
	state *State
	host  Host
}

// ErrDestroyed and ErrRunning are Begin's two refusals, kept distinct so the caller logs a
// different message for each.
var (
	ErrDestroyed = errors.New("session driver: instance destroyed")
	ErrRunning   = errors.New("session driver: already running")
)

// Begin claims the single driver slot and returns the stop channel the new goroutine must
// watch. It refuses with ErrDestroyed once Stop ran and ErrRunning while a driver is live.
// A successful call must be paired with Finish.
func (d Driver) Begin() (<-chan struct{}, error) {
	s := d.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.destroyed {
		return nil, ErrDestroyed
	}
	if !s.running.CompareAndSwap(false, true) {
		return nil, ErrRunning
	}
	s.goroutines++
	run := &stopper{stop: make(chan struct{})}
	// Add(1) must happen before the stopper is published (and before mu is released): Stop
	// reads the stopper under mu and, if non-nil, immediately calls wg.Wait() outside the
	// lock. Storing the stopper before Add(1) would let that Wait() race the
	// not-yet-executed Add — sync.WaitGroup forbids Add and Wait running concurrently
	// without a happens-before edge. Adding under the same critical section as the Store
	// makes the mutex provide that ordering.
	s.wg.Add(1)
	s.stopper.Store(run)
	return run.stop, nil
}

// Finish ends a driver goroutine started by Begin or RegisterContinuation: it clears running
// when it was the last one, then releases the join WaitGroup (that order, so a waiter sees
// the cleared flag).
func (d Driver) Finish() {
	defer d.state.wg.Done()
	d.state.goroutineExited()
}

// Running reports whether a driver goroutine is live.
func (d Driver) Running() bool { return d.state.running.Load() }

// RegisterContinuation registers a continuation driver goroutine spawned by a retry restart
// and returns the stop channel it must run with; it pairs with Finish. It refuses (ok=false)
// once Stop has run, and does wg.Add(1) under mu so it cannot race Stop's Wait — the same
// ordering Begin relies on.
func (d Driver) RegisterContinuation(stop <-chan struct{}) (driverStop <-chan struct{}, ok bool) {
	s := d.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.destroyed {
		return nil, false
	}
	driverStop = stop
	if driverStop == nil {
		if existing := s.stopper.Load(); existing != nil {
			driverStop = existing.stop
		} else {
			run := &stopper{stop: make(chan struct{})}
			s.stopper.Store(run)
			driverStop = run.stop
		}
	}
	s.goroutines++
	s.running.Store(true)
	s.wg.Add(1)
	return driverStop, true
}

// goroutineExited clears running only when the last driver goroutine exits: a driver that
// handed off to a continuation must not mark the session driverless while it still runs.
func (s *State) goroutineExited() {
	s.mu.Lock()
	s.goroutines--
	if s.goroutines <= 0 {
		s.goroutines = 0
		s.running.Store(false)
	}
	s.mu.Unlock()
}

// StopTimeout bounds how long Stop blocks waiting for a running driver goroutine to observe
// the stop signal and exit. The driver loop derives a context.Context from stop and polls
// with it, so closing stop cancels an in-flight pane capture subprocess directly rather than
// waiting for it to finish. It stays above execGateAcquireTimeout (5s,
// session/tmux/exec_gate.go) as a margin for process teardown after cancellation.
const StopTimeout = 6 * time.Second

// Stop signals a running driver to exit at its next poll tick, and blocks up to StopTimeout
// for it — and any retry continuation of it — to do so, so no driver goroutine survives the
// session's destroy and keeps polling the pane (which loads config through the tmux exec
// gate, using whatever STAPLER_SQUAD_TEST_DIR a later test has set process-wide). It also
// marks the slot destroyed (under mu, alongside the stopper read) so a Begin still in flight,
// or arriving later, can never start a driver. A no-op beyond that mark if none was started.
//
// It waits on the WaitGroup rather than a per-run "done" channel, so it can't return early
// while a retry goroutine spawned after the stop signal is still running; see Join.
func (d Driver) Stop() {
	s := d.state
	s.mu.Lock()
	s.destroyed = true
	run := s.stopper.Load()
	s.mu.Unlock()
	if run == nil {
		return
	}
	run.once.Do(func() { close(run.stop) })
	if !syncutil.WaitWithTimeout(&s.wg, StopTimeout) {
		log.Warn("SessionDriver: timed out waiting for driver goroutine to stop",
			"session", d.host.Title(),
		)
	}
}

// Join waits for any in-flight driver goroutine (including a retry restart) to exit, up to
// the host's JoinTimeout. Tests should call this before relying on t.TempDir() cleanup,
// since a driver goroutine can otherwise outlive the temp dir it was launched against.
func (d Driver) Join() {
	timeout := d.host.JoinTimeout()
	if !syncutil.WaitWithTimeout(&d.state.wg, timeout) {
		log.Warn("JoinSessionDriver: driver goroutine did not exit within timeout; it may still be running",
			"session", d.host.Title(), "timeout", timeout)
	}
}

// Goroutines returns the live driver goroutine count, for tests.
func (d Driver) Goroutines() int {
	d.state.mu.Lock()
	defer d.state.mu.Unlock()
	return d.state.goroutines
}
