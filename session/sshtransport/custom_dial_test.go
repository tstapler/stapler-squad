package sshtransport

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// loopbackPair returns two connected in-process conns. net.Pipe is unbuffered
// and deadlocks the SSH version exchange (both sides write first), so a
// loopback socket pair stands in for a stdio pipe.
func loopbackPair(t testing.TB) (client, server net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		accepted <- c
	}()
	client, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return client, <-accepted
}

// pipeToServer returns a Dial that hands one end of a loopbackPair to the
// caller and serves the other end on the in-process test sshd.
func pipeToServer(t testing.TB, srv *testSSHServer, calls *atomic.Int32) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) {
		calls.Add(1)
		clientEnd, serverEnd := loopbackPair(t)
		go srv.server.HandleConn(serverEnd)
		return clientEnd, nil
	}
}

func TestSSHClientPool_GetOrDial_should_UseCustomDialAndReuse_When_DialSet(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	var calls atomic.Int32
	target := SSHTarget{Name: "custom", Addr: "[stdio.dev-1.invalid]:22", Dial: pipeToServer(t, srv, &calls)}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatalf("GetOrDial() error: %v", err)
	}
	t.Cleanup(func() { _ = pool.Remove("custom") })

	sess, err := first.NewSession()
	if err != nil {
		t.Fatalf("NewSession() over custom conn: %v", err)
	}
	_ = sess.Close()

	second, err := pool.GetOrDial(ctx, target, &cfg)
	if err != nil {
		t.Fatalf("second GetOrDial() error: %v", err)
	}
	if second != first {
		t.Error("second GetOrDial() returned a different client, want the pooled one")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("Dial invoked %d times, want 1", got)
	}
}

func TestSSHClientPool_GetOrDial_should_Redial_When_SwitchingBetweenTCPAndCustomDial(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	var calls atomic.Int32

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Same Addr, same Name: only the dial mode differs, so the pool key must encode it.
	if _, err := pool.GetOrDial(ctx, SSHTarget{Name: "sw", Addr: srv.Addr}, &cfg); err != nil {
		t.Fatalf("tcp GetOrDial() error: %v", err)
	}
	t.Cleanup(func() { _ = pool.Remove("sw") })
	if _, err := pool.GetOrDial(ctx, SSHTarget{Name: "sw", Addr: srv.Addr, Dial: pipeToServer(t, srv, &calls)}, &cfg); err != nil {
		t.Fatalf("custom GetOrDial() error: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("Dial invoked %d times after switching from TCP, want 1", got)
	}
}

func TestDialFresh_should_UseCustomDial_When_DialSet(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	var calls atomic.Int32

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := DialFresh(ctx, SSHTarget{Name: "fresh", Addr: "127.0.0.1:1", Dial: pipeToServer(t, srv, &calls)}, cfg)
	if err != nil {
		t.Fatalf("DialFresh() error: %v", err)
	}
	_ = client.Close()
	if got := calls.Load(); got != 1 {
		t.Errorf("Dial invoked %d times, want 1", got)
	}
}
