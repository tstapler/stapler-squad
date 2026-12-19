package autonomous

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// TestHealthCheckResult tests the HealthCheckResult struct
func TestHealthCheckResult(t *testing.T) {
	t.Parallel()
	// Test the HealthCheckResult struct creation and field access
	result := HealthCheckResult{
		InstanceTitle:     "test-session",
		IsHealthy:         false,
		Issues:            []string{"test issue"},
		Actions:           []string{"test action"},
		RecoveryAttempted: true,
		RecoverySuccess:   false,
	}

	if result.InstanceTitle != "test-session" {
		t.Errorf("Expected InstanceTitle 'test-session', got '%s'", result.InstanceTitle)
	}

	if result.IsHealthy {
		t.Error("Expected IsHealthy to be false")
	}

	if len(result.Issues) != 1 || result.Issues[0] != "test issue" {
		t.Errorf("Expected Issues ['test issue'], got %v", result.Issues)
	}

	if len(result.Actions) != 1 || result.Actions[0] != "test action" {
		t.Errorf("Expected Actions ['test action'], got %v", result.Actions)
	}

	if !result.RecoveryAttempted {
		t.Error("Expected RecoveryAttempted to be true")
	}

	if result.RecoverySuccess {
		t.Error("Expected RecoverySuccess to be false")
	}
}

// TestNewSessionHealthChecker tests health checker creation
func TestNewSessionHealthChecker(t *testing.T) {
	t.Parallel()
	// We'll test with a nil storage for this basic test
	checker := NewSessionHealthChecker(nil)

	if checker == nil {
		t.Fatal("NewSessionHealthChecker returned nil")
	}

	if checker.storage != nil {
		t.Error("Expected storage to be nil for this test")
	}
}

// TestScheduledHealthCheck tests that the scheduled health check can start and stop
func TestScheduledHealthCheck(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	// Test that scheduled health check can be started and stopped
	stopChan := make(chan struct{})
	done := make(chan struct{})

	go func() {
		// Immediately stop the health check to avoid nil pointer errors
		close(stopChan)
		checker.ScheduledHealthCheck(50*time.Millisecond, stopChan)
		close(done)
	}()

	// Wait for it to stop quickly
	select {
	case <-done:
		// Good, it stopped without trying to run health checks
	case <-time.After(500 * time.Millisecond):
		t.Error("Scheduled health check did not stop in time")
	}
}

// TestHealthCheckerDebounce verifies that recovery is deferred until failureThreshold
// consecutive check failures occur, then resets the counter after an attempt.
func TestHealthCheckerDebounce(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	// Create a minimal instance that appears started but has no tmux session.
	// TmuxAlive() returns false because tmuxManager.HasSession() is false.
	inst := instance.NewWithData(fields.Data{
		Title:  "debounce-test",
		Status: domain.Active,
	})
	inst.MarkStarted()

	// First call: count=1, below threshold (2), no recovery attempted.
	result1 := checker.checkSingleSession(inst, nil)
	if result1.RecoveryAttempted {
		t.Error("first failure: expected RecoveryAttempted=false (below threshold)")
	}
	if result1.IsHealthy {
		t.Error("first failure: expected IsHealthy=false")
	}

	// Verify failure count is 1.
	checker.failureCountsMu.Lock()
	count := checker.failureCounts[inst.Title]
	checker.failureCountsMu.Unlock()
	if count != 1 {
		t.Errorf("expected failure count=1 after first call, got %d", count)
	}

	// Second call: count reaches failureThreshold (2), recovery attempted.
	// Start(false) will fail (no real tmux session), but RecoveryAttempted must be true.
	result2 := checker.checkSingleSession(inst, nil)
	if !result2.RecoveryAttempted {
		t.Error("second failure: expected RecoveryAttempted=true (threshold reached)")
	}

	// Verify failure count is reset to 0 after recovery attempt (regardless of success).
	checker.failureCountsMu.Lock()
	count = checker.failureCounts[inst.Title]
	checker.failureCountsMu.Unlock()
	if count != 0 {
		t.Errorf("expected failure count=0 after recovery attempt, got %d", count)
	}
}

