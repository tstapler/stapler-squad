package driver

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/retrypolicy"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/queue"
)

// fakeLivenessProcessManager reuses stuckDialogProcessManager's full
// ProcessManager implementation (session_driver_test.go) and overrides only
// IsAlive, so classifyFailureReason's tests don't need to hand-roll every
// interface method. restoreRelease, when set, blocks RestoreWithWorkDir() until
// closed -- see
// TestRestartForRetry_..._TwoCallersRaceRetryInFlight for why a real
// concurrency test needs this.
type fakeLivenessProcessManager struct {
	stuckDialogProcessManager
	alive          bool
	restoreRelease chan struct{}
	// onRestore runs inside RestoreWithWorkDir, i.e. mid-restartForRetry.
	onRestore func()
}

func (m *fakeLivenessProcessManager) IsAlive() bool               { return m.alive }
func (m *fakeLivenessProcessManager) HasLiveSessionNoCache() bool { return m.alive }

func (m *fakeLivenessProcessManager) RestoreWithWorkDir(dir string) error {
	if m.restoreRelease != nil {
		<-m.restoreRelease
	}
	if m.onRestore != nil {
		m.onRestore()
	}
	return m.stuckDialogProcessManager.RestoreWithWorkDir(dir)
}

func TestClassifyFailureReason_should_ReturnTmuxExited_When_ProcessManagerNotAlive(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{Title: "t"})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
	if got := instance.ClassifyFailureReason(inst); got != "tmux_exited" {
		t.Errorf("classifyFailureReason = %q, want tmux_exited", got)
	}
}

func TestClassifyFailureReason_should_ReturnCrashed_When_ProcessManagerAlive(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{Title: "t"})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	if got := instance.ClassifyFailureReason(inst); got != "crashed" {
		t.Errorf("classifyFailureReason = %q, want crashed", got)
	}
}

func TestRetryNow_should_ResetRetryStateAndTransitionToActive_When_CalledFromPermanentlyFailed(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	inst.RetryAttempt = 3
	inst.RetryMaxAttempts = 3
	inst.LastFailureReason = "crashed"

	// A live (alive:true) process manager takes restartForRetry's cold-recovery
	// branch's "restore existing tmux session" sub-path (RecoverFromStopped +
	// StopController + Start(false), see TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_...
	// below for the branch-selection assertion itself); Start(false) on a bare
	// Instance with a fake ProcessManager succeeds end-to-end.
	err := inst.RetryNow("/tmp")
	if err != nil {
		t.Errorf("RetryNow() err = %v, want nil", err)
	}

	if inst.RetryAttempt != 0 {
		t.Errorf("RetryAttempt = %d, want 0 after RetryNow", inst.RetryAttempt)
	}
	if !inst.NextRetryAt.IsZero() {
		t.Error("NextRetryAt should be cleared after RetryNow")
	}
	if inst.Status != domain.Active {
		t.Errorf("Status = %v, want Active after a successful RetryNow", inst.Status)
	}
}

// TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_When_CalledFromPermanentlyFailedWithDeadSession
// replaces a prior version of this test that sidestepped the actual bug: it
// called RetryNow() from PermanentlyFailed and only asserted that RetryState
// was reset, explicitly declining to check which restart path ran ("Restart()
// ... is expected to error ... not this test's concern"). That let a real bug
// go untested — RetryNow() used to set Status = Active BEFORE calling
// restartForRetry, so restartForRetry's own GetEffectiveStatus() branch check
// always saw Active and always took the Restart()-in-place path, never the
// RecoverFromStopped()+Start() cold-recovery path meant for a
// PermanentlyFailed/Stopped session with a dead pane (session/instance/retry_state.go's
// restartForRetry). This test proves the correct branch is taken by relying on
// a real, observable divergence between the two: Restart() immediately returns
// ErrCannotRestart when i.started is false (as it is here, simulating a
// process that crashed and was never marked started again) without touching
// Status at all, whereas RecoverFromStopped()+Start() resets Status to
// Creating and then advances it to Active on success — regardless of
// i.started's prior value.
func TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_When_CalledFromPermanentlyFailedWithDeadSession(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
	inst.RetryAttempt = 3
	inst.RetryMaxAttempts = 3
	inst.LastFailureReason = "crashed"
	// started is left at its zero value (false): if the bug regresses and
	// Restart() is wrongly taken, Restart() bails out immediately with
	// ErrCannotRestart and Status is left untouched at PermanentlyFailed.

	err := inst.RetryNow("/tmp")
	if errors.Is(err, instance.ErrCannotRestart) {
		t.Fatalf("RetryNow() err = %v: took the Restart()-in-place path instead of RecoverFromStopped()+Start() — the PermanentlyFailed/dead-session branch-selection bug has regressed", err)
	}
	if err != nil {
		t.Fatalf("RetryNow() err = %v, want nil (cold-recovery Start() should succeed against the fake ProcessManager)", err)
	}
	if inst.Status != domain.Active {
		t.Errorf("Status = %v, want Active — RecoverFromStopped()+Start() should have advanced Creating→Active", inst.Status)
	}
	if !inst.Started() {
		t.Error("Started() = false, want true after a successful cold-recovery Start()")
	}
}

// TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_When_CalledFromFailed
// is TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_When_CalledFromPermanentlyFailedWithDeadSession's
// sibling for the Failed status (the stale-creation sweeper's terminal
// status, distinct from PermanentlyFailed — see instance.go's Failed doc
// comment and state_machine.go's registered Failed→Creating edge).
// restartForRetry's cold-recovery branch used to check only
// Stopped/PermanentlyFailed, so RetryNow()/"Retry now" against a Failed
// session fell into the Restart()-in-place branch instead and always
// returned ErrCannotRestart ("session cannot be restarted in current
// state") — the session could never be revived, only deleted and
// recreated. This proves the fix: restartForRetry must treat Failed the
// same as PermanentlyFailed/Stopped.
func TestRetryNow_should_TakeRecoverFromStoppedAndStartPath_When_CalledFromFailed(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.Failed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
	inst.LastFailureReason = "cold restore Start failed: executable file not found in $PATH"
	// started is left at its zero value (false): if the bug regresses and
	// Restart() is wrongly taken, Restart() bails out immediately with
	// ErrCannotRestart and Status is left untouched at Failed.

	err := inst.RetryNow("/tmp")
	if errors.Is(err, instance.ErrCannotRestart) {
		t.Fatalf("RetryNow() err = %v: took the Restart()-in-place path instead of RecoverFromStopped()+Start() — the Failed/dead-session branch-selection bug has regressed", err)
	}
	if err != nil {
		t.Fatalf("RetryNow() err = %v, want nil (cold-recovery Start() should succeed against the fake ProcessManager)", err)
	}
	if inst.Status != domain.Active {
		t.Errorf("Status = %v, want Active — RecoverFromStopped()+Start() should have advanced Creating→Active", inst.Status)
	}
	if !inst.Started() {
		t.Error("Started() = false, want true after a successful cold-recovery Start()")
	}
}

// TestRestartForRetry_should_RecreateMissingWorktree_When_DirectoryWasDeleted
// is the regression test for the "aimee crash loop" fix: a session whose git
// worktree directory was deleted from disk (e.g. a pruned worktree) used to
// fail identically forever on every "Retry now" click, since Start(false) —
// the warm-restart path restartForRetry takes for PermanentlyFailed/Stopped
// — never recreates a worktree the way first-time setup does. restartForRetry
// must detect the missing directory and call gitwt.Manager.Setup() to
// recreate it before Start() runs.
func TestRestartForRetry_should_RecreateMissingWorktree_When_DirectoryWasDeleted(t *testing.T) {
	t.Parallel()
	repoPath := fixturetest.SetupTestRepository(t)

	wt, _, err := git.NewGitWorktree(repoPath, "retry-worktree-recreate")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	worktreePath := wt.GetWorktreePath()

	// Simulate a pruned/deleted worktree directory — the exact scenario
	// tmux.ErrWorkDirMissing guards against.
	require.NoError(t, os.RemoveAll(worktreePath))
	if _, statErr := os.Stat(worktreePath); !os.IsNotExist(statErr) {
		t.Fatalf("precondition failed: worktree directory still exists after RemoveAll: %v", statErr)
	}

	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
		Path:   repoPath,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
	inst.GitManager().SetWorktree(wt)
	inst.RetryAttempt = 3
	inst.RetryMaxAttempts = 3
	inst.LastFailureReason = "crashed"

	retryErr := inst.RetryNow("/tmp")

	require.NoError(t, retryErr)
	_, statErr := os.Stat(worktreePath)
	require.NoError(t, statErr, "restartForRetry should have recreated the missing worktree directory before Start()")
}

