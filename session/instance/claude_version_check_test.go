package instance

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/internal/fixturetest"

	"github.com/tstapler/stapler-squad/testutil/wait"
)

var testKeySeq atomic.Int64

// uniqueTestKey is t.Name() made unique per run: the once-per-key memos these tests exercise
// are package-level, so a repeated name (go test -count=N) would hit the previous run's entry.
func uniqueTestKey(t *testing.T) string {
	return t.Name() + "-" + strconv.FormatInt(testKeySeq.Add(1), 10)
}

// fakeVersionCommandRunner is a CommandRunner test double for
// scrollForwardVersionMismatchCheck's `<binaryPath> --version` shell-out, so
// tests don't depend on a real claude binary being on PATH.
type fakeVersionCommandRunner struct {
	mu    sync.Mutex
	out   []byte
	err   error
	calls int
}

func (f *fakeVersionCommandRunner) Output(cmd *exec.Cmd) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.out, f.err
}

func (f *fakeVersionCommandRunner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// TestScrollForwardVersionMismatchCheck_should_LogErrorOnceForPath_When_InstalledVersionDiffersFromVerified
// is REQ-14b's happy-path fire case (validation.md): a mismatch logs exactly
// one log.Error for a given binary path, and a second check against the same
// path is a no-op (memoized), not a second shell-out or a second log line.
func TestScrollForwardVersionMismatchCheck_should_LogErrorOnceForPath_When_InstalledVersionDiffersFromVerified(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	runner := &fakeVersionCommandRunner{out: []byte("2.2.0\n")}
	binaryPath := "/usr/local/bin/claude-mismatch-" + uniqueTestKey(t)

	scrollForwardVersionMismatchCheck(context.Background(), binaryPath, "2.1.270", runner)
	scrollForwardVersionMismatchCheck(context.Background(), binaryPath, "2.1.270", runner)

	if got := runner.callCount(); got != 1 {
		t.Fatalf("CommandRunner.Output called %d times, want exactly 1 (memoized per binary path)", got)
	}
	errs := h.RecordsAtLevel(slog.LevelError)
	if len(errs) != 1 {
		t.Fatalf("got %d log.Error records, want exactly 1", len(errs))
	}
	if errs[0].Attrs["binary_path"] != binaryPath {
		t.Fatalf("binary_path = %v, want %v", errs[0].Attrs["binary_path"], binaryPath)
	}
	if errs[0].Attrs["expected_version"] != "2.1.270" {
		t.Fatalf("expected_version = %v, want 2.1.270", errs[0].Attrs["expected_version"])
	}
	if errs[0].Attrs["actual_version"] != "2.2.0" {
		t.Fatalf("actual_version = %v, want 2.2.0", errs[0].Attrs["actual_version"])
	}
}

// TestScrollForwardVersionMismatchCheck_should_LogNothing_When_InstalledVersionMatchesVerified
// is REQ-14b's silent/match case. Uses the real observed `claude --version`
// output shape (research/stack.md: "2.1.270 (Claude Code)", not a bare
// version string) -- an earlier TrimSpace-only normalizeClaudeVersion treated
// this as a mismatch against every real install, caught by ForwardScroll's
// own tests actually shelling out to the real binary in this environment.
func TestScrollForwardVersionMismatchCheck_should_LogNothing_When_InstalledVersionMatchesVerified(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	runner := &fakeVersionCommandRunner{out: []byte("2.1.270 (Claude Code)\n")}
	binaryPath := "/usr/local/bin/claude-match-" + uniqueTestKey(t)

	scrollForwardVersionMismatchCheck(context.Background(), binaryPath, "2.1.270", runner)

	if got := h.All(); len(got) != 0 {
		t.Fatalf("got %d log records, want 0 for a matching version: %+v", len(got), got)
	}
}

// TestScrollForwardVersionMismatchCheck_should_LogWarnNotError_When_VersionLookupFails
// is REQ-14b's lookup-failure case: a run error (binary not found, non-zero
// exit) is a lower-severity condition than a confirmed mismatch, not the same
// thing reported the same way -- log.Warn, never log.Error, and no mismatch
// is claimed.
func TestScrollForwardVersionMismatchCheck_should_LogWarnNotError_When_VersionLookupFails(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	runner := &fakeVersionCommandRunner{err: errors.New(`fake: exec: "claude": executable file not found in $PATH`)}
	binaryPath := "/usr/local/bin/claude-lookup-fail-" + uniqueTestKey(t)

	scrollForwardVersionMismatchCheck(context.Background(), binaryPath, "2.1.270", runner)

	if errs := h.RecordsAtLevel(slog.LevelError); len(errs) != 0 {
		t.Fatalf("got %d log.Error records, want 0 -- a lookup failure must not claim a mismatch", len(errs))
	}
	warns := h.RecordsAtLevel(slog.LevelWarn)
	if len(warns) != 1 {
		t.Fatalf("got %d log.Warn records, want exactly 1", len(warns))
	}
}

// TestScrollForwardVersionMismatchCheck_should_FireIndependentlyPerDistinctBinaryPath
// closes Story 1.5.3's memoization-key acceptance criteria: the guard is keyed
// by binary path, not global -- two distinct paths each get their own check.
func TestScrollForwardVersionMismatchCheck_should_FireIndependentlyPerDistinctBinaryPath(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	runnerA := &fakeVersionCommandRunner{out: []byte("2.2.0\n")}
	runnerB := &fakeVersionCommandRunner{out: []byte("2.2.0\n")}
	pathA := "/usr/local/bin/claude-a-" + uniqueTestKey(t)
	pathB := "/opt/claude/bin/claude-b-" + uniqueTestKey(t)

	scrollForwardVersionMismatchCheck(context.Background(), pathA, "2.1.270", runnerA)
	scrollForwardVersionMismatchCheck(context.Background(), pathB, "2.1.270", runnerB)

	if errs := h.RecordsAtLevel(slog.LevelError); len(errs) != 2 {
		t.Fatalf("got %d log.Error records for two distinct binary paths, want 2", len(errs))
	}
}

// TestScrollForwardVersionMismatchCheck_should_FireRegardlessOfScrollVolume_When_SessionNeverScrolls
// is REQ-14b's regression guard for the specific gap pre-mortem P1 #1
// identified: unlike scrollForwardKeybindingCanary, this check must not
// require any ForwardScroll call to have happened. FinishInstanceConstruction
// (session/instance.go) -- the one choke-point every Instance construction
// site funnels through -- is where kickOffClaudeVersionMismatchCheck actually
// fires; this test builds an Instance via that path and asserts the check
// runs (surfaced here as a log.Warn from the binary-not-found lookup failure,
// since there's no real claude binary at the test's throwaway path) without
// ForwardScroll ever being called.
func TestScrollForwardVersionMismatchCheck_should_FireRegardlessOfScrollVolume_When_SessionNeverScrolls(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	binaryPath := filepath.Join(t.TempDir(), "claude")

	inst := &Instance{Title: t.Name(), Program: binaryPath}
	FinishInstanceConstruction(inst) // never calls ForwardScroll

	wait.RequireEventually(t, func() bool {
		return len(h.RecordsAtLevel(slog.LevelWarn)) > 0
	}, time.Second, 10*time.Millisecond, "expected scrollForwardVersionMismatchCheck to fire from FinishInstanceConstruction alone")

	warns := h.RecordsAtLevel(slog.LevelWarn)
	if warns[0].Attrs["binary_path"] != binaryPath {
		t.Fatalf("binary_path = %v, want %v", warns[0].Attrs["binary_path"], binaryPath)
	}
}

// TestNormalizeClaudeVersion_should_ExtractLeadingSemverToken covers the real
// observed `claude --version` output shape (research/stack.md), not just a
// bare version string.
func TestNormalizeClaudeVersion_should_ExtractLeadingSemverToken(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "2.1.270 (Claude Code)\n", want: "2.1.270"},
		{raw: "2.1.270\n", want: "2.1.270"},
		{raw: "  2.1.270 (Claude Code)  ", want: "2.1.270"},
		{raw: "unexpected future format", want: "unexpected future format"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			if got := normalizeClaudeVersion(tt.raw); got != tt.want {
				t.Fatalf("normalizeClaudeVersion(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

// TestClaudeBinaryPathFromProgram_should_ExtractClaudeToken covers the small
// program-string parsing helper kickOffClaudeVersionMismatchCheck relies on.
func TestClaudeBinaryPathFromProgram_should_ExtractClaudeToken(t *testing.T) {
	tests := []struct {
		program string
		want    string
	}{
		{program: "claude", want: "claude"},
		{program: "/usr/local/bin/claude --resume abc", want: "/usr/local/bin/claude"},
		{program: "env -u FOO claude --dangerously-skip-permissions", want: "claude"},
		{program: "pi --resume abc", want: ""},
		{program: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.program, func(t *testing.T) {
			if got := claudeBinaryPathFromProgram(tt.program); got != tt.want {
				t.Fatalf("claudeBinaryPathFromProgram(%q) = %q, want %q", tt.program, got, tt.want)
			}
		})
	}
}
