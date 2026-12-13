package sshtransport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// SSHTarget identifies a single named SSH remote: a stable name to key the
// shared connection-pool entry by (corresponding to config.RemoteConfig.Name
// once Phase 3 wires remote configuration), plus the "host:port" address
// actually dialed over TCP. Bundled into one type rather than left as two
// adjacent strings (see the `primitive-obsession-checklist` skill):
// unlike CommandRunner's dir/name (which fail loudly and immediately at
// exec time if swapped -- a directory path is never a valid program name),
// swapping Name and Addr here compiles silently and both still "look like"
// plausible strings in the wrong slot, which is exactly the silent-
// plausible-wrongness a newtype exists to prevent.
type SSHTarget struct {
	// Name is the pool/registry key -- every SSHRunner dialing the same
	// remote must use the same Name for pooling to actually share a
	// connection.
	Name string
	// Addr is the "host:port" dialed over TCP. When Dial is set it is NOT dialed:
	// it is only the host-key identity string passed as the address argument of
	// ssh.NewClientConn (for example "[stdio.dev-1.invalid]:22"), which the
	// known-hosts callback keys on (it ignores the net.Addr).
	Addr string
	// Dial, when non-nil, supplies the transport conn instead of a TCP dial to
	// Addr. The returned conn is owned by the dial: it is closed on handshake
	// failure or ctx expiry, and with the *ssh.Client otherwise. A func field
	// makes SSHTarget non-comparable; the pool key cannot see the func itself,
	// so a caller that swaps Dial for a fixed Name must also change Fingerprint.
	Dial func(ctx context.Context) (net.Conn, error)
	// Fingerprint is an opaque digest of everything else that decides whether an
	// existing connection may be reused (the identity key and host-key pin). Callers
	// that can change either for a fixed Name must set it; a change re-dials.
	Fingerprint string
}

// pooledSSHClient is one entry in SSHClientPool: a dialed *ssh.Client plus
// the count of callers currently holding a reference to it.
type pooledSSHClient struct {
	name     string
	client   *ssh.Client
	refCount int
	// key identifies what the connection was authenticated against (address, user and
	// SSHTarget.Fingerprint), so an edited remote does not reuse the old session and
	// skip the host-key check the new address would require.
	key string
}

// inflightDial is one dial shared by every caller that asked for the same key.
type inflightDial struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int // +checklocks:SSHClientPool.mu
	client  *ssh.Client
	err     error
}

// SSHClientPool is a reference-counted registry of one shared *ssh.Client
// per remote name, per the ssh-remote-workspaces plan's Design Decision
// (Epic 2.1): SSHRunner instances for the same remote share a single dialed
// connection, with each command/session opened as a new SSH *channel* on
// that connection rather than a new TCP+SSH handshake. Without this, a
// burst of concurrent session creation collides with sshd's default
// MaxStartups throttle (pre-mortem.md Failure #1, P1) -- see
// ssh_pool_test.go's load test for the empirical proof this pool is
// actually shared under a throttled listener.
//
// Concurrent GetOrDial calls for the same name, address, user and
// fingerprint share one in-flight dial, bounded by DialTimeout; each caller
// waits with its own ctx, and the dial is aborted once every waiter has left.
// A pooled client is torn down in three cases: an explicit Remove (the
// "remote-config removal" trigger), a detected dead connection
// (Client.Wait() returning), or replacement by a dial for a changed key,
// which closes the old connection once its last holder releases it. The
// last Release of a current entry does NOT tear the client down, since the
// whole point of pooling is that the connection outlives any single
// caller's use of it.
type SSHClientPool struct {
	mu          sync.Mutex
	entries     map[string]*pooledSSHClient      // +checklocks:mu
	retired     map[*ssh.Client]*pooledSSHClient // +checklocks:mu
	inflight    map[string]*inflightDial         // +checklocks:mu
	subscribers map[string][]chan *ssh.Client    // +checklocks:mu
}

