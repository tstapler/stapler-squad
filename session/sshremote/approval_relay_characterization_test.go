package sshremote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"sync/atomic"
	"testing"
	"time"

	gliderssh "github.com/gliderlabs/ssh"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/session/sshtransport"
	testutil "github.com/tstapler/stapler-squad/testutil/socket"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// countingStreamlocalServer is an in-process sshd whose direct-streamlocal handler
// counts every channel-open the relay's poll loop attempts, then delegates to the
// normal handler (which rejects when nothing listens on the socket).
func countingStreamlocalServer(t *testing.T, attempts *atomic.Int64) *approvalRelayTestServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromSigner(priv)
	if err != nil {
		t.Fatal(err)
	}
	srv := &gliderssh.Server{
		PublicKeyHandler: func(gliderssh.Context, gliderssh.PublicKey) bool { return true },
		ChannelHandlers: map[string]gliderssh.ChannelHandler{
			"direct-streamlocal@openssh.com": func(s *gliderssh.Server, c *ssh.ServerConn, nc ssh.NewChannel, ctx gliderssh.Context) {
				attempts.Add(1)
				directStreamlocalHandler(s, c, nc, ctx)
			},
		},
	}
	srv.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })
	return &approvalRelayTestServer{Addr: ln.Addr().String(), HostKey: signer.PublicKey()}
}

// Characterization (Story 2.1.0a): with a poll interval far longer than the test, the
// only thing that can wake the relay's poll loop is a reconnect signal. One reconnect
// must produce exactly one dial attempt, which is what the UnixDialer port must keep.
func TestRelay_should_WakePollLoopOnce_When_OneReconnectEmitted(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int64
	srv := countingStreamlocalServer(t, &attempts)
	pool := sshtransport.NewSSHClientPool()
	target, cfg := poolTargetFor(t, srv, "wake-remote")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dialer := &dialCountingDialer{UnixDialer: sshtransport.NewSSHAdapter(pool, nil, target.Name)}
	relay, err := NewRemoteApprovalRelay(dialer, newFakePermissionRequestHandler(),
		RemoteApprovalRelayTarget{RemoteName: target.Name, BasePath: testutil.ShortTempSocketDir(t), StableSessionID: "wake-session", Title: "Wake"},
		withPollInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	relay.Start(ctx)
	defer relay.Stop()

	// No client pooled yet: the loop is parked in sleep(), nothing is dialed.
	if got := attempts.Load(); got != 0 {
		t.Fatalf("dial attempts before any reconnect = %d, want 0", got)
	}

	// The run loop's initial dial must finish before the reconnect: if it ran after, it would
	// reach the server itself and the pending wake would trigger a second dial.
	wait.RequireEventually(t, func() bool { return dialer.completed.Load() >= 1 }, 5*time.Second, 2*time.Millisecond,
		"relay did not make its initial dial")

	client, err := pool.GetOrDial(ctx, target, &cfg) // the one reconnect signal
	if err != nil {
		t.Fatal(err)
	}
	defer pool.ReleaseClient(target.Name, client)

	wait.RequireEventually(t, func() bool { return attempts.Load() >= 1 }, 5*time.Second, 2*time.Millisecond,
		"relay did not wake and dial after a reconnect")

	// Negative assertion: the poll interval is an hour, so any second attempt could only
	// come from a spurious extra wake. Observe a short bounded window, then join the loop.
	select {
	case <-time.After(150 * time.Millisecond):
	case <-ctx.Done():
	}
	relay.Stop()
	if got := attempts.Load(); got != 1 {
		t.Fatalf("dial attempts after one reconnect = %d, want exactly 1", got)
	}
}

// dialCountingDialer counts finished DialUnix calls so a test can tell the relay's loop is parked.
type dialCountingDialer struct {
	UnixDialer
	completed atomic.Int64
}

func (d *dialCountingDialer) DialUnix(ctx context.Context, socketPath string) (net.Conn, error) {
	defer d.completed.Add(1)
	return d.UnixDialer.DialUnix(ctx, socketPath)
}
