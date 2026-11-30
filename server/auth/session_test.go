package auth

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestSessionManager_ShouldFollowInjectedClock_When_ValidatedAcross12hBoundary(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)

	token, err := sm.CreateAuthSessionTTL(12 * time.Hour)
	if err != nil {
		t.Fatalf("CreateAuthSessionTTL: %v", err)
	}
	if !sm.ValidateAuthSession(token) {
		t.Fatal("session should be valid at creation time")
	}
	clock.Advance(12 * time.Hour)
	if !sm.ValidateAuthSession(token) {
		t.Fatal("session should still be valid exactly at fixed+12h")
	}
	clock.Advance(time.Second)
	if sm.ValidateAuthSession(token) {
		t.Fatal("session should be expired after fixed+12h")
	}
}

func TestSessionManager_ShouldUseClockOnlyViaInjection_WhenGrepForTimeNow(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("session.go")
	if err != nil {
		t.Fatalf("read session.go: %v", err)
	}
	var hits []string
	for _, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, "time.Now") {
			hits = append(hits, strings.TrimSpace(line))
		}
	}
	if len(hits) != 1 || !strings.HasPrefix(hits[0], "now:") {
		t.Fatalf("time.Now must appear only in the default-clock assignment, got %q", hits)
	}
}