// deadPaneMock wraps mockTmuxManager to simulate the real TmuxProcessManager's
// state transition on Close(): a real KillSession() makes DoesSessionExist()
// (and therefore IsAlive()) start returning false. The shared mockTmuxManager
// has static return fields and can't model that transition, which is exactly
// the distinction this regression test needs: recovery is only genuine if
// Start(false) is called AFTER the stale session is torn down (so it takes
// the cold-restore path and relaunches the program), not before (which would
// just reattach to the still-"alive" dead pane via RestoreWithWorkDir).
type deadPaneMock struct {
	*mockTmuxManager
	killed bool
}

func (d *deadPaneMock) Close() error {
	d.killed = true
	return d.mockTmuxManager.Close()
}

func (d *deadPaneMock) IsAlive() bool {
	if d.killed {
		return false
	}
	return d.mockTmuxManager.IsAlive()
}

// TestHealthCheckerRecovery_PaneDeadButSessionAlive_KillsStaleSessionBeforeRespawn
// is the regression test for the "all my panes show as dead and haven't
// respawned" bug: remain-on-exit keeps the tmux session object alive as a
// "Pane is dead (signal N, ...)" placeholder after the wrapped program is
// killed (e.g. OOM SIGKILL) or crashes. TmuxAlive() only checks session
// existence, so it reported this state as healthy forever and the health
// checker never attempted recovery. This pins two fixed behaviors:
//  1. checkSingleSession must flag the session unhealthy once PaneProcessDead()
//     is true, even though TmuxAlive() is true.
//  2. Recovery must kill the stale session (Close()) BEFORE calling Start(false)
//     -- otherwise Start(false) sees an existing tmux session and just
//     reattaches to the same dead pane via RestoreWithWorkDir() instead of
//     actually relaunching the wrapped program.
//
// This test exercises the checker's default (freshly-constructed, startedAt ==
// now) state, which is within restartGracePeriod -- the old silent
// kill+respawn behavior. See TestHealthCheckerRecovery_PaneCrashed_MarksCrashedOutsideGracePeriod
// and TestHealthCheckerRecovery_PaneExitedNormally_MarksStoppedNotCrashed for
// the post-grace-period Crashed/Stopped transition behavior.
func TestHealthCheckerRecovery_PaneDeadButSessionAlive_KillsStaleSessionBeforeRespawn(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true, // tmux session object still exists
		paneExitCode:     137,
		paneExitSignal:   "SIGKILL",
		paneExitDead:     true, // but the wrapped program has exited
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{
		Title:  "pane-dead-test",
		Status: domain.Active,
	})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	// First failure: below threshold, no recovery attempted yet.
	result1 := checker.checkSingleSession(inst, nil)
	if result1.IsHealthy {
		t.Error("first failure: expected IsHealthy=false when pane process has exited")
	}
	if result1.RecoveryAttempted {
		t.Error("first failure: expected RecoveryAttempted=false (below threshold)")
	}
	if mock.closeCalls != 0 {
		t.Errorf("first failure: expected no Close() calls yet, got %d", mock.closeCalls)
	}

	// Second failure: threshold reached, recovery attempted. The stale session
	// must be torn down (Close()) before Start() is retried.
	result2 := checker.checkSingleSession(inst, nil)
	if !result2.RecoveryAttempted {
		t.Error("second failure: expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.closeCalls == 0 {
		t.Error("expected KillSession() to call Close() on the stale dead-pane session before Start()")
	}
	if mock.startCalls == 0 {
		t.Error("expected Start() to be retried after killing the stale session")
	}
}

