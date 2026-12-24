package remoteregistry

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Transport is everything a session, the approval relay and the health prober need to reach one
// remote. The Registry caches one Transport per remote, so every lookup for the same remote
// shares its runner and PTY factory; Approval and Liveness hand each consumer its own view
// because the reconnect channels are single-reader.
type Transport interface {
	// Runner executes commands on the remote.
	Runner() tmux.CommandRunner
	// Pty opens raw PTY attaches on the remote.
	Pty() tmux.RemotePtyFactory
	// Approval returns a fresh UnixDialer view for one approval relay. The consumer may Close
	// it (io.Closer) without affecting the Transport or other consumers.
	Approval() sshremote.UnixDialer
	// Liveness returns a fresh LivenessTransport view for one health prober, with the same
	// ownership rule as Approval.
	Liveness() sshremote.LivenessTransport
	// Dial eagerly establishes the connection so a session-create failure surfaces as an RPC error.
	Dial(ctx context.Context) error
	// Drain closes idle resources (shells, spare bridges) at once; in-flight work is untouched.
	Drain()
	// Close releases everything the Transport owns. The Registry calls it, never a consumer.
	Close() error
}

// HostKeyPresenter is an optional Transport capability for kinds whose capability row requires
// host-key trust: it starts the wrapper, completes the SSH handshake with a callback that accepts
// and captures whatever key is presented, and returns that key without trusting it. The caller
// shows the fingerprint and decides. A Registry transport always has the method (the lease wrapper
// forwards it); ErrNoHostKeyPresenter says the wrapped kind has no implementation.
type HostKeyPresenter interface {
	PresentHostKey(ctx context.Context) (ssh.PublicKey, error)
}

// HostKeyTarget says where a transport's trusted host key is stored and what a trust decision shows.
type HostKeyTarget struct {
	// Identity is the known-hosts host the key is stored under.
	Identity string
	// Binding digests what the key vouches for.
	Binding string
	// Prompt names the host in the trust prompt, such as "Host h:22, reached through jump".
	Prompt string
}

// HostKeyTargeter is an optional Transport capability for kinds whose known-hosts entry is not the
// default per-remote identity (an alias remote pins its final hop). A Registry transport always has
// the method; ErrNoHostKeyTarget says the wrapped kind uses the default identity.
type HostKeyTargeter interface {
	HostKeyTarget(ctx context.Context) (HostKeyTarget, error)
}

// ErrNoHostKeyTarget is returned by a leased Transport whose kind has no custom host-key target.
var ErrNoHostKeyTarget = errors.New("remote transport uses the default host key identity")

// ErrNoHostKeyPresenter is returned by a leased Transport whose kind cannot present a host key.
var ErrNoHostKeyPresenter = errors.New("remote transport cannot present a host key")

// shutdowner is an optional Transport capability: Shutdown force-ends connections that Close leaves
// pooled for a replacement transport to reuse (the stdio kind's wrapper processes).
type shutdowner interface{ Shutdown() }

// Shutdown forwards to the wrapped Transport when its kind has anything to force-end.
func (t *leasedTransport) Shutdown() {
	if s, ok := t.Transport.(shutdowner); ok {
		s.Shutdown()
	}
}

// lease counts the work a Transport still has in flight (Run calls and open streams) so the
// Registry can close it once idle, and force-closes the streams at the drain deadline.
type lease struct {
	mu       sync.Mutex
	inflight int
	streams  map[*stream]struct{}
	idle     chan struct{} // closed once draining and inflight == 0
	draining bool
}

type stream struct{ closeFn func() }

func newLease() *lease { return &lease{streams: map[*stream]struct{}{}, idle: make(chan struct{})} }

func (l *lease) acquire() {
	l.mu.Lock()
	l.inflight++
	l.mu.Unlock()
}

func (l *lease) release() {
	l.mu.Lock()
	l.inflight--
	l.signalIdleLocked()
	l.mu.Unlock()
}

// open registers a stream whose close ends one in-flight unit. The returned func is idempotent.
func (l *lease) open(closeFn func()) (end func()) {
	s := &stream{closeFn: closeFn}
	l.mu.Lock()
	l.inflight++
	l.streams[s] = struct{}{}
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			delete(l.streams, s)
			l.inflight--
			l.signalIdleLocked()
			l.mu.Unlock()
		})
	}
}