// NewSSHClientPool returns an empty pool.
func NewSSHClientPool() *SSHClientPool {
	return &SSHClientPool{
		entries:  make(map[string]*pooledSSHClient),
		retired:  make(map[*ssh.Client]*pooledSSHClient),
		inflight: make(map[string]*inflightDial),
	}
}

// Subscribe returns a channel that receives name's pooled *ssh.Client every
// time register() installs one for it -- both the very first dial and every
// subsequent redial after an Evict/dead-connection cycle. This is the
// reconnect signal session/sshremote's RemoteApprovalRelay subscribes to in
// order to re-open its direct-streamlocal channel against a fresh
// connection after the underlying one drops and redials, per
// project_plans/ssh-remote-workspaces/implementation/plan.md Story 5.1.2 /
// Task 5.1.2a. Nothing in this package previously needed to observe a
// reconnect after the fact -- SSHRunner only ever calls GetOrDial again
// on-demand -- so this is new, minimal surface, not a pre-existing hook.
//
// The returned channel is buffered (capacity 1) and lossy by design: a
// subscriber that hasn't drained the previous notification only cares about
// the MOST RECENT client, so a notify that finds a full channel drops the
// stale value and pushes the fresh one instead of blocking the notifier
// (register, called from GetOrDial's caller) or growing unbounded.
//
// If a client is already pooled for name when Subscribe is called, the
// channel is primed with it immediately -- a subscriber that attaches after
// the first dial doesn't have to wait for the NEXT reconnect to learn about
// the current client.
//
// The returned unsubscribe func must be called once the subscriber is done;
// it removes the channel from the pool's subscriber list so future
// notifies don't leak a send to a channel nobody reads anymore.
func (p *SSHClientPool) Subscribe(name string) (<-chan *ssh.Client, func()) {
	ch := make(chan *ssh.Client, 1)

	p.mu.Lock()
	if p.subscribers == nil {
		p.subscribers = make(map[string][]chan *ssh.Client)
	}
	p.subscribers[name] = append(p.subscribers[name], ch)
	if e, ok := p.entries[name]; ok {
		ch <- e.client
	}
	p.mu.Unlock()

	unsubscribe := func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		subs := p.subscribers[name]
		for i, c := range subs {
			if c == ch {
				p.subscribers[name] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
	}
	return ch, unsubscribe
}

// notifySubscribers delivers client to every current subscriber of name,
// using the same non-blocking drop-stale-then-push pattern Subscribe's doc
// comment describes. Must not be called while holding p.mu.
func (p *SSHClientPool) notifySubscribers(name string, client *ssh.Client) {
	p.mu.Lock()
	subs := append([]chan *ssh.Client(nil), p.subscribers[name]...)
	p.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- client:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- client:
			default:
			}
		}
	}
}

// GetOrDial returns the shared *ssh.Client for target, dialing a new one
// (bounded by DialTimeout, and by ctx for this caller's wait) if none matching
// is pooled yet. Every successful call increments that client's reference
// count by one; pair it with ReleaseClient (or Release) once done.
func (p *SSHClientPool) GetOrDial(ctx context.Context, target SSHTarget, config *ssh.ClientConfig) (*ssh.Client, error) {
	key := dialKey(target, config)
	for attempt := 0; attempt < 3; attempt++ {
		if c, ok := p.acquireMatching(target.Name, key); ok {
			return c, nil
		}
		client, err := p.joinDial(ctx, target, config, key)
		if err != nil {
			return nil, err
		}
		if p.acquireClient(target.Name, client) {
			return client, nil
		}
		// Replaced or evicted between the dial finishing and this caller acquiring it.
	}
	return nil, fmt.Errorf("ssh pool: connection to %s kept changing while acquiring it", target.Name)
}

func dialKey(target SSHTarget, config *ssh.ClientConfig) string {
	mode := "tcp"
	if target.Dial != nil {
		mode = "custom"
	}
	return target.Addr + "\x00" + config.User + "\x00" + target.Fingerprint + "\x00" + mode
}