// TestHealthCheckerRecovery_BatchMapMiss_DoesNotDoubleCallIsAlive is the
// regression test for a HIGH-severity bug where paneDeadStatus() was called
// unconditionally before the checkSingleSession switch. For a session that is
// not alive AND missing from the batch map (e.g. empty tmux session name, or
// excluded from a stale/failed batch fetch), that fell through to
// instance.PaneExitInfo(), which itself calls TmuxAlive() -- a second,
// redundant IsAlive() subprocess call, since the switch's own
// `!instance.TmuxAlive()` case immediately calls it again. PaneExitInfo()
// no-ops (skips the PaneExitStatus() subprocess call) when not alive, so the
// double-call was hidden in IsAlive() invocations, not PaneExitStatus() ones.
func TestHealthCheckerRecovery_BatchMapMiss_DoesNotDoubleCallIsAlive(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	mock := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    false,
	}
	inst := instance.NewWithData(fields.Data{
		Title:  "batch-miss-test",
		Status: domain.Active,
	})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	// Non-nil, non-empty batch map that does not contain this instance's tmux
	// session name -- simulates a batch fetch that succeeded for other
	// sessions but missed this one.
	batch := map[string]tmux.PaneDeadStatus{
		"some-other-session": {Dead: true, Code: 1},
	}

	checker.checkSingleSession(inst, batch)

	if mock.isAliveCalls != 1 {
		t.Errorf("expected exactly 1 IsAlive() call for a not-alive, batch-miss session, got %d", mock.isAliveCalls)
	}
}

// TestHealthCheckerRecovery_BatchMapHit_UsesBatchDataInsteadOfPerInstanceFallback
// pins that when the batch map has an entry for the instance's tmux session
// name, paneDeadStatus() uses it directly and never falls back to the
// subprocess-backed per-instance PaneExitStatus() call.
func TestHealthCheckerRecovery_BatchMapHit_UsesBatchDataInsteadOfPerInstanceFallback(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	mock := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		tmuxSessionName:  "batch-hit-session",
	}
	inst := instance.NewWithData(fields.Data{
		Title:  "batch-hit-test",
		Status: domain.Active,
	})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	batch := map[string]tmux.PaneDeadStatus{
		"batch-hit-session": {Dead: true, Code: 137, Signal: "SIGKILL"},
	}

	result := checker.checkSingleSession(inst, batch)

	if result.IsHealthy {
		t.Error("expected IsHealthy=false when batch map reports the pane as dead")
	}
	if mock.paneExitStatusCalls != 0 {
		t.Errorf("expected paneDeadStatus to use the batch entry and never call PaneExitStatus(), got %d calls", mock.paneExitStatusCalls)
	}
}

// TestHealthCheckerRecovery_PaneCrashed_AutoRespawnsOutsideGracePeriod pins the
// auto-refresh behavior: once restartGracePeriod has elapsed, a dead pane with
// a non-zero exit code/signal is auto-respawned (kill+cold-restore) the same
// way a grace-period crash is, relying on Start(false)'s own
// restartguard Check/Track breaker to bound retries rather than
// requiring a manual "Resume" click for every crash. See
// TestHealthCheckerRecovery_PaneCrashed_MarksCrashedWhenRespawnFails for the
// case where the respawn attempt itself fails.
func TestHealthCheckerRecovery_PaneCrashed_AutoRespawnsOutsideGracePeriod(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	checker.startedAt = time.Now().Add(-2 * time.Hour) // well outside restartGracePeriod

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		paneExitCode:     137,
		paneExitSignal:   "SIGKILL",
		paneExitDead:     true,
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{Title: "crashed-test", Status: domain.Active})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	checker.checkSingleSession(inst, nil) // first failure: below threshold
	result := checker.checkSingleSession(inst, nil)

	if !result.RecoveryAttempted {
		t.Fatal("expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.closeCalls == 0 {
		t.Error("expected the stale dead-pane session to be killed before respawn")
	}
	if mock.startCalls == 0 {
		t.Error("expected auto-respawn to call Start() rather than leaving the session Crashed")
	}
	snap := inst.Snapshot()
	if snap.Status != domain.Active {
		t.Errorf("expected Status=Active after a successful auto-respawn, got %s", snap.Status)
	}
	if !result.RecoverySuccess {
		t.Error("expected RecoverySuccess=true for a successful auto-respawn")
	}
}

