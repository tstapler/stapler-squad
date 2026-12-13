package pisession

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// TestPiStatusSource_ReadyBeforeAnyEvent covers Story 5.2.1's third AC
// bullet: a freshly constructed PiStatusSource reports StatusReady before
// any event has been fed to it.
func TestPiStatusSource_ReadyBeforeAnyEvent(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)
	if got := src.CurrentStatus(); got != detection.StatusReady {
		t.Errorf("CurrentStatus() = %v, want StatusReady", got)
	}
}

// TestPiStatusSource_ToolExecutionStartWithoutEnd covers Story 5.2.1's first
// AC bullet: a tool_execution_start with no matching tool_execution_end yet
// reports StatusExecuting.
func TestPiStatusSource_ToolExecutionStartWithoutEnd(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)
	src.handleEvent(PiAgentStartEvent{Type: "agent_start"})
	src.handleEvent(PiToolExecutionStartEvent{
		Type:       "tool_execution_start",
		ToolCallID: "call-1",
		ToolName:   "bash",
	})

	if got := src.CurrentStatus(); got != detection.StatusExecuting {
		t.Errorf("CurrentStatus() = %v, want StatusExecuting", got)
	}
}

// TestPiStatusSource_ToolExecutionEndReturnsToProcessing verifies that once
// every outstanding tool call has a matching end event, status moves off
// StatusExecuting (back to StatusProcessing -- the turn is still in
// progress, agent_end hasn't fired yet).
func TestPiStatusSource_ToolExecutionEndReturnsToProcessing(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)
	src.handleEvent(PiToolExecutionStartEvent{Type: "tool_execution_start", ToolCallID: "call-1", ToolName: "bash"})
	src.handleEvent(PiToolExecutionEndEvent{Type: "tool_execution_end", ToolCallID: "call-1", ToolName: "bash"})

	if got := src.CurrentStatus(); got != detection.StatusProcessing {
		t.Errorf("CurrentStatus() = %v, want StatusProcessing", got)
	}
}

// TestPiStatusSource_MultipleOutstandingToolCalls verifies that closing one
// of two outstanding tool calls leaves status at StatusExecuting (the other
// call is still outstanding).
func TestPiStatusSource_MultipleOutstandingToolCalls(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)
	src.handleEvent(PiToolExecutionStartEvent{Type: "tool_execution_start", ToolCallID: "call-1", ToolName: "bash"})
	src.handleEvent(PiToolExecutionStartEvent{Type: "tool_execution_start", ToolCallID: "call-2", ToolName: "read"})
	src.handleEvent(PiToolExecutionEndEvent{Type: "tool_execution_end", ToolCallID: "call-1", ToolName: "bash"})

	if got := src.CurrentStatus(); got != detection.StatusExecuting {
		t.Errorf("CurrentStatus() = %v, want StatusExecuting (call-2 still outstanding)", got)
	}
}

// TestPiStatusSource_IdleAfterAgentEndAndGracePeriod covers Story 5.2.1's
// second AC bullet: after agent_end and piIdleGracePeriod elapses with no
// further events, status becomes StatusIdle.
func TestPiStatusSource_IdleAfterAgentEndAndGracePeriod(t *testing.T) {
	// Serial: asserts real-time budgets (5s grace period, fork/exec relaunch backoff) that parallel load can blow.
	src := NewPiStatusSource("test-session", nil)
	src.handleEvent(PiAgentStartEvent{Type: "agent_start"})
	src.handleEvent(PiAgentEndEvent{Type: "agent_end"})

	// Immediately after agent_end, the grace period has not elapsed yet.
	if got := src.CurrentStatus(); got == detection.StatusIdle {
		t.Errorf("CurrentStatus() = %v immediately after agent_end, want NOT StatusIdle yet", got)
	}

	wait.RequireEventually(t, func() bool { return src.CurrentStatus() == detection.StatusIdle },
		piIdleGracePeriod+2*time.Second, 10*time.Millisecond,
		"CurrentStatus() never became StatusIdle within grace period + margin")
}

