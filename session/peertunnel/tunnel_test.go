package peertunnel

import (
	"context"
	"io"
	"net"
	"testing"
)

// fakeStarter returns the client end of an in-memory stream whose other end runs Bridge to target.
func fakeStarter(t *testing.T, target string, dial func(context.Context, string, string) (net.Conn, error)) Starter {
	t.Helper()
	return func(ctx context.Context, _ []string) (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go func() { _ = Bridge(ctx, b, target, dial); _ = b.Close() }()
		return a, nil
	}
}

func TestDialer_should_CarryBytesToTarget_When_BridgeRunsOnTheOtherEnd(t *testing.T) {
	t.Parallel()
	srvSide, bridgeSide := net.Pipe()
	var gotTarget string
	dial := func(_ context.Context, _, addr string) (net.Conn, error) { gotTarget = addr; return bridgeSide, nil }
	d := Dialer{Argv: []string{"x"}, Start: fakeStarter(t, "127.0.0.1:8444", dial)}
	c, err := d.DialContext(context.Background(), "tcp", "ignored:1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	go func() { _, _ = c.Write([]byte("ping")) }()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(srvSide, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("server saw %q err=%v", buf, err)
	}
	go func() { _, _ = srvSide.Write([]byte("pong")) }()
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "pong" {
		t.Fatalf("client saw %q err=%v", buf, err)
	}
	if gotTarget != "127.0.0.1:8444" {
		t.Fatalf("bridge dialed %q", gotTarget)
	}
	if c.RemoteAddr().String() != "ignored:1" {
		t.Fatalf("remote addr %q", c.RemoteAddr())
	}
}

func TestDialer_should_Fail_When_CommandIsEmptyOrStartFails(t *testing.T) {
	t.Parallel()
	if _, err := (Dialer{}).DialContext(context.Background(), "tcp", "a:1"); err == nil {
		t.Fatal("empty argv must fail")
	}
	bad := Dialer{Argv: []string{"x"}, Start: func(context.Context, []string) (io.ReadWriteCloser, error) { return nil, io.ErrClosedPipe }}
	if _, err := bad.DialContext(context.Background(), "tcp", "a:1"); err == nil {
		t.Fatal("start failure must surface")
	}
}

func TestBridge_should_ReturnError_When_TargetUnreachable(t *testing.T) {
	t.Parallel()
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	err := Bridge(context.Background(), b, "x:1", func(context.Context, string, string) (net.Conn, error) { return nil, io.ErrUnexpectedEOF })
	if err == nil {
		t.Fatal("want dial error")
	}
}

func TestExecStarter_should_PipeThroughRealCommand(t *testing.T) {
	t.Parallel()
	d := Dialer{Argv: []string{"cat"}}
	c, err := d.DialContext(context.Background(), "tcp", "a:1")
	if err != nil {
		t.Skip("cat unavailable")
	}
	defer func() { _ = c.Close() }()
	_, _ = c.Write([]byte("hi"))
	buf := make([]byte, 2)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hi" {
		t.Fatalf("got %q err=%v", buf, err)
	}
}