// TestHealthCheckerRecovery_PaneCrashed_MarksCrashedWhenRespawnFails covers the
// fallback: when the post-grace-period auto-respawn attempt itself fails (e.g.
// the restart-storm breaker refused it, or the working directory is gone),
// the session surfaces as Crashed with an ExitReason describing both the
// original crash and why auto-recovery didn't happen -- so the UI can show a
// banner and a manual "Resume" action instead of silently retrying forever.
func TestHealthCheckerRecovery_PaneCrashed_MarksCrashedWhenRespawnFails(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	checker.startedAt = time.Now().Add(-2 * time.Hour) // well outside restartGracePeriod

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		paneExitCode:     137,
		paneExitSignal:   "SIGKILL",
		paneExitDead:     true,
		startReturn:      errors.New("refusing to start: crash loop"),
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{Title: "crashed-test-respawn-fails", Status: domain.Active})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	checker.checkSingleSession(inst, nil) // first failure: below threshold
	result := checker.checkSingleSession(inst, nil)

	if !result.RecoveryAttempted {
		t.Fatal("expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.startCalls == 0 {
		t.Error("expected an auto-respawn attempt (Start called) even though it fails")
	}
	snap := inst.Snapshot()
	if snap.Status != domain.Crashed {
		t.Errorf("expected Status=Crashed once the respawn attempt itself fails, got %s", snap.Status)
	}
	if snap.ExitReason == "" || !strings.Contains(snap.ExitReason, "auto-recovery failed") {
		t.Errorf("expected ExitReason to explain the failed auto-recovery attempt, got %q", snap.ExitReason)
	}
	if !result.RecoverySuccess {
		t.Error("expected RecoverySuccess=true: a successful Crashed transition is not a recovery failure")
	}
}

// TestHealthCheckerRecovery_PaneExitedNormally_MarksStoppedNotCrashed pins AC3:
// a dead pane whose wrapped program exited cleanly (code 0, no signal) must be
// marked Stopped, not Crashed.
func TestHealthCheckerRecovery_PaneExitedNormally_MarksStoppedNotCrashed(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	checker.startedAt = time.Now().Add(-2 * time.Hour) // well outside restartGracePeriod

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		paneExitCode:     0,
		paneExitSignal:   "",
		paneExitDead:     true,
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{Title: "normal-exit-test", Status: domain.Active})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	checker.checkSingleSession(inst, nil) // first failure: below threshold
	result := checker.checkSingleSession(inst, nil)

	if !result.RecoveryAttempted {
		t.Fatal("expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.startCalls != 0 {
		t.Errorf("expected no auto-respawn on normal completion, got %d Start() calls", mock.startCalls)
	}
	snap := inst.Snapshot()
	if snap.Status != domain.Stopped {
		t.Errorf("expected Status=Stopped for a normal (exit code 0) completion, got %s", snap.Status)
	}
	if snap.Status == domain.Crashed {
		t.Error("normal completion must not be marked Crashed")
	}
	if !result.RecoverySuccess {
		t.Error("expected RecoverySuccess=true: a successful Stopped transition is not a recovery failure")
	}
}

// TestHealthCheckerRecovery_FreshSessionNeverAlive_MarksStoppedImmediatelyDespiteGracePeriod
// pins AC0/AC1: a session created AFTER the health checker started (never
// "previously alive" from this process's perspective) must not get the
// restart-race grace period, even though wall-clock time since startedAt is
// still well within restartGracePeriod. This is the one-off-bash-session e2e
// scenario: a session created seconds ago whose process exits normally must
// reach Stopped promptly, not sit through a silent kill+respawn cycle.
func TestHealthCheckerRecovery_FreshSessionNeverAlive_MarksStoppedImmediatelyDespiteGracePeriod(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	checker.startedAt = time.Now() // fresh checker, well within restartGracePeriod

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		paneExitCode:     0,
		paneExitSignal:   "",
		paneExitDead:     true,
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{
		Title:     "fresh-session-test",
		Status:    domain.Active,
		CreatedAt: time.Now(), // created after (>=) checker.startedAt,
	})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	checker.checkSingleSession(inst, nil) // first failure: below threshold
	result := checker.checkSingleSession(inst, nil)

	if !result.RecoveryAttempted {
		t.Fatal("expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.startCalls != 0 {
		t.Errorf("expected no auto-respawn for a never-previously-alive session, got %d Start() calls", mock.startCalls)
	}
	snap := inst.Snapshot()
	if snap.Status != domain.Stopped {
		t.Errorf("expected Status=Stopped immediately (no grace period for a fresh session), got %s", snap.Status)
	}
}