// acquireMatching takes a reference on name's current entry when it was dialed for
// key; an entry for a different key is retired (closed once its holders release it).
func (p *SSHClientPool) acquireMatching(name, key string) (*ssh.Client, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[name]
	if !ok {
		return nil, false
	}
	if e.key != key {
		p.retireLocked(e)
		return nil, false
	}
	e.refCount++
	return e.client, true
}

// acquireClient takes a reference on client if it is still name's current entry.
func (p *SSHClientPool) acquireClient(name string, client *ssh.Client) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[name]
	if !ok || e.client != client {
		return false
	}
	e.refCount++
	return true
}

// retireLocked removes e from the current entries. Its connection stays open for
// holders that still use it and is closed when the last one releases it.
func (p *SSHClientPool) retireLocked(e *pooledSSHClient) {
	if p.entries[e.name] == e {
		delete(p.entries, e.name)
	}
	if e.refCount == 0 {
		go func(c *ssh.Client) { _ = c.Close() }(e.client)
		return
	}
	p.retired[e.client] = e
}

// joinDial waits for the shared dial of key, starting it if none is running.
// The dial is bounded by DialTimeout and aborted when its last waiter gives up.
func (p *SSHClientPool) joinDial(ctx context.Context, target SSHTarget, config *ssh.ClientConfig, key string) (*ssh.Client, error) {
	flightKey := target.Name + "\x00" + key
	p.mu.Lock()
	d, running := p.inflight[flightKey]
	if !running {
		dialCtx, cancel := context.WithTimeout(context.Background(), DialTimeout)
		d = &inflightDial{done: make(chan struct{}), cancel: cancel}
		p.inflight[flightKey] = d
		go p.runDial(dialCtx, d, flightKey, target, config, key)
	}
	d.waiters++
	p.mu.Unlock()

	select {
	case <-d.done:
		return d.client, d.err
	case <-ctx.Done():
		p.mu.Lock()
		d.waiters--
		last := d.waiters == 0
		if last && p.inflight[flightKey] == d {
			// Abandoned: a caller arriving now starts its own dial instead of joining a cancelled one.
			delete(p.inflight, flightKey)
		}
		p.mu.Unlock()
		if last {
			d.cancel()
		}
		return nil, fmt.Errorf("ssh: dial %s: %w", target.Addr, ctx.Err())
	}
}

func (p *SSHClientPool) runDial(ctx context.Context, d *inflightDial, flightKey string, target SSHTarget, config *ssh.ClientConfig, key string) {
	defer d.cancel()
	client, err := dialSSHContext(ctx, target, config)
	if err == nil {
		p.register(target.Name, key, client)
	}
	p.mu.Lock()
	d.client, d.err = client, err
	if p.inflight[flightKey] == d {
		delete(p.inflight, flightKey)
	}
	p.mu.Unlock()
	close(d.done)
}

// register stores a newly-dialed client for name, retiring any entry it replaces,
// and starts a background watcher that evicts the entry once the connection dies,
// so the next GetOrDial call redials rather than reusing (or hanging on) a dead
// client indefinitely.
func (p *SSHClientPool) register(name, key string, client *ssh.Client) {
	p.mu.Lock()
	if old, ok := p.entries[name]; ok {
		p.retireLocked(old)
	}
	p.entries[name] = &pooledSSHClient{name: name, client: client, key: key}
	p.mu.Unlock()

	p.notifySubscribers(name, client)

	go func() {
		// Client.Wait blocks until the underlying connection closes, by any
		// means (remote close, network death, or our own Remove/Evict
		// calling client.Close()). Its return is exactly the "detected dead
		// connection" teardown trigger from the Design Decision.
		_ = client.Wait()
		p.evictIfCurrent(name, client)
	}()
}