// TestRestartForRetry_should_FailFast_When_WorktreeRecreationFails covers the
// converse of the test above: if gitwt.Manager.Setup() itself fails
// (e.g. the repo backing the worktree is gone too), restartForRetry must
// fail immediately rather than still calling Start(false) against a
// directory it just failed to recreate — that would just repeat the
// identical ErrWorkDirMissing failure and make "Retry now" look like it
// silently did nothing.
func TestRestartForRetry_should_FailFast_When_WorktreeRecreationFails(t *testing.T) {
	t.Parallel()
	// Not a real git repository — Setup() fails at OpenRepo before ever
	// reaching Start(false).
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "nonexistent-worktree")
	wt := fixturetest.NewTestGitWorktree(repoPath, worktreePath)

	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
		Path:   repoPath,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
	inst.GitManager().SetWorktree(wt)
	inst.RetryAttempt = 3
	inst.RetryMaxAttempts = 3
	inst.LastFailureReason = "crashed"

	retryErr := inst.RetryNow("/tmp")

	require.Error(t, retryErr, "RetryNow must fail when worktree recreation fails, not silently proceed to a doomed Start()")
	require.NotEqual(t, domain.Active, inst.Status, "a failed worktree recreation must not be reported as a successful restart")
}

// TestRetryNow_should_BypassPendingBackoffDelay_When_CalledMidBackoffWait covers
// AC6's actual "ignoring the current backoff delay" case: a session between
// automated attempts (NextRetryAt scheduled minutes in the future, not yet
// PermanentlyFailed) should restart immediately when RetryNow is called,
// rather than waiting for NextRetryAt to elapse. The prior tests in this file
// only exercised the PermanentlyFailed (exhausted) starting state.
func TestRetryNow_should_BypassPendingBackoffDelay_When_CalledMidBackoffWait(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.Stopped,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	inst.RetryAttempt = 1
	inst.RetryMaxAttempts = 3
	inst.LastFailureReason = "crashed"
	inst.NextRetryAt = time.Now().Add(5 * time.Minute)

	err := inst.RetryNow("/tmp")
	if err != nil {
		t.Fatalf("RetryNow() err = %v, want nil", err)
	}
	if !inst.NextRetryAt.IsZero() {
		t.Error("NextRetryAt should be cleared immediately by RetryNow, not left pending — the whole point of AC6 is bypassing the wait")
	}
	if inst.Status != domain.Active {
		t.Errorf("Status = %v, want Active — RetryNow should restart immediately rather than waiting out NextRetryAt", inst.Status)
	}
}

func TestRetryNow_should_ReturnErrRetryInFlight_When_RetryInFlightAlreadyClaimed(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	inst.SetRetryInFlightForTest(true) // simulate an in-flight restart

	err := inst.RetryNow("/tmp")
	if !errors.Is(err, instance.ErrRetryInFlight) {
		t.Errorf("RetryNow() err = %v, want ErrRetryInFlight", err)
	}
}

// TestRestartForRetry_should_PreventConcurrentRestart_When_TwoCallersRaceRetryInFlight
// was flaky under full-package-suite load: restartForRetry's synchronous work
// (RecoverFromStopped/StopController/Start/pm().RestoreWithWorkDir, all
// near-instant with this mock) could complete -- including the deferred
// retryInFlight.Store(false) release -- before the scheduler ever ran the
// second goroutine's CompareAndSwap, especially when this test's two
// goroutines are competing for CPU time against dozens of other packages'
// parallel tests. That isn't a bug in the CAS guard (mutual exclusion is
// still correctly enforced whenever the two calls actually overlap); it's a
// test that needs its critical section to have nonzero, real duration to
// make that overlap reliable regardless of system load. restoreRelease holds
// pm().RestoreWithWorkDir open while retryInFlight is held until the second
// caller has been observed losing its CAS, without relying on scheduler timing.
func TestRestartForRetry_should_PreventConcurrentRestart_When_TwoCallersRaceRetryInFlight(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.Stopped,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{
		alive:          true,
		restoreRelease: release,
	})
	policy := retrypolicy.RetryPolicy{Enabled: true, MaxAttempts: 3, RetryOn: []string{"crashed"}}

	results := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			results <- restartForRetry(inst, "/tmp", "continue", policy, make(chan struct{}))
		}()
	}
	close(start)

	// The winner is parked inside Restore holding retryInFlight, so the first
	// result to arrive is necessarily the loser's. Release the winner after.
	var inFlightCount, otherCount int
	for i := range 2 {
		err := <-results
		if errors.Is(err, instance.ErrRetryInFlight) {
			inFlightCount++
		} else {
			otherCount++
		}
		if i == 0 {
			close(release)
		}
	}
	if inFlightCount != 1 {
		t.Errorf("expected exactly 1 of 2 concurrent restartForRetry calls to observe ErrRetryInFlight, got %d (other=%d)", inFlightCount, otherCount)
	}
}

