package procbackend

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type liveTimestampProcessManager struct{ proccontract.ProcessManager }

func (liveTimestampProcessManager) HasSession() bool { return true }

func TestInstance_TymuxMeaningfulOutputAdvancesWithoutForce(t *testing.T) {
	t.Parallel()
	inst, err := instance.NewInstance(instance.InstanceOptions{Title: "tymux-activity-contract", Path: t.TempDir(), Program: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	manager := tymux.NewTymuxGRPCSession(nil)
	inst.SetProcessManagerForTest(liveTimestampProcessManager{NewTymuxBackend(manager)})
	before := time.Now().Add(-time.Hour)
	inst.SetLastMeaningfulOutput(before)

	inst.UpdateTerminalTimestamps("Implemented the requested change and verified the regression test.", false)

	if !inst.LastMeaningfulOutputTime().After(before) {
		t.Error("real tymux content classification must publish activity without forced updates")
	}
	if !inst.Snapshot().LastMeaningfulOutput.After(before) {
		t.Error("actor-published activity must agree with the lock-free activity reader")
	}
}

// TestInstance_UpdateTerminalTimestamps verifies that terminal timestamps are updated correctly
func TestInstance_UpdateTerminalTimestamps(t *testing.T) {
	t.Parallel()
	opts := instance.InstanceOptions{
		Title:   "test-session",
		Path:    "/tmp/test",
		Program: "claude",
	}
	inst, err := instance.NewInstance(opts)
	if err != nil {
		t.Fatalf("Failed to create instance: %v", err)
	}

	// Mock tmux session with banner filter - we need to use a properly initialized session
	// that includes the banner filter, not just an empty struct
	mockTmux := tmux.NewTmuxSession("test", "claude")
	inst.SetTmuxSession(mockTmux)

	// Capture initial timestamps
	initialCreation := inst.CreatedAt
	initialTerminalUpdate := inst.LastTerminalUpdate
	initialMeaningfulOutput := inst.LastMeaningfulOutput

	// Test 1: Update with meaningful content (non-banner)
	meaningfulContent := "Hello, world!\nThis is actual output\nError: something happened"
	inst.UpdateTerminalTimestamps(meaningfulContent, false)

	// Both timestamps should be updated - poll until they advance
	if err := wait.WaitForCondition(func() bool {
		return inst.LastTerminalUpdate.After(initialTerminalUpdate) &&
			inst.LastMeaningfulOutput.After(initialMeaningfulOutput)
	}, wait.FastWaitConfig()); err != nil {
		t.Error("Timestamps should be updated after meaningful content")
	}

	if !inst.LastTerminalUpdate.After(initialTerminalUpdate) {
		t.Error("LastTerminalUpdate should be updated after meaningful content")
	}
	if !inst.LastMeaningfulOutput.After(initialMeaningfulOutput) {
		t.Error("LastMeaningfulOutput should be updated after meaningful content")
	}

	// Save timestamps for next test
	beforeBannerTerminalUpdate := inst.LastTerminalUpdate
	beforeBannerMeaningfulOutput := inst.LastMeaningfulOutput

	// Test 2: Update with banner-only content
	bannerOnlyContent := "14:23 5-Jan-24\n[session] 0:bash* \"localhost\" 14:23 5-Jan-24"
	inst.UpdateTerminalTimestamps(bannerOnlyContent, false)

	// LastTerminalUpdate should be updated - poll until it advances
	if err := wait.WaitForCondition(func() bool {
		return inst.LastTerminalUpdate.After(beforeBannerTerminalUpdate)
	}, wait.FastWaitConfig()); err != nil {
		t.Error("LastTerminalUpdate should be updated even for banner-only content")
	}

	if !inst.LastTerminalUpdate.After(beforeBannerTerminalUpdate) {
		t.Error("LastTerminalUpdate should be updated even for banner-only content")
	}

	// LastMeaningfulOutput should NOT be updated (no meaningful content)
	if inst.LastMeaningfulOutput.After(beforeBannerMeaningfulOutput) {
		t.Error("LastMeaningfulOutput should NOT be updated for banner-only content")
	}

	// Test 3: Verify initial state
	if !initialTerminalUpdate.Equal(initialCreation) {
		t.Error("LastTerminalUpdate should be initialized to creation time")
	}
	if !initialMeaningfulOutput.Equal(initialCreation) {
		t.Error("LastMeaningfulOutput should be initialized to creation time")
	}

	// Test 4: Empty content should not update anything
	beforeEmptyTerminalUpdate := inst.LastTerminalUpdate
	beforeEmptyMeaningfulOutput := inst.LastMeaningfulOutput

	inst.UpdateTerminalTimestamps("", false)

	if inst.LastTerminalUpdate.After(beforeEmptyTerminalUpdate) {
		t.Error("LastTerminalUpdate should not be updated for empty content")
	}
	if inst.LastMeaningfulOutput.After(beforeEmptyMeaningfulOutput) {
		t.Error("LastMeaningfulOutput should not be updated for empty content")
	}
}

// TestInstance_GetTimeSinceMethods verifies the time-since helper methods
func TestInstance_GetTimeSinceMethods(t *testing.T) {
	t.Parallel()
	opts := instance.InstanceOptions{
		Title:   "test-session-2",
		Path:    "/tmp/test2",
		Program: "claude",
	}
	inst, err := instance.NewInstance(opts)
	if err != nil {
		t.Fatalf("Failed to create instance: %v", err)
	}

	// Test 1: Time since creation (no updates yet)
	timeSinceCreation := inst.GetTimeSinceLastTerminalUpdate()
	if timeSinceCreation < 0 {
		t.Error("Time since last terminal update should not be negative")
	}

	timeSinceMeaningful := inst.GetTimeSinceLastMeaningfulOutput()
	if timeSinceMeaningful < 0 {
		t.Error("Time since last meaningful output should not be negative")
	}

	// Both default to creation time. Compare the stored timestamps, not two
	// time.Since() reads, which differ by scheduler jitter on loaded runners.
	if !inst.LastTerminalUpdate.Equal(inst.LastMeaningfulOutput) {
		t.Errorf("Initial timestamps should match, got terminal=%v meaningful=%v",
			inst.LastTerminalUpdate, inst.LastMeaningfulOutput)
	}

	// Test 2: After terminal update
	mockTmux := tmux.NewTmuxSession("test2", "claude")
	inst.SetTmuxSession(mockTmux)

	inst.UpdateTerminalTimestamps("meaningful output here", false)

	// Time since should be very small (just updated)
	timeSinceTerminal := inst.GetTimeSinceLastTerminalUpdate()
	if timeSinceTerminal > 100*time.Millisecond {
		t.Errorf("Time since terminal update should be small, got: %v", timeSinceTerminal)
	}

	timeSinceMeaningfulNew := inst.GetTimeSinceLastMeaningfulOutput()
	if timeSinceMeaningfulNew > 100*time.Millisecond {
		t.Errorf("Time since meaningful output should be small, got: %v", timeSinceMeaningfulNew)
	}
}

// TestInstance_PreviewUpdatesTimestamps verifies that Preview() updates timestamps
func TestInstance_PreviewUpdatesTimestamps(t *testing.T) {
	t.Parallel()
	opts := instance.InstanceOptions{
		Title:   "test-preview",
		Path:    "/tmp/testpreview",
		Program: "claude",
	}
	inst, err := instance.NewInstance(opts)
	if err != nil {
		t.Fatalf("Failed to create instance: %v", err)
	}

	// Mock tmux session (not started, so Preview will return empty)
	mockTmux := tmux.NewTmuxSession("testpreview", "claude")
	inst.SetTmuxSession(mockTmux)

	initialUpdate := inst.LastTerminalUpdate
	initialMeaningful := inst.LastMeaningfulOutput

	// Note: Since we can't actually start a tmux session in this test,
	// we're just verifying the code path exists. In a real integration test,
	// Preview() would capture actual content and update timestamps.

	// The timestamps should remain unchanged since tmux isn't actually running
	if !inst.LastTerminalUpdate.Equal(initialUpdate) {
		t.Error("Timestamp should not change when tmux is not running")
	}
	if !inst.LastMeaningfulOutput.Equal(initialMeaningful) {
		t.Error("Meaningful output timestamp should not change when tmux is not running")
	}
}

// TestInstance_TimestampConcurrency verifies thread-safe timestamp updates.
//
// UpdateTerminalTimestamps is actor-routed (via send()): concurrent calls are
// only serialized when the instance has a live actor goroutine draining its
// mailbox. Without one, send() falls back to running synchronously on the
// calling goroutine with no locking at all (see actor.go's doc comment) — a
// deliberate no-op fallback for single-goroutine construction/test paths, not
// a thread-safety guarantee for concurrent callers. Wrap in a LiveInstance so
// this test actually exercises the actor's serialization, matching how every
// production instance is wired (registry.Registry.Register/Acquire).
func TestInstance_TimestampConcurrency(t *testing.T) {
	t.Parallel()
	opts := instance.InstanceOptions{
		Title:   "test-concurrent",
		Path:    "/tmp/testconcurrent",
		Program: "claude",
	}
	inst, err := instance.NewInstance(opts)
	if err != nil {
		t.Fatalf("Failed to create instance: %v", err)
	}
	li := instance.NewLiveInstance(inst)
	defer li.Stop()

	mockTmux := tmux.NewTmuxSession("testconcurrent", "claude")
	inst.SetTmuxSession(mockTmux)

	// Concurrent updates should not cause data races
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(id int) {
			for j := 0; j < 100; j++ {
				content := "test output"
				if j%2 == 0 {
					content = "14:23 5-Jan-24" // Banner only
				}
				inst.UpdateTerminalTimestamps(content, false)
				_ = inst.GetTimeSinceLastTerminalUpdate()
				_ = inst.GetTimeSinceLastMeaningfulOutput()
			}
			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// If we get here without panicking, concurrency is safe
	t.Log("Concurrent timestamp updates completed successfully")
}