// Release decrements the reference count of name's CURRENT entry. Prefer
// ReleaseClient, which cannot decrement a newer entry that replaced the one the
// caller acquired. It never closes the current client itself.
func (p *SSHClientPool) Release(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.entries[name]; ok && e.refCount > 0 {
		e.refCount--
	}
}

// ReleaseClient drops one reference on the entry that owns client, whether it is
// still current or was retired. A retired connection is closed with its last holder.
func (p *SSHClientPool) ReleaseClient(name string, client *ssh.Client) {
	p.mu.Lock()
	if e, ok := p.entries[name]; ok && e.client == client {
		if e.refCount > 0 {
			e.refCount--
		}
		p.mu.Unlock()
		return
	}
	e, ok := p.retired[client]
	if !ok {
		p.mu.Unlock()
		return
	}
	if e.refCount > 0 {
		e.refCount--
	}
	closeNow := e.refCount == 0
	if closeNow {
		delete(p.retired, client)
	}
	p.mu.Unlock()
	if closeNow {
		_ = client.Close()
	}
}

// RefCount reports the current reference count for name (0 if not pooled).
// Exposed for tests and observability, not for teardown decisions.
func (p *SSHClientPool) RefCount(name string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.entries[name]; ok {
		return e.refCount
	}
	return 0
}

// Remove force-closes the pooled client for name, and any retired connection of
// that name, regardless of reference count -- the explicit-remote-config-removal
// teardown trigger. A no-op returning nil if name has no pooled entry.
func (p *SSHClientPool) Remove(name string) error {
	p.mu.Lock()
	var toClose []*ssh.Client
	if e, ok := p.entries[name]; ok {
		delete(p.entries, name)
		toClose = append(toClose, e.client)
	}
	for c, e := range p.retired {
		if e.name == name {
			delete(p.retired, c)
			toClose = append(toClose, c)
		}
	}
	p.mu.Unlock()
	var firstErr error
	for _, c := range toClose {
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Evict removes the pooled entry for name only if its current client is
// exactly client, force-closing it. A no-op if name has already been
// replaced by a newer dial (avoids evicting a fresh, unrelated connection
// out from under a concurrent caller). Used by SSHRunner when a session-
// level call fails in a way that indicates the pooled connection itself is
// dead, to accelerate the next redial rather than waiting on Client.Wait().
func (p *SSHClientPool) Evict(name string, client *ssh.Client) {
	p.evictIfCurrent(name, client)
}

func (p *SSHClientPool) evictIfCurrent(name string, client *ssh.Client) {
	p.mu.Lock()
	if e, ok := p.entries[name]; ok && e.client == client {
		delete(p.entries, name)
	} else if _, ok := p.retired[client]; ok {
		delete(p.retired, client)
	} else {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	_ = client.Close()
}

// Peek returns the currently pooled client for name without dialing,
// reporting false if no live entry exists. Callers that already hold a
// reference (via a prior GetOrDial) can use this as a cheap hot-path check
// that does not touch the dial machinery or count as a dial
// attempt for backoff/circuit-breaker purposes.
func (p *SSHClientPool) Peek(name string) (*ssh.Client, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[name]
	if !ok {
		return nil, false
	}
	return e.client, true
}

// dialSSHContext obtains the transport conn for target (TCP to Addr, or
// target.Dial) and runs the SSH handshake over it via DialOverConn, with the
// whole operation bounded by ctx.
func dialSSHContext(ctx context.Context, target SSHTarget, config *ssh.ClientConfig) (*ssh.Client, error) {
	addr := target.Addr
	var conn net.Conn
	var err error
	if target.Dial != nil {
		conn, err = target.Dial(ctx)
		if err == nil && conn == nil {
			err = errors.New("custom dial returned a nil conn")
		}
		if err != nil {
			return nil, fmt.Errorf("ssh: custom dial %s: %w", addr, err)
		}
	} else {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("ssh: tcp dial %s: %w", addr, err)
		}
	}

	return DialOverConn(ctx, conn, addr, config)
}
