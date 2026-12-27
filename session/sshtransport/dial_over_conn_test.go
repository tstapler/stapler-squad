package sshtransport

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/tstapler/stapler-squad/testutil/wait"
)

const testStdioIdentity = "[stdio.dev-1.invalid]:22"

// fakeConn never speaks; Read blocks until Close, like a wrapper process that
// has started but never answers. closes counts Close calls.
type fakeConn struct {
	closed chan struct{}
	once   sync.Once
	closes atomic.Int32
}

func newFakeConn() *fakeConn { return &fakeConn{closed: make(chan struct{})} }

func (c *fakeConn) Read([]byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}
func (c *fakeConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *fakeConn) Close() error {
	c.closes.Add(1)
	c.once.Do(func() { close(c.closed) })
	return nil
}
func (*fakeConn) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "fake", Net: "unix"} }
func (*fakeConn) RemoteAddr() net.Addr             { return &net.UnixAddr{Name: "fake", Net: "unix"} }
func (*fakeConn) SetDeadline(time.Time) error      { return nil }
func (*fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (*fakeConn) SetWriteDeadline(time.Time) error { return nil }

// eofConn fails the handshake immediately by reporting EOF on read.
type eofConn struct{ fakeConn }

func (c *eofConn) Read([]byte) (int, error) { return 0, io.EOF }

// countingConn counts Close calls on a real conn.
type countingConn struct {
	net.Conn
	closes atomic.Int32
}

func (c *countingConn) Close() error {
	c.closes.Add(1)
	return c.Conn.Close()
}

func TestDialOverConn_should_ReportHandshakeTimeoutAndCloseConn_When_PeerNeverSpeaks(t *testing.T) {
	t.Parallel()
	conn := newFakeConn()
	cfg := newTestClientConfig(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := DialOverConn(ctx, conn, testStdioIdentity, &cfg)
	if err == nil {
		t.Fatal("DialOverConn() error = nil, want handshake timeout")
	}
	if !strings.Contains(err.Error(), "handshake timeout") {
		t.Errorf("error %q lacks %q", err, "handshake timeout")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v does not wrap context.DeadlineExceeded", err)
	}
	if got := conn.closes.Load(); got != 1 {
		t.Errorf("conn closed %d times, want 1", got)
	}
}

func TestDialOverConn_should_WrapCanceledWithoutTimeoutText_When_CtxCanceled(t *testing.T) {
	t.Parallel()
	conn := newFakeConn()
	cfg := newTestClientConfig(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go cancel()

	_, err := DialOverConn(ctx, conn, testStdioIdentity, &cfg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v does not wrap context.Canceled", err)
	}
	if strings.Contains(err.Error(), "handshake timeout") {
		t.Errorf("cancellation error %q must not claim a handshake timeout", err)
	}
	wait.RequireEventually(t, func() bool { return conn.closes.Load() == 1 }, 5*time.Second, time.Millisecond, "conn close")
}

func TestDialOverConn_should_CloseConnOnce_When_HandshakeFails(t *testing.T) {
	t.Parallel()
	conn := &eofConn{fakeConn: *newFakeConn()}
	cfg := newTestClientConfig(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := DialOverConn(ctx, conn, testStdioIdentity, &cfg)
	if err == nil {
		t.Fatal("DialOverConn() error = nil, want handshake failure")
	}
	if got := conn.closes.Load(); got != 1 {
		t.Errorf("conn closed %d times, want 1", got)
	}
}

func TestDialOverConn_should_CloseConnWithClient_When_ClientClosed(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	c, s := loopbackPair(t)
	go srv.server.HandleConn(s)
	conn := &countingConn{Conn: c}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := DialOverConn(ctx, conn, testStdioIdentity, &cfg)
	if err != nil {
		t.Fatalf("DialOverConn() error: %v", err)
	}
	if got := conn.closes.Load(); got != 0 {
		t.Fatalf("conn closed %d times before client.Close(), want 0", got)
	}
	_ = client.Close()
	wait.RequireEventually(t, func() bool { return conn.closes.Load() >= 1 }, 5*time.Second, time.Millisecond, "conn close after client.Close")
}

func TestSSHClientPool_GetOrDial_should_ReportHandshakeTimeoutAndCloseConn_When_CustomDialNeverSpeaks(t *testing.T) {
	t.Parallel()
	conn := newFakeConn()
	cfg := newTestClientConfig(t, nil)
	pool := NewSSHClientPool()
	target := SSHTarget{Name: "mute", Addr: testStdioIdentity, Dial: func(context.Context) (net.Conn, error) { return conn, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := pool.GetOrDial(ctx, target, &cfg)
	if err == nil {
		t.Fatal("GetOrDial() error = nil, want a timeout")
	}
	// The caller's ctx may expire before the shared dial's own; either way the conn must be closed.
	wait.RequireEventually(t, func() bool { return conn.closes.Load() >= 1 }, 5*time.Second, time.Millisecond, "abandoned dial to close its conn")
}

func TestDial_should_PassFinalHopIdentityToHostKeyCallback_When_DialSet(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	var got atomic.Value
	cfg.HostKeyCallback = func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		got.Store(hostname)
		return nil
	}
	var calls atomic.Int32
	target := SSHTarget{Name: "ident", Addr: testStdioIdentity, Dial: pipeToServer(t, srv, &calls)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for name, dial := range map[string]func() (*ssh.Client, error){
		"pool": func() (*ssh.Client, error) {
			pcfg := cfg
			pool := NewSSHClientPool()
			c, err := pool.GetOrDial(ctx, target, &pcfg)
			t.Cleanup(func() { _ = pool.Remove("ident") })
			return c, err
		},
		"fresh": func() (*ssh.Client, error) { return DialFresh(ctx, target, cfg) },
	} {
		got.Store("")
		client, err := dial()
		if err != nil {
			t.Fatalf("%s dial error: %v", name, err)
		}
		if h := got.Load().(string); h != testStdioIdentity {
			t.Errorf("%s: host key callback hostname = %q, want %q", name, h, testStdioIdentity)
		}
		_ = client.Close()
	}
}

func TestDialFresh_should_ReturnErrUnknownHostKeyWithIdentity_When_KeyNotInStore(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.HostKeyCallback = cb
	var calls atomic.Int32
	target := SSHTarget{Name: "tofu", Addr: testStdioIdentity, Dial: pipeToServer(t, srv, &calls)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err = DialFresh(ctx, target, cfg)
	var unknown *ErrUnknownHostKey
	if !errors.As(err, &unknown) {
		t.Fatalf("error = %v, want *ErrUnknownHostKey", err)
	}
	if unknown.Host != testStdioIdentity {
		t.Errorf("Host = %q, want %q", unknown.Host, testStdioIdentity)
	}
	if want := HostKeyFingerprint(srv.HostKey); unknown.Fingerprint != want {
		t.Errorf("Fingerprint = %q, want %q", unknown.Fingerprint, want)
	}
	if b, _ := os.ReadFile(path); len(b) != 0 {
		t.Error("known_hosts was written before the key was trusted")
	}
}