func (l *lease) signalIdleLocked() {
	if l.draining && l.inflight == 0 {
		select {
		case <-l.idle:
		default:
			close(l.idle)
		}
	}
}

// startDrain marks the lease draining and returns the channel closed once nothing is in flight.
func (l *lease) startDrain() <-chan struct{} {
	l.mu.Lock()
	l.draining = true
	l.signalIdleLocked()
	l.mu.Unlock()
	return l.idle
}

// closeStreams force-closes every open stream and reports how many there were.
func (l *lease) closeStreams() int {
	l.mu.Lock()
	open := make([]*stream, 0, len(l.streams))
	for s := range l.streams {
		open = append(open, s)
	}
	l.mu.Unlock()
	for _, s := range open {
		s.closeFn()
	}
	return len(open)
}

// leasedTransport wraps a Transport's runner and PTY factory with in-flight accounting.
type leasedTransport struct {
	Transport
	lease  *lease
	runner leasedRunner
	pty    leasedPty
}

func newLeasedTransport(inner Transport) *leasedTransport {
	l := newLease()
	return &leasedTransport{
		Transport: inner,
		lease:     l,
		runner:    leasedRunner{CommandRunner: inner.Runner(), lease: l},
		pty:       leasedPty{RemotePtyFactory: inner.Pty(), lease: l},
	}
}

func (t *leasedTransport) Runner() tmux.CommandRunner { return &t.runner }
func (t *leasedTransport) Pty() tmux.RemotePtyFactory { return &t.pty }

// PresentHostKey forwards to the wrapped Transport, counting the wrapper start as in-flight work.
func (t *leasedTransport) PresentHostKey(ctx context.Context) (ssh.PublicKey, error) {
	p, ok := t.Transport.(HostKeyPresenter)
	if !ok {
		return nil, ErrNoHostKeyPresenter
	}
	t.lease.acquire()
	defer t.lease.release()
	return p.PresentHostKey(ctx)
}

// HostKeyTarget forwards to the wrapped Transport, counting the resolution as in-flight work.
func (t *leasedTransport) HostKeyTarget(ctx context.Context) (HostKeyTarget, error) {
	h, ok := t.Transport.(HostKeyTargeter)
	if !ok {
		return HostKeyTarget{}, ErrNoHostKeyTarget
	}
	t.lease.acquire()
	defer t.lease.release()
	return h.HostKeyTarget(ctx)
}

// Probe forwards to the wrapped Transport, counting the probe as in-flight work.
func (t *leasedTransport) Probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error) {
	p, ok := t.Transport.(Prober)
	if !ok {
		return remotespec.ProbeReport{}, ErrNoProber
	}
	t.lease.acquire()
	defer t.lease.release()
	return p.Probe(ctx, basePath)
}

type leasedRunner struct {
	tmux.CommandRunner
	lease *lease
}

func (r *leasedRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	r.lease.acquire()
	defer r.lease.release()
	return r.CommandRunner.Run(ctx, dir, name, args...)
}

func (r *leasedRunner) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	stdin, stdout, wait, err := r.CommandRunner.Start(ctx, dir, name, args...)
	if err != nil {
		return stdin, stdout, wait, err
	}
	end := r.lease.open(func() { _ = stdout.Close() })
	return stdin, &leasedReadCloser{ReadCloser: stdout, end: end}, func() error {
		defer end()
		return wait()
	}, nil
}

type leasedReadCloser struct {
	io.ReadCloser
	end func()
}

func (c *leasedReadCloser) Close() error {
	defer c.end()
	return c.ReadCloser.Close()
}

type leasedPty struct {
	tmux.RemotePtyFactory
	lease *lease
}

func (f *leasedPty) StartPty(ctx context.Context, ws *pty.Winsize, dir, name string, args ...string) (tmux.PtySession, error) {
	s, err := f.RemotePtyFactory.StartPty(ctx, ws, dir, name, args...)
	if err != nil {
		return nil, err
	}
	end := f.lease.open(func() { _ = s.Close() })
	return &leasedPtySession{PtySession: s, end: end}, nil
}

type leasedPtySession struct {
	tmux.PtySession
	end func()
}

func (s *leasedPtySession) Close() error {
	defer s.end()
	return s.PtySession.Close()
}
