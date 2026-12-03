package instance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// TestStartController_DoesNotRaceWithDestroy is the regression guard for the
// TOCTOU-closing i.destroyed.Load() guards in StartController (see the doc
// comments at their call sites in instance_controller.go): CreateSession's
// async init goroutine can call StartController well after the RPC returned,
// racing a fast-following DeleteSession's Destroy(). Destroy() sets
// i.destroyed before doing anything else, so StartController's guards must
// observe that and refuse to register a controller no one is left to stop.
//
// Runs many iterations with fresh instances so -race and Go's scheduler have
// repeated chances to interleave StartController's pre-registration check
// with Destroy()'s i.destroyed.Store(true), rather than relying on a single
// lucky (or unlucky) execution to hit the narrow window.
func TestStartController_DoesNotRaceWithDestroy(t *testing.T) {
	t.Parallel()

	const iterations = 50
	for i := 0; i < iterations; i++ {
		inst := newControllerRaceTestInstance(t, "controller-destroy-race-test")

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = inst.StartController()
		}()
		go func() {
			defer wg.Done()
			_ = inst.Destroy()
		}()
		wg.Wait()

		// Whichever goroutine "won", the instance must end up destroyed with
		// no controller left registered -- a controller surviving a completed
		// Destroy() call is exactly the leak (nothing left to stop it) the
		// guards exist to prevent.
		assert.True(t, inst.destroyed.Load(), "instance must be marked destroyed after Destroy() returns")
		assert.False(t, inst.controllerManager.HasController(), "no controller should remain registered once Destroy() has completed")
	}
}

// newControllerRaceTestInstance builds a minimal Instance suitable for
// exercising StartController/Destroy concurrently: a status manager is wired
// so StartController's "no status manager" short-circuit doesn't mask the
// destroyed-guard check, and started is set so StartController proceeds past
// its "not started yet" short-circuit. All other subsystems (tmux session,
// git worktree, VNC/CDP) are left unset; the destroy chain's KillSession and
// CleanupWorktree calls no-op safely against a bare Instance with no real
// backing tmux session or worktree.
func newControllerRaceTestInstance(t *testing.T, title string) *Instance {
	t.Helper()
	inst := NewWithData(fields.Data{Title: title})
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	inst.started().Store(true)
	return inst
}

// TestStartController_RefusesAfterDestroy is the sequential (non-racy)
// companion to TestStartController_DoesNotRaceWithDestroy: proves the guard's
// logic in isolation -- once destroyed is set, StartController must not
// register a controller, deterministically and without depending on
// goroutine interleaving.
func TestStartController_RefusesAfterDestroy(t *testing.T) {
	t.Parallel()

	inst := newControllerRaceTestInstance(t, "controller-refuses-after-destroy-test")
	inst.destroyed.Store(true)

	err := inst.StartController()

	require.NoError(t, err)
	assert.False(t, inst.controllerManager.HasController(), "StartController must not register a controller once the instance is destroyed")
}

// TestStopController_StopsLivePiStatusSourceRegardlessOfProgramOrFlag is the
// regression guard for Bug 2 (architecture + idiom review, BLOCKER): routing
// in StopController/stopControllerLocked used to re-evaluate
// pi support -- IsPi(i.Program) && the live pi-support feature
// flag -- instead of checking whether a PiStatusSource was actually
// registered. That meant a mid-flight flag disable (or, as exercised here, a
// program value that no longer resolves via IsPi) could route to the
// Claude-controller branch and skip stopping the pi source entirely, leaking the
// still-running PiStatusSource's subprocess/goroutines and breaking
// the pi session ID (a still-running source keeps writing it); the check is
// safe because Stop() already joined the only writer goroutine.
//
// This test registers a real, running PiStatusSource directly on
// the pi state (bypassing StartController and its support check entirely, so
// the test result cannot depend on the current value of IsPi(i.Program) or
// the feature flag) and asserts StopController() still calls Stop() on it --
// observed via the subprocess actually being killed and the reader/wait
// goroutines joining (src.Stop() returning, which blocks on p.wg.Wait()).
func TestStopController_StopsLivePiStatusSourceRegardlessOfProgramOrFlag(t *testing.T) {
	t.Parallel()

	inst := NewWithData(fields.Data{Title: "stop-controller-live-pi-source-test", Program: "not-pi-and-flag-irrelevant"})
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())

	src := pisession.NewPiStatusSource(inst.Title, func() *exec.Cmd {
		return safeexec.CommandContext(context.Background(), "sleep", "100")
	})
	require.NoError(t, src.Start())
	inst.piState.SetSourceForTest(src)

	// Sanity check: pi is unsupported here (Program doesn't
	// resolve via IsPi), which is exactly the condition that used to make
	// StopController skip stopping the pi source.
	require.False(t, inst.piState.Supported(inst.Program), "test setup: pi must be unsupported to exercise the Bug 2 routing gap")

	inst.StopController()

	assert.False(t, inst.piState.Running(), "StopController must clear the live PiStatusSource even when pi is unsupported")

	// src.Stop() is idempotent and blocks on p.wg.Wait(); calling it again
	// here should return immediately (already stopped) rather than hang,
	// confirming the reader/wait goroutines were actually joined by
	// StopController's call, not left running.
	done := make(chan struct{})
	go func() {
		src.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("src.Stop() did not return promptly -- PiStatusSource's goroutines were not actually stopped by StopController")
	}
}