// TestPiStatusSource_NewEventCancelsPendingIdleTransition verifies that a
// new event arriving before the grace period elapses cancels the pending
// idle transition, per Story 5.2.1's AC.
func TestPiStatusSource_NewEventCancelsPendingIdleTransition(t *testing.T) {
	t.Parallel()
	src := NewPiStatusSource("test-session", nil)
	src.handleEvent(PiAgentEndEvent{Type: "agent_end"})
	// A new turn starts before the grace period elapses.
	src.handleEvent(PiAgentStartEvent{Type: "agent_start"})

	src.mu.Lock()
	pendingTimer := src.idleTimer
	src.mu.Unlock()
	if pendingTimer != nil {
		t.Error("idleTimer still pending after agent_start; the new event should have cancelled it")
	}

	// piIdleGracePeriod is a package const, so a leaked timer can only be ruled out by
	// outlasting it and observing that the status never flips to Idle.
	time.Sleep(piIdleGracePeriod + 500*time.Millisecond) //nolint:notimesleeptest absence check: must outlast the real const piIdleGracePeriod to prove the cancelled idle transition never fires

	if got := src.CurrentStatus(); got != detection.StatusProcessing {
		t.Errorf("CurrentStatus() = %v, want StatusProcessing: the pending idle transition should have been canceled by the new agent_start", got)
	}
}

// --- Story 5.2.3: subprocess death detection and bounded relaunch ---

// sleeperCmd returns a piCommandFactory that launches a plain `sleep`
// subprocess as a controllable stand-in for the real pi binary: unlike pi,
// it's guaranteed to be present in any Unix CI environment and its exit can
// be forced deterministically via cmd.Process.Kill().
func sleeperCmd() piCommandFactory {
	return func() *exec.Cmd {
		return safeexec.CommandContext(context.Background(), "sleep", "100")
	}
}

func TestPiStatusSource_DetectsSubprocessDeath(t *testing.T) {
	src := NewPiStatusSource("test-session", sleeperCmd())
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer src.Stop()

	src.cmdMu.Lock()
	proc := src.cmd.Process
	src.cmdMu.Unlock()
	if err := proc.Kill(); err != nil {
		t.Fatalf("failed to kill subprocess: %v", err)
	}

	// One relaunch attempt's worth of backoff, plus margin, is enough for
	// the wait goroutine to observe the exit and bump the retry counter.
	wait.RequireEventually(t, func() bool { return src.retryCount.Load() > 0 }, 2*time.Second, 5*time.Millisecond,
		"retryCount never incremented after killing the subprocess")
}

func TestPiStatusSource_SuccessfulRelaunchResumesAndResetsRetryCounter(t *testing.T) {
	attempt := 0
	factory := func() *exec.Cmd {
		attempt++
		if attempt == 1 {
			// First launch: die immediately (empty command exits fast).
			return safeexec.CommandContext(context.Background(), "/bin/sh", "-c", "exit 1")
		}
		// Every subsequent launch: emit an event and stay alive.
		return safeexec.CommandContext(context.Background(), "/bin/sh", "-c", `echo '{"type":"agent_start"}'; sleep 100`)
	}

	src := NewPiStatusSource("test-session", factory)
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer src.Stop()

	// The relaunch's echoed agent_start event both resumes normal
	// inference (StatusProcessing, via handleEvent's default case) and
	// resets the retry counter (handleEvent's unconditional reset).
	wait.RequireEventually(t, func() bool {
		return src.CurrentStatus() == detection.StatusProcessing && src.retryCount.Load() == 0 && !src.unavailable.Load()
	}, 5*time.Second, 10*time.Millisecond, "relaunch did not resume normal inference / reset retry counter in time")
}

// --- Task 2.2.1e: propagating the real pi session ID back to the owning Instance ---

