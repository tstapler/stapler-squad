package sshtransport

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// ErrNoPooledClient is returned by SSHAdapter.DialUnix while no client is pooled for the remote.
var ErrNoPooledClient = errors.New("sshtransport: no pooled SSH client for remote")

// SSHAdapter is the SSH implementation of session/sshremote's UnixDialer and LivenessTransport
// ports, so that package never sees an *ssh.Client. It owns one pool subscription: Reconnects
// fires once per client the pool registers (including the one already pooled when the
// subscription starts), and a client that dies is evicted from the pool before Disconnects
// fires, so the next Run redials through the runner and fires Reconnects again.
//
// One adapter serves one consumer: the channels are single-reader. The subscription starts on
// the first Reconnects or Disconnects call and ends on Close.
type SSHAdapter struct {
	pool   *SSHClientPool
	runner *SSHRunner // nil for a dialer-only adapter; Run and Start then fail
	name   string

	reconnects  chan struct{}
	disconnects chan struct{}

	// mu orders wg.Add (start) before wg.Wait (Close): started and closed are guarded by it.
	mu      sync.Mutex
	started bool
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewSSHAdapter returns an adapter for the remote name in pool. runner supplies the
// CommandRunner half and may be nil when only DialUnix and Reconnects are used.
func NewSSHAdapter(pool *SSHClientPool, runner *SSHRunner, name string) *SSHAdapter {
	ctx, cancel := context.WithCancel(context.Background())
	return &SSHAdapter{
		pool:        pool,
		runner:      runner,
		name:        name,
		reconnects:  make(chan struct{}, 1),
		disconnects: make(chan struct{}, 1),
		ctx:         ctx,
		cancel:      cancel,
	}
}

var errNoRunner = errors.New("sshtransport: SSHAdapter has no command runner")

// DialUnix opens a direct-streamlocal channel to socketPath over the currently pooled client.
func (a *SSHAdapter) DialUnix(ctx context.Context, socketPath string) (net.Conn, error) {
	client, ok := a.pool.Peek(a.name)
	if !ok {
		return nil, ErrNoPooledClient
	}
	return client.DialContext(ctx, "unix", socketPath)
}

// Run delegates to the runner, which redials through the pool when the client is gone.
func (a *SSHAdapter) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if a.runner == nil {
		return nil, errNoRunner
	}
	return a.runner.Run(ctx, dir, name, args...)
}

// Start delegates to the runner.
func (a *SSHAdapter) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	if a.runner == nil {
		return nil, nil, nil, errNoRunner
	}
	return a.runner.Start(ctx, dir, name, args...)
}

// IsRemote reports true: commands run on another host.
func (a *SSHAdapter) IsRemote() bool { return true }

// Reconnects fires after the pool registers a client for the remote. The channel is lossy
// (capacity one): a pending signal absorbs later ones.
func (a *SSHAdapter) Reconnects() <-chan struct{} {
	a.start()
	return a.reconnects
}

// Disconnects fires after a pooled client died and was evicted, unless a fresher client has
// already replaced it. Same lossy semantics as Reconnects.
func (a *SSHAdapter) Disconnects() <-chan struct{} {
	a.start()
	return a.disconnects
}

// Close ends the pool subscription and waits for its goroutine. Safe to call repeatedly.
func (a *SSHAdapter) Close() error {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	a.cancel()
	a.wg.Wait()
	return nil
}

func (a *SSHAdapter) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.started || a.closed {
		return
	}
	a.started = true
	ch, unsubscribe := a.pool.Subscribe(a.name)
	a.wg.Add(1)
	go a.watchPool(ch, unsubscribe)
}

func (a *SSHAdapter) watchPool(ch <-chan *ssh.Client, unsubscribe func()) {
	defer a.wg.Done()
	defer unsubscribe()
	for {
		select {
		case <-a.ctx.Done():
			return
		case client, ok := <-ch:
			if !ok {
				return
			}
			signal(a.reconnects)
			go a.watchClientDeath(client)
		}
	}
}

// watchClientDeath blocks on client.Wait() (the push signal for a hard disconnect), evicts the
// client itself so eviction is complete before Disconnects fires, and skips the signal when a
// fresher client already replaced it. Deliberately not joined by Close: Wait() has no
// relationship to the adapter's lifetime, and the ctx check drops a stale post-Close signal.
func (a *SSHAdapter) watchClientDeath(client *ssh.Client) {
	_ = client.Wait()

	select {
	case <-a.ctx.Done():
		return
	default:
	}

	a.pool.Evict(a.name, client)

	if current, ok := a.pool.Peek(a.name); ok && current != client {
		return
	}
	signal(a.disconnects)
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
