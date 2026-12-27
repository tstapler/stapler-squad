package sshtransport

import (
	"context"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/testutil/wait"
)

// Characterization tests (Story 2.1.0a): pin the pool behavior the transport seam
// refactor must not change. They assert only on unmodified-code behavior.
//
// Today's reconnect signal is SSHClientPool.Subscribe; the plan's Reconnects() is its
// successor, so these tests pin Subscribe's observable contract.

func charCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func requireClosed(t *testing.T, c *ssh.Client, msg string) {
	t.Helper()
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

func requireOpen(t *testing.T, c *ssh.Client, msg string) {
	t.Helper()
	// A keepalive-style global request fails fast once the connection is closed.
	if _, _, err := c.SendRequest("keepalive@test", true, nil); err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

// drainOne receives exactly one notification or fails.
func drainOne(t *testing.T, ch <-chan *ssh.Client) *ssh.Client {
	t.Helper()
	select {
	case c := <-ch:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no reconnect notification delivered")
		return nil
	}
}

func requireNoNotification(t *testing.T, ch <-chan *ssh.Client) {
	t.Helper()
	select {
	case c := <-ch:
		t.Fatalf("unexpected extra reconnect notification: %p", c)
	default:
	}
}

func TestPool_should_ReplaceStaleClientAndRedial_When_TargetFingerprintChanges(t *testing.T) {
	t.Parallel()
	srvA, srvB := startTestSSHServer(t), startTestSSHServer(t)
	cfgA, cfgB := newTestClientConfig(t, srvA.HostKey), newTestClientConfig(t, srvB.HostKey)
	otherUser := newTestClientConfig(t, srvA.HostKey)
	otherUser.User = "someone-else"

	cases := []struct {
		name   string
		second SSHTarget
		cfg    ssh.ClientConfig
	}{
		{"identity fingerprint", SSHTarget{Addr: srvA.Addr, Fingerprint: "key-2"}, cfgA},
		{"host and port", SSHTarget{Addr: srvB.Addr, Fingerprint: "key-1"}, cfgB},
		{"user", SSHTarget{Addr: srvA.Addr, Fingerprint: "key-1"}, otherUser},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := charCtx(t)
			pool := NewSSHClientPool()
			ch, unsub := pool.Subscribe("r")
			defer unsub()

			first, err := pool.GetOrDial(ctx, SSHTarget{Name: "r", Addr: srvA.Addr, Fingerprint: "key-1"}, &cfgA)
			if err != nil {
				t.Fatal(err)
			}
			if got := drainOne(t, ch); got != first {
				t.Fatal("first dial was not announced to the subscriber")
			}

			tc.second.Name = "r"
			second, err := pool.GetOrDial(ctx, tc.second, &tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if second == first {
				t.Fatal("a changed target reused the stale client")
			}
			if got, ok := pool.Peek("r"); !ok || got != second {
				t.Fatal("pool does not hold the replacement client")
			}
			if got := drainOne(t, ch); got != second {
				t.Fatal("the replacement dial was not announced exactly as the new client")
			}
			requireNoNotification(t, ch)

			// The stale client is held by the first caller: still open until released.
			requireOpen(t, first, "stale client closed while a holder still used it")
			pool.ReleaseClient("r", first)
			requireClosed(t, first, "stale client was not closed after its last release")
			requireOpen(t, second, "replacement client must stay open")
			if got := pool.RefCount("r"); got != 1 {
				t.Fatalf("RefCount of the replacement = %d, want 1", got)
			}
		})
	}
}

func TestPool_should_CloseClientAndDialFresh_When_RemoteDeleted(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	ctx := charCtx(t)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "deleted", Addr: srv.Addr}

	held, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Remove closes the client even while a caller still holds a reference.
	_ = pool.Remove(target.Name)
	requireClosed(t, held, "Remove did not close a client that was still referenced")
	if _, ok := pool.Peek(target.Name); ok {
		t.Fatal("deleted remote still pooled")
	}
	if got := pool.RefCount(target.Name); got != 0 {
		t.Fatalf("RefCount after Remove = %d, want 0", got)
	}
	if err := pool.Remove(target.Name); err != nil {
		t.Fatalf("second Remove of an absent remote = %v, want nil", err)
	}

	fresh, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if fresh == held {
		t.Fatal("GetOrDial after Remove returned the closed client")
	}
	requireOpen(t, fresh, "fresh client must be usable")
}

func TestPool_should_RedialAndNotifyOnce_When_PooledClientKilled(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	ctx := charCtx(t)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "killed", Addr: srv.Addr}
	ch, unsub := pool.Subscribe(target.Name)
	defer unsub()

	first, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := drainOne(t, ch); got != first {
		t.Fatal("initial dial not announced")
	}
	requireNoNotification(t, ch)

	_ = first.Close() // kill the connection under the pool
	wait.RequireEventually(t, func() bool {
		_, ok := pool.Peek(target.Name)
		return !ok
	}, 5*time.Second, 5*time.Millisecond, "dead client was not evicted")
	// Eviction alone is not a reconnect: nothing is announced until a redial.
	requireNoNotification(t, ch)

	second, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("redial returned the killed client")
	}
	if got := drainOne(t, ch); got != second {
		t.Fatal("redial was not announced with the new client")
	}
	requireNoNotification(t, ch) // exactly once

	// A later GetOrDial that reuses the pooled client is not a reconnect.
	again, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil || again != second {
		t.Fatalf("reuse = %v, %v; want the pooled client", again, err)
	}
	requireNoNotification(t, ch)
}