// TestPiStatusSource_SessionEventFiresOnSessionIDCallbackOnce verifies that
// observing a "session" header event invokes the onSessionID callback with
// the event's ID, and that a repeated event carrying the same ID does not
// fire the callback again (handleEvent dedupes against lastSessionID).
func TestPiStatusSource_SessionEventFiresOnSessionIDCallbackOnce(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)

	var mu sync.Mutex
	var gotIDs []string
	src.SetOnSessionIDCallback(func(id string) {
		mu.Lock()
		defer mu.Unlock()
		gotIDs = append(gotIDs, id)
	})

	src.handleEvent(PiSessionEvent{Type: "session", ID: "abc-123", Version: 1})
	// A duplicate of the same header (e.g. re-sent after a relaunch) must
	// not fire the callback again.
	src.handleEvent(PiSessionEvent{Type: "session", ID: "abc-123", Version: 1})

	mu.Lock()
	defer mu.Unlock()
	if len(gotIDs) != 1 {
		t.Fatalf("onSessionID called %d times, want exactly 1: %v", len(gotIDs), gotIDs)
	}
	if gotIDs[0] != "abc-123" {
		t.Errorf("onSessionID called with %q, want %q", gotIDs[0], "abc-123")
	}
}

// TestPiStatusSource_SessionEventWithEmptyIDDoesNotFireCallback verifies a
// "session" event with no ID (shouldn't happen per the pi protocol, but
// defensively) never invokes the callback.
func TestPiStatusSource_SessionEventWithEmptyIDDoesNotFireCallback(t *testing.T) {
	src := NewPiStatusSource("test-session", nil)

	called := false
	src.SetOnSessionIDCallback(func(id string) { called = true })

	src.handleEvent(PiSessionEvent{Type: "session", ID: "", Version: 1})

	if called {
		t.Errorf("onSessionID fired for an empty session ID, want no-op")
	}
}

// TestPiStatusSource_SessionEventPropagatesToState is the State-level companion
// to the callback tests above: it wires PiStatusSource's onSessionID callback to
// a real State.SetSessionID (as State.Start does) and asserts the State's
// session data reflects the observed ID.
func TestPiStatusSource_SessionEventPropagatesToState(t *testing.T) {
	var state State

	src := NewPiStatusSource("pi-session-propagation-test", nil)
	src.SetOnSessionIDCallback(func(id string) { state.SetSessionID(id) })

	src.handleEvent(PiSessionEvent{Type: "session", ID: "real-pi-uuid-1", Version: 1})

	state.sessionMu.Lock()
	got := state.session
	state.sessionMu.Unlock()

	if got == nil || got.SessionID != "real-pi-uuid-1" {
		t.Fatalf("state.session = %+v, want SessionID %q", got, "real-pi-uuid-1")
	}
	if got.LastAttached.IsZero() {
		t.Errorf("state.session.LastAttached was not set")
	}
}

// TestPiStatusSource_StopWaitsOutPendingRelaunchAndPreventsIt is a regression
// test for the BLOCKER finding that Stop() didn't wait for or cancel a
// pending relaunch timer: handleProcessExit's time.AfterFunc was never added
// to p.wg (so Stop()'s wg.Wait() could return before it fired) and never
// stored anywhere Stop() could cancel, so a relaunch racing a concurrent
// Stop() could call launch() -- and its p.wg.Add(2) -- after Stop()'s Wait()
// already returned, leaking a subprocess/goroutines nothing would ever stop
// again.
//
// This test kills the subprocess to force handleProcessExit to schedule a
// relaunch, then immediately calls Stop() (racing the pending backoff timer)
// and asserts that launch() (observed via the counting factory) is never
// called again after Stop() returns -- true whether Stop() won the race
// (cancelled the timer) or the timer had already fired and lost to the
// stopped flag, because Stop()'s wg.Wait() now blocks until that resolution
// either way.
func TestPiStatusSource_StopWaitsOutPendingRelaunchAndPreventsIt(t *testing.T) {
	// Serial: asserts real-time budgets (5s grace period, fork/exec relaunch backoff) that parallel load can blow.
	var launches atomic.Int32
	factory := func() *exec.Cmd {
		launches.Add(1)
		return safeexec.CommandContext(context.Background(), "sleep", "100")
	}

	src := NewPiStatusSource("test-session", factory)
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	src.cmdMu.Lock()
	proc := src.cmd.Process
	src.cmdMu.Unlock()
	if err := proc.Kill(); err != nil {
		t.Fatalf("failed to kill subprocess: %v", err)
	}

	// Wait for handleProcessExit to observe the exit and schedule the
	// relaunch timer (retryCount bumps synchronously with scheduling).
	wait.RequireEventually(t, func() bool { return src.retryCount.Load() != 0 }, 2*time.Second, 5*time.Millisecond,
		"relaunch was never scheduled after killing the subprocess")

	launchesBeforeStop := launches.Load()

	// Race the pending backoff timer: Stop() must block until the relaunch
	// attempt (whether cancelled or already in flight) has fully resolved.
	src.Stop()

	// Give any would-be leaked relaunch (the pre-fix bug) time to fire --
	// well past the backoff and then some margin.
	time.Sleep(piRelaunchBackoff*time.Duration(piMaxRelaunchAttempts) + 500*time.Millisecond) //nolint:notimesleeptest absence check: must outlast the real relaunch backoff timer to prove a leaked relaunch never fires

	if got := launches.Load(); got != launchesBeforeStop {
		t.Errorf("launch() was called again after Stop() returned (launches before=%d, after=%d) -- pending relaunch timer was not cancelled/joined by Stop()", launchesBeforeStop, got)
	}
}