// TestHealthCheckerRecovery_PreExistingSessionAtRestart_StillRespawnsWithinGracePeriod
// is the regression guard for the original d46c0998d intent: a session that
// existed BEFORE the health checker started (i.e. survived a process restart)
// must still get the silent kill+respawn treatment within restartGracePeriod,
// since a dead-pane detection here is plausibly a restart-race artifact rather
// than a genuine crash.
func TestHealthCheckerRecovery_PreExistingSessionAtRestart_StillRespawnsWithinGracePeriod(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	checker.startedAt = time.Now() // fresh checker (simulating a just-restarted process)

	inner := &mockTmuxManager{
		hasSessionReturn: true,
		isAliveReturn:    true,
		paneExitCode:     137,
		paneExitSignal:   "SIGKILL",
		paneExitDead:     true,
	}
	mock := &deadPaneMock{mockTmuxManager: inner}
	inst := instance.NewWithData(fields.Data{
		Title:     "pre-existing-session-test",
		Status:    domain.Active,
		CreatedAt: time.Now().Add(-1 * time.Hour), // created well before the checker started,
	})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	checker.checkSingleSession(inst, nil) // first failure: below threshold
	result := checker.checkSingleSession(inst, nil)

	if !result.RecoveryAttempted {
		t.Fatal("expected RecoveryAttempted=true (threshold reached)")
	}
	if mock.startCalls == 0 {
		t.Error("expected the pre-existing session to be respawned (grace period protection), got 0 Start() calls")
	}
	if mock.closeCalls == 0 {
		t.Error("expected the stale dead-pane session to be killed before respawn")
	}
	snap := inst.Snapshot()
	if snap.Status == domain.Crashed || snap.Status == domain.Stopped {
		t.Errorf("expected no user-visible status transition during the grace period, got %s", snap.Status)
	}
}

// TestHealthCheckerRecovery_PermanentlyFailedInstance_SkippedNotAutoRestarted
// pins ADR-001: PermanentlyFailed is a terminal state reached only via an
// explicit user-initiated Retry now, not something the health checker may
// silently resurrect. Before this fix, checkSingleSession's terminal-state
// skip switch handled Stopped and Crashed but not PermanentlyFailed, so a
// PermanentlyFailed instance fell through to the same "!TmuxAlive()" branch
// as any other started-but-dead session and got auto-restarted via
// instance.Start(false) once the debounce threshold was reached.
func TestHealthCheckerRecovery_PermanentlyFailedInstance_SkippedNotAutoRestarted(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	mock := &mockTmuxManager{hasSessionReturn: false} // TmuxAlive() would be false
	inst := instance.NewWithData(fields.Data{Title: "permanently-failed-test", Status: domain.PermanentlyFailed})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	// Call past the debounce threshold -- if the skip didn't fire, the second
	// call would reach the recovery path and invoke Start().
	for i := 0; i < 2; i++ {
		result := checker.checkSingleSession(inst, nil)
		if !result.IsHealthy {
			t.Errorf("call %d: expected IsHealthy=true (session skipped, not failing)", i+1)
		}
		if result.RecoveryAttempted {
			t.Errorf("call %d: expected RecoveryAttempted=false for a PermanentlyFailed instance", i+1)
		}
		found := false
		for _, a := range result.Actions {
			if strings.Contains(a, "permanently failed") {
				found = true
			}
		}
		if !found {
			t.Errorf("call %d: expected an Actions entry noting the skip, got %v", i+1, result.Actions)
		}
	}

	if mock.startCalls != 0 {
		t.Errorf("expected instance.Start to never be called for a PermanentlyFailed instance, got %d Start() calls", mock.startCalls)
	}

	checker.failureCountsMu.Lock()
	count := checker.failureCounts[inst.Title]
	checker.failureCountsMu.Unlock()
	if count != 0 {
		t.Errorf("expected failure count to stay 0 (skip returns before the debounce path is reached), got %d", count)
	}

	if inst.Snapshot().Status != domain.PermanentlyFailed {
		t.Errorf("expected Status to remain PermanentlyFailed, got %s", inst.Snapshot().Status)
	}
}

