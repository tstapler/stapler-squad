package services

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// withFakeHomeAsFile points HOME at a regular file rather than a directory,
// for tests that need ~/whatever's parent to fail MkdirAll. Serialized via
// homeEnvMu like withFakeHome.
func withFakeHomeAsFile(t *testing.T) string {
	t.Helper()
	svctest.HomeLock.Acquire(t)

	tmpFile, err := os.CreateTemp("", "not-a-dir-*")
	if err != nil {
		t.Fatalf("failed to create temp file for fake HOME: %v", err)
	}
	name := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		t.Fatalf("failed to close temp file for fake HOME: %v", err)
	}
	t.Cleanup(func() { os.Remove(name) })

	t.Setenv("HOME", name)
	return name
}

// TestWithFakeHome_ReleasesLockOnSuccessiveCalls proves homeEnvMu is released
// after each call by acquiring it from two successive subtests; a helper that
// failed to release via t.Cleanup would deadlock here. Each call runs in its
// own subtest so t.Cleanup (and therefore the unlock) fires between them.
func TestWithFakeHome_ReleasesLockOnSuccessiveCalls(t *testing.T) {
	var first, second string
	t.Run("first", func(t *testing.T) {
		first = svctest.WithFakeHome(t)
		if first == "" {
			t.Fatal("withFakeHome returned empty path")
		}
	})
	t.Run("second", func(t *testing.T) {
		second = svctest.WithFakeHome(t)
		if second == "" {
			t.Fatal("withFakeHome returned empty path")
		}
	})
	if first == second {
		t.Fatal("withFakeHome returned the same temp dir twice")
	}
}

// TestWithIsolatedStateDir_ReleasesLockOnSuccessiveCalls proves stateEnvMu is
// released after each call, using one subtest per call for the same t.Cleanup
// ordering reason as TestWithFakeHome_ReleasesLockOnSuccessiveCalls.
func TestWithIsolatedStateDir_ReleasesLockOnSuccessiveCalls(t *testing.T) {
	var first, second string
	t.Run("first", func(t *testing.T) {
		first = svctest.WithIsolatedStateDir(t)
		if first == "" || os.Getenv("STAPLER_SQUAD_TEST_DIR") != first {
			t.Fatalf("STAPLER_SQUAD_TEST_DIR = %q, want %q", os.Getenv("STAPLER_SQUAD_TEST_DIR"), first)
		}
	})
	t.Run("second", func(t *testing.T) {
		second = svctest.WithIsolatedStateDirPath(t, t.TempDir())
		if second == "" {
			t.Fatal("withIsolatedStateDirPath returned empty path")
		}
	})
	if first == second {
		t.Fatal("helpers returned the same temp dir twice")
	}
}

// TestEnvLock_ReentrantWithinOneTestAndSubtests proves a helper called twice in
// one test, and again from a subtest, does not block on its own lock.
func TestEnvLock_ReentrantWithinOneTestAndSubtests(t *testing.T) {
	a := svctest.WithIsolatedStateDir(t)
	b := svctest.WithIsolatedStateDir(t) // would deadlock without re-entrancy
	h1 := svctest.WithFakeHome(t)
	h2 := svctest.WithFakeHome(t)
	if a == b || h1 == h2 {
		t.Fatal("expected distinct temp dirs per call")
	}
	if got := os.Getenv("STAPLER_SQUAD_TEST_DIR"); got != b {
		t.Fatalf("STAPLER_SQUAD_TEST_DIR = %q, want latest %q", got, b)
	}
	t.Run("sub", func(t *testing.T) {
		c := svctest.WithIsolatedStateDir(t)
		if os.Getenv("STAPLER_SQUAD_TEST_DIR") != c {
			t.Fatal("subtest did not set STAPLER_SQUAD_TEST_DIR")
		}
	})
}
