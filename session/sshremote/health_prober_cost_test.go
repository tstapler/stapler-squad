package sshremote

import (
	"context"
	"errors"
	"io"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/tstapler/stapler-squad/session/tmux"
)

// fakeProberClock is a manually advanced proberClock: no timer fires unless the test says so.
type fakeProberClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeProberTimer
}

type fakeProberTimer struct {
	clock    *fakeProberClock
	deadline time.Time
	ch       chan time.Time
	fn       func()
	done     bool
}

func newFakeProberClock() *fakeProberClock {
	return &fakeProberClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeProberClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeProberClock) add(d time.Duration, fn func()) *fakeProberTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeProberTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1), fn: fn}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeProberClock) NewTimer(d time.Duration) proberTimer            { return c.add(d, nil) }
func (c *fakeProberClock) AfterFunc(d time.Duration, f func()) proberTimer { return c.add(d, f) }

func (t *fakeProberTimer) C() <-chan time.Time { return t.ch }

func (t *fakeProberTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

// earliest returns the soonest pending timer without removing it.
func (c *fakeProberClock) earliest() *fakeProberTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	var best *fakeProberTimer
	for _, t := range c.timers {
		if !t.done && (best == nil || t.deadline.Before(best.deadline)) {
			best = t
		}
	}
	return best
}

// fire moves the clock to t's deadline and delivers it.
func (c *fakeProberClock) fire(t *fakeProberTimer) {
	c.mu.Lock()
	if t.done {
		c.mu.Unlock()
		return
	}
	t.done = true
	if t.deadline.After(c.now) {
		c.now = t.deadline
	}
	now := c.now
	c.mu.Unlock()
	if t.fn != nil {
		t.fn()
		return
	}
	t.ch <- now
}

func (c *fakeProberClock) setNow(n time.Time) {
	c.mu.Lock()
	c.now = n
	c.mu.Unlock()
}

// costTransport is the counting helper standing in for a wrapper process: every Run is one start.
type costTransport struct {
	clock *fakeProberClock

	mu       sync.Mutex
	startAt  []time.Time
	failFor  int // fail the first failFor runs; negative fails forever
	hang     bool
	inflight int
	maxLive  int

	blocked atomic.Int32 // probes currently parked waiting on ctx
	runErr  error
}

func (t *costTransport) Run(ctx context.Context, _, _ string, _ ...string) ([]byte, error) {
	t.mu.Lock()
	t.startAt = append(t.startAt, t.clock.Now())
	n := len(t.startAt)
	t.inflight++
	t.maxLive = max(t.maxLive, t.inflight)
	hang := t.hang
	fail := t.failFor < 0 || n <= t.failFor
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.inflight--
		t.mu.Unlock()
	}()

	if hang {
		t.blocked.Add(1)
		defer t.blocked.Add(-1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if fail {
		return nil, t.runErr
	}
	return nil, nil
}

func (t *costTransport) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("unused")
}
func (t *costTransport) IsRemote() bool              { return true }
func (t *costTransport) Reconnects() <-chan struct{} { return nil }

func (t *costTransport) starts() []time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]time.Time(nil), t.startAt...)
}

var _ tmux.CommandRunner = (*costTransport)(nil)

type costHarness struct {
	t      *testing.T
	clock  *fakeProberClock
	tr     *costTransport
	prober *RemoteHealthProber
	parked atomic.Bool
	hooked atomic.Int64
}

// newCostHarness starts a prober over a counting transport on a fake clock. policy nil means a
// direct remote (fixed 15 s interval, no cost control).
func newCostHarness(t *testing.T, policy *CostPolicy, tr *costTransport, extra ...RemoteHealthProberOption) *costHarness {
	t.Helper()
	clock := newFakeProberClock()
	tr.clock = clock
	if tr.runErr == nil {
		tr.runErr = errors.New("wrapper exited 1")
	}
	h := &costHarness{t: t, clock: clock, tr: tr}
	opts := []RemoteHealthProberOption{WithProcessStartHook(func() { h.hooked.Add(1) })}
	if policy != nil {
		opts = append(opts, WithCostPolicy(*policy))
	}
	opts = append(opts, extra...)
	p, err := NewRemoteHealthProber(tr, "r", newFakeHealthPublisher(), opts...)
	if err != nil {
		t.Fatalf("NewRemoteHealthProber: %v", err)
	}
	p.clock = clock
	p.onParked = func() { h.parked.Store(true) }
	h.prober = p
	p.Start(context.Background())
	t.Cleanup(p.Stop)
	h.waitSettled()
	return h
}

// waitSettled spins (no sleeping) until the loop is parked on its next tick or a probe is blocked on its ctx.
func (h *costHarness) waitSettled() {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !h.parked.Load() && h.tr.blocked.Load() <= 0 {
		if time.Now().After(deadline) {
			h.t.Fatal("prober never settled")
		}
		runtime.Gosched()
	}
}

