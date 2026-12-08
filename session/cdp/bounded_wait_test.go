package cdp

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"

	"context"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/log"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func fastWait() chromeWaitTiming {
	return chromeWaitTiming{
		pollTimeout: 30 * time.Millisecond, pollInterval: 10 * time.Millisecond,
		backoffBase: 5 * time.Millisecond, backoffMax: 20 * time.Millisecond, maxAttempts: 3,
	}
}

func waitStatus(t *testing.T, m *cdpStreamManager, want CDPStatus) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for m.State().Status != want {
		select {
		case <-deadline:
			t.Fatalf("status = %v, want %v", m.State().Status, want)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestChromeWaitTiming_Backoff(t *testing.T) {
	t.Parallel()
	w := chromeWaitTiming{}.withDefaults()
	want := []time.Duration{5, 10, 20, 40, 60, 60}
	for i, d := range want {
		if got := w.backoff(i + 1); got != d*time.Second {
			t.Errorf("backoff(%d) = %v, want %v", i+1, got, d*time.Second)
		}
	}
}

func TestRunLoop_GivesUpUnavailableThenRetryRestarts(t *testing.T) {
	t.Parallel()
	// Nothing listens on this port (reserved then released by the listener helper below).
	port := freePort(t)
	m := &cdpStreamManager{cfg: CDPConfig{SessionID: "t"}, state: CDPState{Status: CDPStatusWaiting, Port: port}, wait: fastWait()}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.managerCtx, m.cancelCtx = ctx, cancel

	m.launchLoop(ctx, port)
	waitStatus(t, m, CDPStatusUnavailable)
	if m.State().Port != port {
		t.Fatalf("port lost on give-up: %v", m.State())
	}
	require.Eventually(t, func() bool { return !m.loopRunning.Load() }, 5*time.Second, 5*time.Millisecond,
		"loop still running after give-up")

	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	// Retry flips to Waiting, then the fresh loop gives up again.
	waitStatus(t, m, CDPStatusUnavailable)
}

func TestRetry_BeforeStartErrors(t *testing.T) {
	t.Parallel()
	m := &cdpStreamManager{state: CDPState{Port: 1}}
	if err := m.Retry(); err == nil {
		t.Fatal("want error before Start")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Not parallel: swaps the process-wide slog default.
func TestRunLoop_WarnsOncePerStateChange_NotPerTimeout(t *testing.T) {
	buf := &lockedBuf{}
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })

	w := fastWait()
	w.maxAttempts = 5
	port := freePort(t)
	m := &cdpStreamManager{cfg: CDPConfig{SessionID: "t"}, state: CDPState{Status: CDPStatusWaiting, Port: port}, wait: w}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.managerCtx, m.cancelCtx = ctx, cancel
	m.launchLoop(ctx, port)
	waitStatus(t, m, CDPStatusUnavailable)

	out := buf.String()
	// 4 timeouts before give-up: one NoBrowser warn + one give-up warn, not 5.
	if got := strings.Count(out, "level=WARN"); got != 2 {
		t.Fatalf("WARN count = %d, want 2\n%s", got, out)
	}
}