// TestHealthCheckerRecovery_TymuxBackend_SkipsPollBasedLivenessCheck pins the
// fix for a real incident (tymux-validation-test, 2026-09-07): a tymux-backed
// instance's throwaway LoadInstances() copy always reports HasSession()==false
// (instanceFromData never wires tymux session/pane IDs the way it wires a
// TmuxSession by name for the tmux backend — that would need a real
// ListSessions RPC, which deferStart's "don't block LoadInstances()" contract
// rules out). Without the Backend != BackendTymux guard, checkTmuxHealth
// treated every tymux session as missing, forever, and eventually called
// Start(false) on a disconnected copy — silently spawning an orphaned
// duplicate session on tymuxd instead of ever reporting the real instance as
// healthy.
func TestHealthCheckerRecovery_TymuxBackend_SkipsPollBasedLivenessCheck(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)

	mock := &mockTmuxManager{hasSessionReturn: false} // would fail TmuxAlive() if ever consulted
	inst := instance.NewWithData(fields.Data{Title: "tymux-backend-test", Status: domain.Active, Backend: domain.BackendTymux})
	inst.MarkStarted()
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

	// Call past the debounce threshold -- if the skip didn't fire, the second
	// call would reach recoverMissingSession and invoke Start().
	for i := 0; i < 2; i++ {
		result := checker.checkSingleSession(inst, nil)
		if !result.IsHealthy {
			t.Errorf("call %d: expected IsHealthy=true (tymux backend skips the poll-based check), got issues=%v", i+1, result.Issues)
		}
		if result.RecoveryAttempted {
			t.Errorf("call %d: expected RecoveryAttempted=false for a tymux-backed instance", i+1)
		}
	}

	if mock.startCalls != 0 {
		t.Errorf("expected instance.Start to never be called for a tymux-backed instance's throwaway health-check copy, got %d Start() calls", mock.startCalls)
	}
}

// --- checkInstances multi-socket regression tests ---
//
// CheckAllSessions previously derived a single socket from the first instance that
// had one set and used tmux.IsServerDown on only that socket for every instance.
// An instance on a different socket than the one picked would either be falsely
// skipped ("server is down" when its own socket was fine) or falsely checked
// (missing a real "server is down" on its own socket). These tests pin the fixed
// behavior: each instance's down-check is scoped to its own socket.

// TestSessionHealthChecker_CheckInstances_DownSocketOnlySkipsItsOwnInstances is the
// direct regression test: one instance's socket is down, another's is healthy. Under
// the old single-socket assumption, whichever socket was picked would apply its
// down/up state to both instances.
func TestSessionHealthChecker_CheckInstances_DownSocketOnlySkipsItsOwnInstances(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	querier := newFakeTmuxSocketQuerier()
	checker.tmuxSocket = querier
	querier.setDown("custom", true) // "" (default) stays up

	instHealthy := instance.NewWithData(fields.Data{Title: "healthy-default-socket", Status: domain.Active, TmuxServerSocket: ""})
	instHealthy.MarkStarted()
	instDown := instance.NewWithData(fields.Data{Title: "down-custom-socket", Status: domain.Active, TmuxServerSocket: "custom"})
	instDown.MarkStarted()

	results := checker.checkInstances([]*instance.Instance{instHealthy, instDown})

	if len(results) != 1 {
		t.Fatalf("expected exactly 1 result (down-socket instance skipped), got %d: %+v", len(results), results)
	}
	if results[0].InstanceTitle != instHealthy.Title {
		t.Errorf("expected the healthy-socket instance to be checked, got result for %q", results[0].InstanceTitle)
	}

	sockets := querier.socketsQueried()
	if len(sockets) != 2 {
		t.Errorf("expected both sockets to be queried independently, got %v", sockets)
	}
}

