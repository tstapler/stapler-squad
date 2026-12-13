// Package peertunnel carries a peer connection over a command's stdin and stdout, so a host that
// is only reachable through `work ssh <ws> -- <cmd>` can still be paired and moved to.
//
// The local side dials with Dialer, which runs the command and wraps its pipes as a net.Conn.
// The remote side runs `stapler-squad peer-bridge`, which calls Bridge to splice its stdio onto
// the local TCP port of the remote stapler-squad. TLS runs end to end across the tunnel, so the
// pinned-leaf checks are unchanged and the tunnel is trusted with nothing.
package peertunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"sync"
	"time"
)

// Starter launches the tunnel command and returns its stdio as one stream. Tests inject a fake;
// ExecStarter is the real one.
type Starter func(ctx context.Context, argv []string) (io.ReadWriteCloser, error)

// Dialer opens connections through a command. The dialed address is ignored: the remote bridge
// decides where the connection lands.
type Dialer struct {
	Argv  []string
	Start Starter // nil means ExecStarter
}

// DialContext satisfies http.Transport.DialContext and tls.Dialer.NetDialer.
func (d Dialer) DialContext(ctx context.Context, _, addr string) (net.Conn, error) {
	if len(d.Argv) == 0 {
		return nil, errors.New("peertunnel: empty tunnel command")
	}
	start := d.Start
	if start == nil {
		start = ExecStarter
	}
	rw, err := start(ctx, d.Argv)
	if err != nil {
		return nil, fmt.Errorf("peertunnel: start %q: %w", d.Argv[0], err)
	}
	return &conn{rw: rw, addr: tunnelAddr(addr)}, nil
}

type tunnelAddr string

func (tunnelAddr) Network() string  { return "peertunnel" }
func (a tunnelAddr) String() string { return string(a) }

// conn adapts a stream to net.Conn. Deadlines are unsupported by pipes, so they are no-ops and
// callers bound work with context cancellation instead.
type conn struct {
	rw   io.ReadWriteCloser
	addr tunnelAddr
	once sync.Once
	err  error
}

func (c *conn) Read(p []byte) (int, error)  { return c.rw.Read(p) }
func (c *conn) Write(p []byte) (int, error) { return c.rw.Write(p) }
func (c *conn) Close() error {
	c.once.Do(func() { c.err = c.rw.Close() })
	return c.err
}
func (c *conn) LocalAddr() net.Addr              { return tunnelAddr("local") }
func (c *conn) RemoteAddr() net.Addr             { return c.addr }
func (c *conn) SetDeadline(time.Time) error      { return nil }
func (c *conn) SetReadDeadline(time.Time) error  { return nil }
func (c *conn) SetWriteDeadline(time.Time) error { return nil }

// ExecStarter runs argv with its stdin and stdout wired to the returned stream. Closing the
// stream closes stdin, then waits for the process (killed when ctx ends).
func ExecStarter(ctx context.Context, argv []string) (io.ReadWriteCloser, error) {
	// Long-lived tunnel: cmdStream.Close kills and waits, so no zombie remains.
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:norawexec // #nosec G204 -- argv is the operator's tunnel command
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &cmdStream{in: in, out: out, cmd: cmd}, nil
}

type cmdStream struct {
	in  io.WriteCloser
	out io.Reader
	cmd *exec.Cmd
}

func (s *cmdStream) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *cmdStream) Write(p []byte) (int, error) { return s.in.Write(p) }
func (s *cmdStream) Close() error {
	_ = s.in.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
	return nil
}

// CancelWhenOrphaned calls cancel once the parent process id differs from the one seen at the
// first poll (the tunnel's ssh died and the bridge was reparented). Closing stdin alone is not
// enough: a silently dead tunnel can leave it open forever. It returns when ctx ends.
func CancelWhenOrphaned(ctx context.Context, cancel context.CancelFunc, getppid func() int, every time.Duration) {
	parent := getppid()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if getppid() != parent {
				cancel()
				return
			}
		}
	}
}

// Bridge splices stdio onto a fresh connection to target (host:port) until either side ends.
// dial is net.Dialer.DialContext in production.
func Bridge(ctx context.Context, stdio io.ReadWriter, target string, dial func(ctx context.Context, network, addr string) (net.Conn, error)) error {
	c, err := dial(ctx, "tcp", target)
	if err != nil {
		return fmt.Errorf("peertunnel: dial %s: %w", target, err)
	}
	defer func() { _ = c.Close() }()
	done := make(chan error, 2)
	go func() { _, e := io.Copy(c, stdio); done <- e }()
	go func() { _, e := io.Copy(stdio, c); done <- e }()
	select {
	case e := <-done:
		if errors.Is(e, io.EOF) {
			return nil
		}
		return e
	case <-ctx.Done():
		return ctx.Err()
	}
}