// advance moves the fake clock forward by d, firing every timer that comes due in order.
func (h *costHarness) advance(d time.Duration) {
	h.t.Helper()
	target := h.clock.Now().Add(d)
	for {
		h.waitSettled()
		next := h.clock.earliest()
		if next == nil || next.deadline.After(target) {
			h.clock.setNow(target)
			return
		}
		h.parked.Store(false)
		h.clock.fire(next)
		if next.fn != nil { // a timeout cancel: wait for the cancelled probe to return
			deadline := time.Now().Add(10 * time.Second)
			for h.tr.blocked.Load() > 0 {
				if time.Now().After(deadline) {
					h.t.Fatal("cancelled probe never returned")
				}
				runtime.Gosched()
			}
		}
	}
}

func gaps(starts []time.Time) []time.Duration {
	out := make([]time.Duration, 0, len(starts))
	prev := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range starts {
		out = append(out, s.Sub(prev))
		prev = s
	}
	return out
}

func maxStartsInAnyHour(starts []time.Time) int {
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	best := 0
	for i := range starts {
		n := 0
		for j := i; j < len(starts) && starts[j].Sub(starts[i]) < time.Hour; j++ {
			n++
		}
		best = max(best, n)
	}
	return best
}

func TestProber_Prober_should_SpaceProbesAtLeast60sApart_When_KindSpawnsProcess(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"stdio", "command"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			policy := DefaultWrapperCostPolicy()
			h := newCostHarness(t, &policy, &costTransport{})
			h.advance(10 * time.Minute)

			starts := h.tr.starts()
			if len(starts) != 10 {
				t.Fatalf("starts in 10 min = %d, want 10", len(starts))
			}
			for i, g := range gaps(starts) {
				if g < 60*time.Second {
					t.Fatalf("gap %d = %s, want >= 60s", i, g)
				}
			}
		})
	}
}

func TestProber_Prober_should_KeepDirect15sInterval_When_KindDoesNotSpawnProcess(t *testing.T) {
	t.Parallel()
	h := newCostHarness(t, nil, &costTransport{})
	h.advance(10 * time.Minute)

	starts := h.tr.starts()
	if len(starts) != 40 {
		t.Fatalf("starts in 10 min = %d, want 40 (every 15s)", len(starts))
	}
	for i, g := range gaps(starts) {
		if g != 15*time.Second {
			t.Fatalf("gap %d = %s, want 15s", i, g)
		}
	}
}

func TestProber_Prober_should_DoubleIntervalToFifteenMinCapAndResetOnSuccess_When_ConsecutiveFailures(t *testing.T) {
	t.Parallel()
	policy := DefaultWrapperCostPolicy()
	h := newCostHarness(t, &policy, &costTransport{failFor: 7})
	h.advance(6 * time.Hour)

	got := gaps(h.tr.starts())[:10]
	want := []time.Duration{
		60 * time.Second,                 // first tick
		2 * time.Minute, 4 * time.Minute, // doubling after each failure
		8 * time.Minute, 15 * time.Minute, // 16 min capped to 15
		15 * time.Minute, 15 * time.Minute, // cap holds; run 7 is the last failure
		15 * time.Minute, // run 8 succeeds; the wait before it was still backed off
		60 * time.Second, // success reset the interval
		60 * time.Second,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("gap %d = %s, want %s (all: %v)", i, got[i], want[i], got)
		}
	}
	if st := h.prober.State(); st != RemoteConnectionStateConnected {
		t.Fatalf("state after recovery = %s, want connected", st)
	}
}

func TestProber_Prober_should_StartNoSecondProbeAndCancelAt30s_When_ProbeStillRunningAtNextTick(t *testing.T) {
	t.Parallel()
	// MinInterval below ProbeTimeout so ticks would fall inside a running probe.
	policy := CostPolicy{MinInterval: 10 * time.Second, MaxBackoff: 10 * time.Second, ProbeTimeout: 30 * time.Second, MaxStartsPerHour: 1000}
	h := newCostHarness(t, &policy, &costTransport{hang: true})

	h.advance(10 * time.Second) // first probe starts and hangs
	h.advance(29 * time.Second) // ticks at 20 s and 30 s would have fired
	if n := len(h.tr.starts()); n != 1 {
		t.Fatalf("starts while probe running = %d, want 1 (no overlap)", n)
	}
	if h.tr.blocked.Load() != 1 {
		t.Fatalf("probe should still be running at 29s")
	}

	h.advance(time.Second) // 30 s after the probe began
	if h.tr.blocked.Load() != 0 {
		t.Fatalf("probe should be cancelled at 30s")
	}
	h.waitSettled()
	if err := h.prober.LastProbeError(); !errors.Is(err, ErrProbeTimeout) {
		t.Fatalf("LastProbeError = %v, want ErrProbeTimeout", err)
	}
	if h.tr.maxLive != 1 {
		t.Fatalf("max concurrent probes = %d, want 1", h.tr.maxLive)
	}
}