// TestSessionHealthChecker_CheckInstances_HealthySocketInstancesAllChecked verifies
// that when no socket is down, every instance is checked regardless of which socket
// it's on (i.e. instances on a non-default socket are not skipped just because they
// weren't the socket the (old, buggy) code happened to pick).
func TestSessionHealthChecker_CheckInstances_HealthySocketInstancesAllChecked(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil)
	querier := newFakeTmuxSocketQuerier()
	checker.tmuxSocket = querier
	// Neither socket is marked down -- both should be checked.

	instDefault := instance.NewWithData(fields.Data{Title: "default-socket", Status: domain.Active, TmuxServerSocket: ""})
	instDefault.MarkStarted()
	instCustom := instance.NewWithData(fields.Data{Title: "custom-socket", Status: domain.Active, TmuxServerSocket: "custom"})
	instCustom.MarkStarted()

	results := checker.checkInstances([]*instance.Instance{instDefault, instCustom})

	if len(results) != 2 {
		t.Fatalf("expected both instances to be checked, got %d results: %+v", len(results), results)
	}
}

// If this fails, the 15s health checker respawns archived sessions as real tmux
// sessions and real `claude` processes (ADR-001,
// superseded-rework-session-retirement). The table covers exactly the four
// statuses IsSuspended() omits; the control row proves live sessions are still
// recovered.
func TestHealthCheckerRecovery_ArchivedInstance_SkippedNotAutoRestarted(t *testing.T) {
	t.Parallel()
	archivedAt := time.Now()

	tests := []struct {
		name     string
		status   domain.Status
		archived bool
		// wantRecovery is the expected RecoveryAttempted on the second
		// checkSingleSession call (past the failure debounce).
		wantRecovery bool
	}{
		{name: "active_archived", status: domain.Active, archived: true},
		{name: "creating_archived", status: domain.Creating, archived: true},
		{name: "restoring_archived", status: domain.Restoring, archived: true},
		{name: "failed_archived", status: domain.Failed, archived: true},
		{name: "active_not_archived_control", status: domain.Active, archived: false, wantRecovery: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checker := NewSessionHealthChecker(nil)

			mock := &mockTmuxManager{hasSessionReturn: false} // TmuxAlive() is false
			inst := instance.NewWithData(fields.Data{Title: "archived-health-" + tt.name, Status: tt.status})
			if tt.archived {
				// Set before anything calls Snapshot(): it caches its first build.
				inst.ArchivedAt = &archivedAt
			}
			inst.MarkStarted()
			inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

			// Two calls: the first is below the failure debounce threshold, the
			// second reaches recoverMissingSession's Start(false).
			var last HealthCheckResult
			for i := 0; i < 2; i++ {
				last = checker.checkSingleSession(inst, nil)
			}

			if last.RecoveryAttempted != tt.wantRecovery {
				t.Errorf("RecoveryAttempted = %v, want %v (actions: %v)", last.RecoveryAttempted, tt.wantRecovery, last.Actions)
			}

			if !tt.archived {
				if mock.startCalls == 0 {
					t.Error("control: expected a live session's missing tmux session to still be recreated")
				}
				return
			}

			if mock.startCalls != 0 {
				t.Errorf("expected Start() never to be called for an archived instance, got %d calls", mock.startCalls)
			}
			found := false
			for _, a := range last.Actions {
				if strings.Contains(a, "archived") {
					found = true
				}
			}
			if !found {
				t.Errorf("expected an Actions entry naming the archived skip, got %v", last.Actions)
			}
			if got := inst.Snapshot().Status; got != tt.status {
				t.Errorf("Status = %v, want %v (the guard must not rewrite status)", got, tt.status)
			}
		})
	}
}

