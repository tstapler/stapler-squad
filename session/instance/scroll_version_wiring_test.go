package instance

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// TestScrollForwardVersionMismatchCheck_should_FireRegardlessOfScrollVolume_When_SessionNeverScrolls
// is REQ-14b's regression guard for the specific gap pre-mortem P1 #1
// identified: unlike scrollForwardKeybindingCanary, this check must not
// require any ForwardScroll call to have happened. FinishInstanceConstruction
// (session/instance.go) -- the one choke-point every Instance construction
// site funnels through -- is where Scroll().KickOffVersionCheck actually
// fires; this test builds an Instance via that path and asserts the check
// runs (surfaced here as a log.Warn from the binary-not-found lookup failure,
// since there's no real claude binary at the test's throwaway path) without
// ForwardScroll ever being called.
func TestScrollForwardVersionMismatchCheck_should_FireRegardlessOfScrollVolume_When_SessionNeverScrolls(t *testing.T) {
	h := fixturetest.InstallRecordingHandler(t)
	binaryPath := filepath.Join(t.TempDir(), "claude")

	inst := NewWithData(fields.Data{Title: t.Name(), Program: binaryPath})
	FinishInstanceConstruction(inst) // never calls ForwardScroll

	wait.RequireEventually(t, func() bool {
		return len(h.RecordsAtLevel(slog.LevelWarn)) > 0
	}, time.Second, 10*time.Millisecond, "expected scrollForwardVersionMismatchCheck to fire from FinishInstanceConstruction alone")

	warns := h.RecordsAtLevel(slog.LevelWarn)
	if warns[0].Attrs["binary_path"] != binaryPath {
		t.Fatalf("binary_path = %v, want %v", warns[0].Attrs["binary_path"], binaryPath)
	}
}
