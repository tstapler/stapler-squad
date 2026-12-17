package cmdtransport

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

// Clock abstracts time so deadline tests need no real sleeps.
type Clock interface {
	Now() time.Time
	// AfterFunc runs f after d and returns a function that cancels it.
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// ConnOptions configures StartProcessConn.
type ConnOptions struct {
	Options
	// Clock drives deadlines; nil means the real clock.
	Clock Clock
}

// processAddr is the net.Addr of a process connection. It carries no argv, so logging it leaks nothing.
type processAddr struct{}

func (processAddr) Network() string { return "process" }
func (processAddr) String() string  { return "process" }

type timeoutError struct{}

func (timeoutError) Error() string   { return "cmdtransport: i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// ProcessConn is a net.Conn over a wrapper's stdin and stdout. Close kills the
// process group. It is only the process-to-net.Conn adapter: handshake, its
// timeout and host-key checks belong to the caller.
type ProcessConn struct {
	p     *Process
	in    *os.File
	out   *os.File
	read  deadline
	write deadline
}

// StartProcessConn starts argv detached from ctx (the connection outlives the
// dial context; Close is the stop) and returns it as a net.Conn.
func StartProcessConn(ctx context.Context, argv []string, opts ConnOptions) (*ProcessConn, error) {
	opts.Detached = true
	p, err := Start(ctx, argv, opts.Options)
	if err != nil {
		return nil, err
	}
	clock := opts.Clock
	if clock == nil {
		clock = realClock{}
	}
	in, out := p.Stdin.(*os.File), p.Stdout.(*os.File)
	return &ProcessConn{
		p: p, in: in, out: out,
		read:  deadline{clock: clock, set: out.SetReadDeadline},
		write: deadline{clock: clock, set: in.SetWriteDeadline},
	}, nil
}

// Process exposes the underlying handle (stderr tail, Wait).
func (c *ProcessConn) Process() *Process { return c.p }

func (c *ProcessConn) Read(b []byte) (int, error) {
	n, err := c.out.Read(b)
	return n, mapConnErr(err)
}

func (c *ProcessConn) Write(b []byte) (int, error) {
	n, err := c.in.Write(b)
	return n, mapConnErr(err)
}

func mapConnErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrDeadlineExceeded):
		return timeoutError{}
	case errors.Is(err, os.ErrClosed):
		return net.ErrClosed
	}
	return err
}

// Close stops the process group and releases the pipes.
func (c *ProcessConn) Close() error {
	c.read.stopTimer()
	c.write.stopTimer()
	return c.p.Close()
}

func (c *ProcessConn) LocalAddr() net.Addr  { return processAddr{} }
func (c *ProcessConn) RemoteAddr() net.Addr { return processAddr{} }

func (c *ProcessConn) SetDeadline(t time.Time) error {
	c.read.reset(t)
	c.write.reset(t)
	return nil
}
func (c *ProcessConn) SetReadDeadline(t time.Time) error  { c.read.reset(t); return nil }
func (c *ProcessConn) SetWriteDeadline(t time.Time) error { c.write.reset(t); return nil }

// deadline turns a clock timer into an immediate-past file deadline so a blocked Read or Write wakes.
type deadline struct {
	clock Clock
	set   func(time.Time) error

	mu   sync.Mutex
	stop func() bool
	gen  uint64 // a timer callback from a superseded deadline is ignored
}

func (d *deadline) stopTimer() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
}

func (d *deadline) reset(t time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen++
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	_ = d.set(time.Time{})
	if t.IsZero() {
		return
	}
	wait := t.Sub(d.clock.Now())
	if wait <= 0 {
		_ = d.set(time.Unix(1, 0))
		return
	}
	gen := d.gen
	d.stop = d.clock.AfterFunc(wait, func() { d.expire(gen) })
}

func (d *deadline) expire(gen uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if gen != d.gen {
		return
	}
	_ = d.set(time.Unix(1, 0))
}