// newCrashLoopInstance builds the Instance/ReviewQueue/notifier fixture shared
// by the crash-loop test's escalating-retry and exhaustion phases.
func newCrashLoopInstance() (*instance.Instance, *queue.ReviewQueue, *sessiontest.FakeNotifier) {
	rq := queue.NewReviewQueue()
	notifier := &sessiontest.FakeNotifier{}
	inst := (instance.NewWithData(fields.Data{
		Title:  "crash-loop",
		UUID:   "test-uuid-crash-loop",
		Status: domain.Active,
	})).WithReviewQueueForTest(rq)
	inst.RetryMaxAttempts = 3
	inst.SetNotifier(notifier)
	return inst, rq, notifier
}

// assertCrashRetryScheduled drives handleDriverFailure for one simulated
// crash and checks the resulting attempt count/status/history, plus that the
// scheduled backoff delay falls within the jittered window and grew over the
// previous attempt's delay. It returns the delay so the caller can feed it
// back in as prevDelay for the next attempt.
func assertCrashRetryScheduled(t *testing.T, inst *instance.Instance, attempt int, policy retrypolicy.RetryPolicy, prevDelay time.Duration) time.Duration {
	t.Helper()
	before := time.Now()
	handleDriverFailure(inst, "/tmp", policy, "crashed", make(chan struct{}))

	if inst.RetryAttempt != attempt {
		t.Fatalf("after crash #%d: RetryAttempt = %d, want %d", attempt, inst.RetryAttempt, attempt)
	}
	if inst.Status == domain.PermanentlyFailed {
		t.Fatalf("after crash #%d: session marked PermanentlyFailed too early (max_attempts=3)", attempt)
	}
	if len(inst.RetryHistory) != attempt {
		t.Fatalf("after crash #%d: len(RetryHistory) = %d, want %d", attempt, len(inst.RetryHistory), attempt)
	}

	delay := inst.NextRetryAt.Sub(before)
	base := policy.InitialDelay * time.Duration(int64(1)<<uint(attempt-1))
	if base > policy.MaxDelay {
		base = policy.MaxDelay
	}
	// backoffDelay applies +/-10% jitter (defaultJitterFraction); allow a
	// generous slop on top for wall-clock scheduling noise between
	// `before` and handleDriverFailure's own now.
	lower := time.Duration(float64(base)*0.9) - time.Second
	upper := time.Duration(float64(base)*1.1) + time.Second
	if delay < lower || delay > upper {
		t.Errorf("after crash #%d: backoff delay = %v, want in [%v, %v] (base %v)", attempt, delay, lower, upper, base)
	}
	if attempt > 1 && delay <= prevDelay/2 {
		t.Errorf("after crash #%d: backoff delay %v did not increase over previous attempt's %v", attempt, delay, prevDelay)
	}

	// The real driver poll loop clears NextRetryAt once it consumes a
	// pending retry and restarts the session (ClearNextRetryAt, called
	// from the restart path) — simulate that here so the next simulated
	// crash starts from a clean pending-retry state.
	inst.NextRetryAt = time.Time{}
	return delay
}

