package sshtransport

import (
	"context"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/testutil/wait"
)

func receiveSignal(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

func requireNoSignal(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal(msg)
	default:
	}
}

func TestSSHAdapter_should_EvictThenRedialAndFireReconnects_When_PooledClientDies(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	ctx := charCtx(t)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "adapter-dead", Addr: srv.Addr}
	runner := NewSSHRunner(target, cfg, WithSSHClientPool(pool))
	adapter := NewSSHAdapter(pool, runner, target.Name)
	defer func() { _ = adapter.Close() }()
	reconnects, disconnects := adapter.Reconnects(), adapter.Disconnects()

	first, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	receiveSignal(t, reconnects, "initial dial did not fire Reconnects")

	_ = first.Close()
	receiveSignal(t, disconnects, "dead client did not fire Disconnects")
	if _, ok := pool.Peek(target.Name); ok {
		t.Fatal("dead client still pooled when Disconnects fired: eviction must precede the signal")
	}
	requireNoSignal(t, reconnects, "eviction alone must not fire Reconnects")

	// The liveness tick: the runner redials on demand and the pool announces it.
	// The test server's exec handler may exit non-zero; only the redial matters here.
	_, _ = adapter.Run(ctx, "", "true")
	receiveSignal(t, reconnects, "redial did not fire Reconnects")
	second, ok := pool.Peek(target.Name)
	if !ok || second == first {
		t.Fatal("pool does not hold a fresh client after the redial")
	}
}

func TestSSHAdapter_should_PrimeReconnects_When_ClientAlreadyPooled(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "adapter-primed", Addr: srv.Addr}
	if _, err := pool.GetOrDial(charCtx(t), target, &cfg); err != nil {
		t.Fatal(err)
	}
	adapter := NewSSHAdapter(pool, nil, target.Name)
	defer func() { _ = adapter.Close() }()

	receiveSignal(t, adapter.Reconnects(), "an already-pooled client must prime Reconnects")
}

func TestSSHAdapter_should_SkipDisconnect_When_FresherClientReplacedTheDeadOne(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	ctx := charCtx(t)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "adapter-replaced", Addr: srv.Addr, Fingerprint: "a"}
	adapter := NewSSHAdapter(pool, nil, target.Name)
	defer func() { _ = adapter.Close() }()
	reconnects, disconnects := adapter.Reconnects(), adapter.Disconnects()

	first, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	receiveSignal(t, reconnects, "first dial did not fire Reconnects")
	target.Fingerprint = "b" // replaces the pooled client
	if _, err := pool.GetOrDial(ctx, target, &cfg); err != nil {
		t.Fatal(err)
	}
	receiveSignal(t, reconnects, "replacement dial did not fire Reconnects")

	pool.ReleaseClient(target.Name, first) // closes the retired client
	requireClosed(t, first, "retired client was not closed")
	// Negative assertion over a short bounded window (same precedent as the relay wake test):
	// the stale client's Wait() watcher runs asynchronously and has no completion hook.
	select {
	case <-disconnects:
		t.Fatal("a replaced client's death must not fire Disconnects")
	case <-time.After(150 * time.Millisecond):
	}
	if _, ok := pool.Peek(target.Name); !ok {
		t.Fatal("the fresher client must stay pooled")
	}

}

func TestSSHAdapter_should_FailDialUnixFast_When_NothingPooled(t *testing.T) {
	t.Parallel()
	adapter := NewSSHAdapter(NewSSHClientPool(), nil, "absent")
	defer func() { _ = adapter.Close() }()
	if _, err := adapter.DialUnix(context.Background(), "/tmp/x.sock"); err != ErrNoPooledClient {
		t.Fatalf("DialUnix err = %v, want ErrNoPooledClient", err)
	}
}

func TestSSHAdapter_should_StopSubscription_When_Closed(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	adapter := NewSSHAdapter(pool, nil, "adapter-closed")
	reconnects := adapter.Reconnects()
	_ = adapter.Close()
	_ = adapter.Close() // idempotent

	if _, err := pool.GetOrDial(charCtx(t), SSHTarget{Name: "adapter-closed", Addr: srv.Addr}, &cfg); err != nil {
		t.Fatal(err)
	}
	wait.RequireEventually(t, func() bool {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		return len(pool.subscribers["adapter-closed"]) == 0
	}, 5*time.Second, time.Millisecond, "Close left the pool subscription behind")
	requireNoSignal(t, reconnects, "a closed adapter must not fire Reconnects")
}

func TestSSHAdapter_should_NotRaceWaitGroup_When_StartRacesClose(t *testing.T) {
	t.Parallel()
	pool := NewSSHClientPool()
	for i := 0; i < 200; i++ {
		adapter := NewSSHAdapter(pool, nil, "adapter-race")
		done := make(chan struct{})
		go func() { defer close(done); _ = adapter.Reconnects() }()
		_ = adapter.Close()
		<-done
		_ = adapter.Close()
	}
}
