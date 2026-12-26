package config

import (
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSaveConfigLocked_should_NotifyObservers_When_SaveSucceeds(t *testing.T) {
	var calls atomic.Int32
	OnSaved(func() { calls.Add(1) })
	before := calls.Load()

	if err := saveConfigLocked(DefaultConfig(), filepath.Join(t.TempDir(), "config.json")); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != before+1 {
		t.Fatalf("observer calls = %d, want %d", got, before+1)
	}
}

func TestSaveConfigLocked_should_NotNotifyObservers_When_SaveFails(t *testing.T) {
	var calls atomic.Int32
	OnSaved(func() { calls.Add(1) })
	before := calls.Load()

	// The parent directory does not exist, so creating the temp file fails.
	if err := saveConfigLocked(DefaultConfig(), filepath.Join(t.TempDir(), "missing", "config.json")); err == nil {
		t.Fatal("expected save error")
	}
	if got := calls.Load(); got != before {
		t.Fatalf("observer ran on failed save: %d -> %d", before, got)
	}
}
