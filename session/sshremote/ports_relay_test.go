package sshremote

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// fakeUnixDialer fails every dial and reports each attempt, so a test can count poll-loop wakes
// without a real connection.
type fakeUnixDialer struct {
	reconnects chan struct{}
	attempts   chan struct{}
}

func newFakeUnixDialer() *fakeUnixDialer {
	return &fakeUnixDialer{reconnects: make(chan struct{}, 1), attempts: make(chan struct{}, 16)}
}

func (f *fakeUnixDialer) DialUnix(context.Context, string) (net.Conn, error) {
	f.attempts <- struct{}{}
	return nil, errors.New("fake: nothing listening")
}

func (f *fakeUnixDialer) Reconnects() <-chan struct{} { return f.reconnects }

func awaitSignal(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

func TestRelay_should_WakePollLoopOnce_When_FakeUnixDialerEmitsOneReconnect(t *testing.T) {
	t.Parallel()
	dialer := newFakeUnixDialer()
	relay, err := NewRemoteApprovalRelay(dialer, newFakePermissionRequestHandler(),
		RemoteApprovalRelayTarget{RemoteName: "fake", BasePath: "/base", StableSessionID: "s", Title: "T"},
		withPollInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	relay.Start(context.Background())
	defer relay.Stop()

	// The relay no longer dials eagerly; like SSHAdapter, the dialer primes a reconnect signal.
	dialer.reconnects <- struct{}{}
	awaitSignal(t, dialer.attempts, "relay never made its initial dial attempt")
	dialer.reconnects <- struct{}{}
	awaitSignal(t, dialer.attempts, "one reconnect did not wake the poll loop")

	relay.Stop() // joins the poll loop: any further wake would have dialed by now
	if n := len(dialer.attempts); n != 0 {
		t.Fatalf("%d extra dial attempts after one reconnect, want 0", n)
	}
}

// closableDialer records Close so the relay's Stop can be checked for releasing the transport.
type closableDialer struct {
	*fakeUnixDialer
	closed chan struct{}
}

func (c *closableDialer) Close() error { close(c.closed); return nil }

func TestRelay_should_CloseDialer_When_Stopped(t *testing.T) {
	t.Parallel()
	dialer := &closableDialer{fakeUnixDialer: newFakeUnixDialer(), closed: make(chan struct{})}
	relay, err := NewRemoteApprovalRelay(dialer, newFakePermissionRequestHandler(),
		RemoteApprovalRelayTarget{RemoteName: "fake", BasePath: "/base", StableSessionID: "s"},
		withPollInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	relay.Start(context.Background())
	relay.Stop()
	relay.Stop()
	awaitSignal(t, dialer.closed, "Stop did not close an io.Closer dialer")
}