func TestPiStatusSource_ExhaustedRetriesReportUnavailable(t *testing.T) {
	// Serial: asserts real-time budgets (5s grace period, fork/exec relaunch backoff) that parallel load can blow.
	factory := func() *exec.Cmd {
		// Every launch dies immediately -- retries never succeed.
		return safeexec.CommandContext(context.Background(), "/bin/sh", "-c", "exit 1")
	}

	src := NewPiStatusSource("test-session", factory)
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer src.Stop()

	wait.RequireEventually(t, func() bool { return src.unavailable.Load() }, 5*time.Second, 10*time.Millisecond,
		"subprocess never reported unavailable after exhausting retries")
	if got := src.CurrentStatus(); got != detection.StatusError {
		t.Errorf("CurrentStatus() = %v once unavailable, want StatusError", got)
	}
	if src.StatusContext() == "" {
		t.Errorf("StatusContext() empty once unavailable, want a non-empty message")
	}
}

// Real pi (0.84.4) run as `pi --mode json` with no prompt prints its session header and exits 0.
// That is a finished run, not a crash: no relaunch loop, and the source must not report itself
// unavailable (which the UI shows as an error state).
func TestPiStatusSource_should_NotRelaunchOrReportUnavailable_When_PiPrintsHeaderAndExitsZero(t *testing.T) {
	t.Parallel()
	var launches atomic.Int32
	factory := func() *exec.Cmd {
		launches.Add(1)
		return safeexec.CommandContext(context.Background(), "/bin/sh", "-c", `echo '{"type":"session","id":"throwaway"}'`)
	}
	src := NewPiStatusSource("test-session", factory)
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer src.Stop()

	wait.RequireEventually(t, func() bool { return src.exitedCleanly.Load() }, 5*time.Second, 5*time.Millisecond,
		"the clean exit was never observed")
	if got := src.retryCount.Load(); got != 0 {
		t.Errorf("retryCount = %d after a clean exit, want 0 (no relaunch scheduled)", got)
	}
	if got := launches.Load(); got != 1 {
		t.Errorf("launches = %d, want 1", got)
	}
	if src.unavailable.Load() || src.CurrentStatus() == detection.StatusError {
		t.Errorf("status = %v unavailable = %v after a clean exit, want neither", src.CurrentStatus(), src.unavailable.Load())
	}
	if got := src.StatusContext(); !strings.Contains(got, "not tracked") {
		t.Errorf("StatusContext() = %q, want it to say the status is not tracked", got)
	}
}