// writeFakePiBinary writes an executable script named exactly "pi" (so
// IsPi(i.Program) resolves true) that records its own PID to pidLogFile
// (via the inherited PID_LOG_FILE env var, set by the caller) before
// sleeping, so a test can count how many real OS subprocesses a
// StartController race actually spawned.
func writeFakePiBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "pi")
	script := "#!/bin/sh\necho $$ >> \"$PID_LOG_FILE\"\nexec sleep 100\n"
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return path
}

// TestStartController_PiStatusSourceNoDoubleStart is the regression guard
// for Blocker 2 (independent review pass on PR #685): State.Start's
// check-then-act on the status source used to have no lock, so two
// concurrent StartController() calls on the same pi-backed instance could
// both observe no source, both spawn a subprocess + reader/wait
// goroutine pair via src.Start(), and have the loser's *PiStatusSource
// silently discarded by the winner's Store() -- its subprocess and
// goroutines never Stop()-ed, leaking for the life of the process.
//
// This proves the fix (pisession's start mutex held across the whole check-then-act
// sequence) by actually counting real OS subprocesses spawned by a fake
// "pi" binary that records its own PID on launch: with the fix in place,
// racing two StartController() calls can only ever result in exactly one
// subprocess -- there is no "second, unlinked" subprocess to separately
// Stop(), which is a stronger guarantee than merely stopping a leak after
// the fact. Runs many iterations so the goroutine scheduler gets repeated
// chances at both possible orderings.
func TestStartController_PiStatusSourceNoDoubleStart(t *testing.T) {
	origFlag := config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, true))
	defer func() {
		_ = config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, origFlag)
	}()

	const iterations = 20
	for iter := 0; iter < iterations; iter++ {
		iter := iter
		t.Run(fmt.Sprintf("iter-%d", iter), func(t *testing.T) {
			fakePi := writeFakePiBinary(t)
			pidLogFile := filepath.Join(t.TempDir(), "pids.log")
			require.NoError(t, os.Setenv("PID_LOG_FILE", pidLogFile))
			defer func() { _ = os.Unsetenv("PID_LOG_FILE") }()

			inst := NewWithData(fields.Data{Title: fmt.Sprintf("pi-start-race-%d", iter), Program: fakePi})
			inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
			inst.started().Store(true)
			require.True(t, inst.piState.Supported(inst.Program), "test setup: pi must be supported to exercise the race")

			var wg sync.WaitGroup
			wg.Add(2)
			errs := make(chan error, 2)
			for range 2 {
				go func() {
					defer wg.Done()
					errs <- inst.StartController()
				}()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				assert.NoError(t, err, "StartController() should not error")
			}

			// Give the (at most one) spawned subprocess a moment to record its
			// PID before counting. Bumped from 5s to 15s (BUG-099): the 5s
			// margin was already a bump from an original 2s for shared-machine
			// load, but local timing under a cold test binary still showed
			// individual iterations taking 4+ seconds end-to-end (fork/exec +
			// shell startup + StopController's Kill()/Wait() join) before
			// settling to ~0.13s once warm -- close enough to the old 5s
			// ceiling that any additional load (CI runner contention, EDR/AV
			// on-access scanning of a freshly-written executable, concurrent
			// `go build`/`go test`) can push a still-real subprocess spawn
			// past the deadline and produce a false "zero PIDs" failure that
			// looks identical to the double-start bug this test guards
			// against. See BUG-099 for the investigation that ruled out
			// PR #697's commits (787a61165, a440ebce0, 292b086e2 -- none
			// touch instance_controller.go/pisession/pi.go/
			// pisession/status_source.go/this test file) as the cause.
			var pidLines []string
			pidsRecorded := func() bool {
				data, readErr := os.ReadFile(pidLogFile)
				if readErr == nil && len(strings.TrimSpace(string(data))) > 0 {
					pidLines = strings.Fields(strings.TrimSpace(string(data)))
					return true
				}
				return false
			}
			// Don't Fatal on timeout: the cleanup below must still kill any stray PID.
			if waitErr := wait.WaitForCondition(pidsRecorded, wait.WaitConfig{Timeout: 15 * time.Second, PollInterval: 10 * time.Millisecond, Description: "subprocess PID recorded"}); waitErr != nil {
				t.Errorf("no subprocess PID was recorded within the deadline: %v", waitErr)
			}

			assert.Len(t, pidLines, 1, "exactly one real subprocess should have been spawned across both concurrent StartController() calls, got PIDs: %v", pidLines)
			assert.True(t, inst.piState.Running(), "a PiStatusSource must be registered after StartController()")

			// Cleanup: stop the registered source, then forcibly kill any PID
			// this iteration recorded (belt-and-suspenders in case the
			// assertion above already failed and left an extra process
			// running).
			inst.StopController()
			for _, pidStr := range pidLines {
				var pid int
				if _, scanErr := fmt.Sscanf(pidStr, "%d", &pid); scanErr == nil {
					if proc, findErr := os.FindProcess(pid); findErr == nil {
						_ = proc.Kill()
					}
				}
			}
		})
	}
}