func TestProber_Prober_should_StartWrapperAtMost20TimesPerHourAndReportDisconnectedWithCause_When_WrapperAlwaysFailsAcross3Hours(t *testing.T) {
	t.Parallel()
	t.Run("default policy", func(t *testing.T) {
		t.Parallel()
		policy := DefaultWrapperCostPolicy()
		h := newCostHarness(t, &policy, &costTransport{failFor: -1})
		h.advance(3 * time.Hour)
		assertCostBounds(t, h, false)
	})
	t.Run("cap binds", func(t *testing.T) {
		t.Parallel()
		// A 1 s interval would start 3600 wrappers an hour; only the cap holds it to 20.
		policy := CostPolicy{MinInterval: time.Second, MaxBackoff: time.Second, ProbeTimeout: 30 * time.Second, MaxStartsPerHour: 20}
		h := newCostHarness(t, &policy, &costTransport{failFor: -1})
		h.advance(3 * time.Hour)
		assertCostBounds(t, h, true)
		if n := len(h.tr.starts()); n != 60 {
			t.Fatalf("total starts over 3h = %d, want 60 (20 per hour)", n)
		}
	})
}

func assertCostBounds(t *testing.T, h *costHarness, wantCapCause bool) {
	t.Helper()
	starts := h.tr.starts()
	if got := maxStartsInAnyHour(starts); got > 20 {
		t.Fatalf("max wrapper starts in a rolling hour = %d, want <= 20", got)
	}
	if got := h.hooked.Load(); got != int64(len(starts)) {
		t.Fatalf("process-start hook count = %d, helper count = %d, want equal", got, len(starts))
	}
	if st := h.prober.State(); st != RemoteConnectionStateDisconnected {
		t.Fatalf("state = %s, want disconnected", st)
	}
	err := h.prober.LastProbeError()
	if err == nil {
		t.Fatal("LastProbeError = nil, want a cause")
	}
	if wantCapCause != errors.Is(err, ErrProbeStartCapReached) {
		t.Fatalf("LastProbeError = %v, cap cause expected = %v", err, wantCapCause)
	}
	if !wantCapCause && !errors.Is(err, h.tr.runErr) {
		t.Fatalf("LastProbeError = %v, want the wrapper failure", err)
	}
}

func TestProber_Prober_should_RunExplicitProbeAndNotSpendBudget_When_HourlyCapIsSpent(t *testing.T) {
	t.Parallel()
	policy := CostPolicy{MinInterval: time.Second, MaxBackoff: time.Second, ProbeTimeout: 30 * time.Second, MaxStartsPerHour: 20}
	h := newCostHarness(t, &policy, &costTransport{failFor: 20})
	h.advance(30 * time.Minute) // 20 scheduled starts spend the hour's budget; ticks after are skipped
	if n := len(h.tr.starts()); n != 20 {
		t.Fatalf("scheduled starts = %d, want 20", n)
	}

	if err := h.prober.ProbeNow(context.Background()); err != nil {
		t.Fatalf("ProbeNow under cap: %v", err)
	}
	if n := len(h.tr.starts()); n != 21 {
		t.Fatalf("starts after explicit probe = %d, want 21", n)
	}
	if got := h.hooked.Load(); got != 21 {
		t.Fatalf("hook count = %d, want 21 (explicit start is counted)", got)
	}
	if st := h.prober.State(); st != RemoteConnectionStateConnected {
		t.Fatalf("state after explicit success = %s, want connected", st)
	}

	h.advance(10 * time.Minute) // still the same hour: scheduled probes stay blocked
	if n := len(h.tr.starts()); n != 21 {
		t.Fatalf("starts after more ticks inside capped hour = %d, want 21", n)
	}
}

// TestProber_Prober_should_LeaveNoGoroutines_When_StoppedWithHungProbe is serial on purpose:
// goleak sees every goroutine in the process, and serial tests run while parallel ones are paused.
func TestProber_Prober_should_LeaveNoGoroutines_When_StoppedWithHungProbe(t *testing.T) {
	opts := goleak.IgnoreCurrent()
	policy := DefaultWrapperCostPolicy()
	h := newCostHarness(t, &policy, &costTransport{hang: true})
	h.advance(time.Minute) // probe starts and hangs
	h.prober.Stop()
	goleak.VerifyNone(t, opts)
}

func TestProber_Prober_should_KeepFullScheduledBudget_When_ExplicitProbesRunFirst(t *testing.T) {
	t.Parallel()
	policy := CostPolicy{MinInterval: time.Second, MaxBackoff: time.Second, ProbeTimeout: 30 * time.Second, MaxStartsPerHour: 5}
	h := newCostHarness(t, &policy, &costTransport{failFor: -1})
	for range 5 {
		_ = h.prober.ProbeNow(context.Background())
	}
	explicit := len(h.tr.starts())

	h.advance(time.Minute)
	if scheduled := len(h.tr.starts()) - explicit; scheduled != 5 {
		t.Fatalf("scheduled starts after 5 explicit probes = %d, want the full budget of 5", scheduled)
	}
}