// A move quiesces the pane and then asserts it is gone; a recovery restart in between aborts the
// move with "the session pane is still alive".
func TestHealthCheckerRecovery_InFlightMove_SkippedNotAutoRestarted(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name         string
		guard        MoveGuard
		wantRecovery bool
	}{
		{name: "move_in_flight", guard: func(string) bool { return true }},
		{name: "no_move_control", guard: func(string) bool { return false }, wantRecovery: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checker := NewSessionHealthChecker(nil, WithMoveGuard(tt.guard))
			mock := &mockTmuxManager{hasSessionReturn: false}
			inst := instance.NewWithData(fields.Data{Title: "move-health-" + tt.name, UUID: "u-" + tt.name, Status: domain.Active})
			inst.MarkStarted()
			inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))

			var last HealthCheckResult
			for i := 0; i < 2; i++ {
				last = checker.checkSingleSession(inst, nil)
			}

			if last.RecoveryAttempted != tt.wantRecovery {
				t.Errorf("RecoveryAttempted = %v, want %v (actions: %v)", last.RecoveryAttempted, tt.wantRecovery, last.Actions)
			}
			if !tt.wantRecovery && mock.startCalls != 0 {
				t.Errorf("Start() called %d times for a session mid-move", mock.startCalls)
			}
		})
	}
}

func TestHealthChecker_should_LogMoveSkipOncePerInterval_When_TheMoveGuardFires(t *testing.T) {
	t.Parallel()
	now := time.Now()
	var logged []string
	checker := NewSessionHealthChecker(nil, WithMoveGuard(func(string) bool { return true }))
	checker.clock = func() time.Time { return now }
	checker.emitMoveSkip = func(title, uuid string) { logged = append(logged, title+"/"+uuid) }
	inst := instance.NewWithData(fields.Data{Title: "move-log", UUID: "u-move-log", Status: domain.Active})
	other := instance.NewWithData(fields.Data{Title: "move-log-2", UUID: "u-move-log-2", Status: domain.Active})

	for range 3 {
		checker.checkSingleSession(inst, nil)
	}
	checker.checkSingleSession(other, nil)
	if want := []string{"move-log/u-move-log", "move-log-2/u-move-log-2"}; !slices.Equal(logged, want) {
		t.Fatalf("logged %v, want %v (once per session, not once per tick)", logged, want)
	}

	now = now.Add(moveSkipLogInterval)
	checker.checkSingleSession(inst, nil)
	if len(logged) != 3 {
		t.Fatalf("logged %v, want a heartbeat after the interval", logged)
	}
}

func TestHealthChecker_should_NotLogMoveSkip_When_NoMoveHoldsTheSession(t *testing.T) {
	t.Parallel()
	checker := NewSessionHealthChecker(nil, WithMoveGuard(func(string) bool { return false }))
	checker.emitMoveSkip = func(string, string) { t.Error("logged a move skip for a session no move holds") }
	inst := instance.NewWithData(fields.Data{Title: "no-move-log", UUID: "u-no-move-log", Status: domain.Active})
	checker.checkSingleSession(inst, nil)
}

func TestHealthChecker_should_PruneMoveSkipEntries_When_TheirIntervalPassed(t *testing.T) {
	t.Parallel()
	now := time.Now()
	checker := NewSessionHealthChecker(nil, WithMoveGuard(func(string) bool { return true }))
	checker.clock = func() time.Time { return now }
	checker.emitMoveSkip = func(string, string) {}
	old := instance.NewWithData(fields.Data{Title: "prune-old", UUID: "u-prune-old", Status: domain.Active})
	fresh := instance.NewWithData(fields.Data{Title: "prune-new", UUID: "u-prune-new", Status: domain.Active})
	checker.checkSingleSession(old, nil)

	now = now.Add(moveSkipLogInterval)
	checker.checkSingleSession(fresh, nil)

	if _, kept := checker.moveSkipLogged["u-prune-old"]; kept {
		t.Errorf("entry for a session whose move ended was kept: %v", checker.moveSkipLogged)
	}
}