// TestSessionDriver_should_RetryThreeTimesWithIncreasingBackoffThenPermanentlyFail_When_SessionCrashesRepeatedly
// is AC1's full-assembly test: the per-function unit tests above (evaluateSessionRetry,
// backoffDelay, markSessionPermanentlyFailed) each pass in isolation, but nothing
// previously drove handleDriverFailure end-to-end across a whole crash-loop episode with
// a policy of max_attempts=3 to confirm the pieces compose correctly — that each
// successive crash actually schedules a longer backoff than the last (not just that
// backoffDelay(n) > backoffDelay(n-1) in the abstract), that the transition to
// PermanentlyFailed happens exactly on the attempt after the cap, and that the resulting
// notification fires exactly once even if the driver observes the already-failed session
// again on a later tick.
func TestSessionDriver_should_RetryThreeTimesWithIncreasingBackoffThenPermanentlyFail_When_SessionCrashesRepeatedly(t *testing.T) {
	t.Parallel()
	inst, rq, notifier := newCrashLoopInstance()

	policy := retrypolicy.RetryPolicy{
		Enabled:      true,
		MaxAttempts:  3,
		RetryOn:      []string{"crashed"},
		InitialDelay: 30 * time.Second,
		MaxDelay:     300 * time.Second,
	}

	var prevDelay time.Duration
	for attempt := 1; attempt <= 3; attempt++ {
		prevDelay = assertCrashRetryScheduled(t, inst, attempt, policy, prevDelay)
	}

	// A 4th crash arrives with RetryAttempt already at the resolved cap (3):
	// evaluateSessionRetry must now return retryDecisionExhausted rather than
	// scheduling a 4th backoff.
	handleDriverFailure(inst, "/tmp", policy, "crashed", make(chan struct{}))

	if inst.Status != domain.PermanentlyFailed {
		t.Fatalf("Status = %v, want PermanentlyFailed after exhausting max_attempts", inst.Status)
	}
	if len(notifier.Calls) != 1 {
		t.Fatalf("notifier calls = %d, want exactly 1", len(notifier.Calls))
	}
	if _, found := rq.Get(inst.UUID); !found {
		t.Error("expected a ReviewQueue entry for the permanently-failed session")
	}

	// A later observation of the already-PermanentlyFailed session (e.g. the
	// driver loop ticking again before it stops) must not re-fire the
	// one-shot notification.
	handleDriverFailure(inst, "/tmp", policy, "crashed", make(chan struct{}))
	if len(notifier.Calls) != 1 {
		t.Errorf("notifier calls after redundant failure observation = %d, want still 1 (edge-triggered, no re-fire)", len(notifier.Calls))
	}
}

// A PermanentlyFailed session that never started this process (boot Start
// rejected PermanentlyFailed -> Active) must still be restartable by the user,
// e.g. "migrate to tymux" via RestartSession; it used to fail with ErrCannotRestart.
func TestRestart_should_RecoverAndActivate_When_PermanentlyFailedAndNotStarted(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.Status{domain.PermanentlyFailed, domain.Failed} {
		t.Run(status.String(), func(t *testing.T) {
			t.Parallel()
			inst := (instance.NewWithData(fields.Data{
				Title:  "t",
				Path:   "/tmp",
				Status: status,
			})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})

			if err := inst.Restart(false, ""); err != nil {
				t.Fatalf("Restart() err = %v, want nil", err)
			}
			if inst.Status != domain.Active {
				t.Errorf("Status = %v, want Active", inst.Status)
			}
			if !inst.Started() {
				t.Error("Started() = false, want true")
			}
		})
	}
}

// Stopped is a deliberate state and Active/Paused with started=false is a load
// anomaly; neither may be revived through Restart.
func TestRestart_should_ReturnErrCannotRestart_When_NotStartedAndNotPermanentlyFailedOrFailed(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.Status{domain.Stopped, domain.Active, domain.Paused} {
		t.Run(status.String(), func(t *testing.T) {
			t.Parallel()
			inst := (instance.NewWithData(fields.Data{Title: "t", Path: "/tmp", Status: status})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: false})
			if err := inst.Restart(false, ""); !errors.Is(err, instance.ErrCannotRestart) {
				t.Fatalf("Restart() err = %v, want ErrCannotRestart", err)
			}
			if inst.Status != status {
				t.Errorf("Status = %v, want unchanged %v", inst.Status, status)
			}
		})
	}
}

// A restart that fails after the terminal reset must hand the session back as
// PermanentlyFailed so the user can retry, not strand it in Creating.
type failingStartProcessManager struct{ fakeLivenessProcessManager }

func (m *failingStartProcessManager) Start(string) error { return errors.New("boom") }

func TestRestart_should_RestoreTerminalStatus_When_StartFailsAfterRecover(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Path:   "/tmp",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&failingStartProcessManager{})
	if err := inst.Restart(false, ""); err == nil {
		t.Fatal("Restart() err = nil, want the Start failure")
	}
	if inst.Status != domain.PermanentlyFailed {
		t.Errorf("Status = %v, want PermanentlyFailed restored", inst.Status)
	}
	if inst.Started() {
		t.Error("Started() = true, want false")
	}
}