// A subprocess that prints its session header and then fails on every launch must still hit the
// retry cap: the header is printed before anything runs, so it does not prove the run is healthy.
func TestPiStatusSource_HeaderThenFailureStopsRelaunchingAtTheCap(t *testing.T) {
	// Serial: asserts real-time relaunch backoff.
	var launches atomic.Int32
	factory := func() *exec.Cmd {
		launches.Add(1)
		return safeexec.CommandContext(context.Background(), "/bin/sh", "-c", `echo '{"type":"session","id":"throwaway"}'; exit 1`)
	}
	src := NewPiStatusSource("test-session", factory)
	if err := src.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer src.Stop()

	wait.RequireEventually(t, func() bool { return src.unavailable.Load() }, 8*time.Second, 10*time.Millisecond,
		"header-only relaunches never reached the retry cap")
	// Unavailable is set when the attempts are exhausted and nothing is scheduled after it, so
	// the count is final here: the first launch plus piMaxRelaunchAttempts relaunches.
	if got := launches.Load(); got != piMaxRelaunchAttempts+1 {
		t.Errorf("launches = %d at the cap, want exactly %d", got, piMaxRelaunchAttempts+1)
	}
}

// TestPiStatusSource_StopConcurrentWithRelaunchStress is a stress/fuzz-style
// substitute for a fully deterministic reproduction of Blocker 1's narrow
// race (independent review pass on PR #685): the relaunch timer callback's
// stopped.Load() check racing Stop()'s CompareAndSwap on the same flag, such
// that Stop() could snapshot-and-kill the OLD subprocess while the callback
// was still inside launch() spawning a NEW one that nothing then kills.
// Forcing that exact interleaving deterministically would need a test-only
// hook inside the callback, which doesn't exist -- a fully deterministic
// repro is impractical here, so this instead forces a subprocess crash and
// immediately races Stop() against the resulting relaunch attempt (with no
// synchronization between the two) across many iterations under -race,
// giving the scheduler repeated chances to hit both possible
// lifecycleMu-acquisition orderings.
//
// It asserts two things any leaked subprocess would violate: (1) Stop()
// always returns promptly rather than hanging on wg.Wait() for an orphaned
// process that nothing killed, and (2) every subprocess the factory ever
// spawned has actually exited (verified via signal(0)) by the time all
// iterations finish -- a leaked "sleep 100" would still be alive and
// answer signal(0) successfully.
func TestPiStatusSource_StopConcurrentWithRelaunchStress(t *testing.T) {
	t.Parallel()
	const iterations = 200

	var mu sync.Mutex
	var spawned []*exec.Cmd

	for iter := 0; iter < iterations; iter++ {
		factory := func() *exec.Cmd {
			cmd := safeexec.CommandContext(context.Background(), "sleep", "5")
			mu.Lock()
			spawned = append(spawned, cmd)
			mu.Unlock()
			return cmd
		}

		src := NewPiStatusSource("test-session", factory)
		if err := src.Start(); err != nil {
			t.Fatalf("iteration %d: Start() failed: %v", iter, err)
		}

		src.cmdMu.Lock()
		proc := src.cmd.Process
		src.cmdMu.Unlock()
		if err := proc.Kill(); err != nil {
			t.Fatalf("iteration %d: failed to kill subprocess: %v", iter, err)
		}

		// Race Stop() against handleProcessExit's relaunch timer callback
		// with no synchronization -- whichever of Stop()'s
		// CompareAndSwap-then-lifecycleMu sequence and the callback's
		// lifecycleMu-then-stopped.Load() sequence gets there first should
		// still leave nothing orphaned (see lifecycleMu's doc comment on
		// the PiStatusSource struct).
		done := make(chan struct{})
		go func() {
			src.Stop()
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: Stop() did not return within 3s -- suspected hang on a leaked relaunch", iter)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	for i, cmd := range spawned {
		if cmd.Process == nil {
			continue
		}
		// signal(0) succeeds iff the process still exists. A process
		// already reaped by its own PiStatusSource waitLoop's cmd.Wait()
		// call returns ESRCH here, so this only flags a subprocess that is
		// genuinely still running and unaccounted for.
		if err := cmd.Process.Signal(syscall.Signal(0)); err == nil {
			t.Errorf("spawned process %d (pid %d) still appears to exist after all Stop() calls returned -- leaked subprocess", i, cmd.Process.Pid)
		}
	}
}