// A continuation goroutine spawned by restartForRetry must clear the running flag when it exits,
// else StartSessionDriver is a permanent no-op for the instance.
func TestRestartForRetry_should_ClearDriverRunning_When_ContinuationExits(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	inst.RetryAttempt = 3
	inst.RetryMaxAttempts = 3
	require.NoError(t, inst.RetryNow("/tmp"))

	inst.Driver().Stop()
	inst.Driver().Join()

	require.False(t, SessionDriverRunningForTest(inst),
		"driverRunning stays true after the retry continuation exited, blocking every later StartSessionDriver")
}

// The in-loop handoff: a real driver fires its scheduled retry, hands off to a continuation and
// exits; once the continuation exits too, a later StartSessionDriver must start a driver.
func TestRunSessionDriver_should_AllowRestart_When_RetryContinuationExited(t *testing.T) {
	inst := instance.NewWithData(fields.Data{Title: "handoff", Status: domain.Stopped})
	inst.NextRetryAt = time.Now().Add(-time.Minute)
	inst.RetryAttempt = 1
	// Mid-restart, mark the instance destroyed (without Driver().Stop, which would set
	// the destroyed mark): both the original driver and the continuation then exit at their next
	// tick gate, so Join below observes a fully quiescent instance without any sleeping.
	inst.SetProcessManagerForTest(&fakeLivenessProcessManager{alive: true, onRestore: func() { inst.SetDestroyedForTest(true) }})
	shrinkDriverTiming(t)

	StartSessionDriver(inst, "/tmp")
	inst.Driver().Join()

	require.False(t, inst.IsRetryPending(), "the driver never fired the scheduled retry; the handoff did not happen")
	require.False(t, SessionDriverRunningForTest(inst), "driverRunning left set after every driver goroutine exited")

	inst.SetDestroyedForTest(false)
	var started atomic.Int32
	SetSessionDriverStartHookForTest(func(*instance.Instance) { started.Add(1) })
	t.Cleanup(func() { SetSessionDriverStartHookForTest(nil) })
	StartSessionDriver(inst, "/tmp")
	t.Cleanup(func() { inst.Driver().Stop(); inst.Driver().Join() })
	require.Equal(t, int32(1), started.Load(), "a later StartSessionDriver was refused after the continuation exited")
}

// restartForRetry after Destroy must not spawn a continuation that nothing will stop.
func TestRestartForRetry_should_NotSpawnContinuation_When_DriverDestroyed(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{
		Title:  "t",
		Status: domain.PermanentlyFailed,
	})).WithProcessManagerForTest(&fakeLivenessProcessManager{alive: true})
	inst.Driver().Stop() // what Destroy does
	require.NoError(t, inst.RetryNow("/tmp"))

	require.False(t, SessionDriverRunningForTest(inst))
	require.Zero(t, inst.Driver().Goroutines())
	inst.Driver().Join()
}

// A driver that hands off to a continuation exits first; the running flag must stay set until the
// continuation exits too, or a second driver could start alongside it.
func TestDriverGoroutineExited_should_KeepDriverRunning_When_ContinuationStillRuns(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "t"})
	_, err := inst.Driver().Begin()
	require.NoError(t, err)

	_, ok := inst.Driver().RegisterContinuation(nil) // restartForRetry spawns the continuation
	require.True(t, ok)
	inst.Driver().Finish() // the original driver returns
	require.True(t, SessionDriverRunningForTest(inst), "cleared while the continuation still runs")

	inst.Driver().Finish() // continuation returns
	require.False(t, SessionDriverRunningForTest(inst))
}

// A real StartSessionDriver followed by a continuation must count both goroutines, so the first
// one to exit cannot clear the running flag under the other.
func TestStartSessionDriver_should_CountInitialDriver_When_ContinuationRegistered(t *testing.T) {
	inst := (instance.NewWithData(fields.Data{Title: "count", Status: domain.Active})).WithProcessManagerForTest(&stuckDialogProcessManager{})
	inst.MarkStarted()
	shrinkDriverTiming(t)

	StartSessionDriver(inst, "/tmp")
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		inst.Driver().Stop()
		inst.Driver().Join()
	})
	_, ok := inst.Driver().RegisterContinuation(nil)
	require.True(t, ok)
	go func() {
		defer inst.Driver().Finish()
		<-release
	}()

	got := inst.Driver().Goroutines()
	require.Equal(t, 2, got, "StartSessionDriver did not count its own goroutine")
}
