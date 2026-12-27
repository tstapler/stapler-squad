package sshremote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

// RemoteConnectionState identifies where a configured remote's SSH
// connection currently stands, as tracked by RemoteHealthProber. No prior
// definition of this concept exists anywhere in the codebase (grepped
// session/, server/, pkg/ for RemoteConnectionState/ConnectionState before
// adding this) -- defined here, alongside the prober that owns the state
// machine, rather than in pkg/events: pkg/events imports session, and
// session (session/instance.go) already imports session/sshremote, so
// session/sshremote importing pkg/events back would be an import cycle
// (confirmed via `go list -deps`). This mirrors why PermissionRequestHandler
// is defined in THIS package rather than imported from server/services (see
// approval_relay.go's doc comment) -- same cycle shape, one layer over.
// pkg/events references this type instead (session/sshremote has no
// dependency back on pkg/events or session, so that direction is cycle-free)
// -- the same shape session/detection.DetectedStatus already has via
// pkg/events.Event.DetectedStatusTyped.
type RemoteConnectionState string

const (
	// RemoteConnectionStateDisconnected is a RemoteHealthProber's initial
	// state, and the state entered when either (a) the pooled *ssh.Client's
	// Wait() returns (a hard, push-driven disconnect signal), or (b) a
	// reconnect attempt has not yet succeeded.
	RemoteConnectionStateDisconnected RemoteConnectionState = "disconnected"
	// RemoteConnectionStateConnected is entered once the pooled *ssh.Client
	// is live and the most recent liveness check succeeded.
	RemoteConnectionStateConnected RemoteConnectionState = "connected"
	// RemoteConnectionStateReconnecting is a soft, between-hard-disconnects
	// signal: the pooled *ssh.Client's Wait() has not returned (no hard
	// teardown observed), but the most recent periodic liveness check (a
	// trivial no-op remote command) failed -- e.g. a stalled or degraded
	// network path, or the remote host rejecting new channels while the
	// underlying transport connection is still technically up.
	RemoteConnectionStateReconnecting RemoteConnectionState = "reconnecting"
	// RemoteConnectionStateNeedsTrust means the remote's kind requires a trusted host key and the
	// known-hosts store has none for it. The prober starts no wrapper in this state; an entry
	// appearing in the store (written by the RPC or by `remote trust`) ends it on the next tick.
	RemoteConnectionStateNeedsTrust RemoteConnectionState = "needs_trust"
)

// HealthEventPublisher is anything that can be notified of a remote's
// connection-state transition. Defined here (the consumer package) rather
// than importing pkg/events.EventBus/NewRemoteHealthChangedEvent directly,
// which would create the import cycle described on RemoteConnectionState's
// doc comment -- mirrors PermissionRequestHandler's identical rationale in
// approval_relay.go.
//
// Unlike PermissionRequestHandler (which *server/services/approvals.ApprovalHandler
// already satisfies structurally with zero changes), no existing production
// type satisfies this interface yet: pkg/events.EventBus.Publish takes a
// *pkg/events.Event, not this signature. The production wiring that starts
// a RemoteHealthProber per configured remote (Task 6.4.1c, server/server.go
// -- out of scope for this change) is expected to supply a small adapter
// that calls events.NewRemoteHealthChangedEvent(remoteName, state,
// previousState) and hands the result to an *events.EventBus.Publish.
type HealthEventPublisher interface {
	// PublishRemoteHealthChanged is called synchronously on every actual
	// state transition (never on a no-op "transitioned to the state it was
	// already in" check) -- implementations that do I/O should not block
	// the prober's watcher/liveness goroutines for long.
	PublishRemoteHealthChanged(remoteName string, state, previousState RemoteConnectionState)
}

// defaultLivenessCheckInterval bounds how often RemoteHealthProber issues a
// trivial no-op remote command over the shared pooled connection to detect
// RemoteConnectionStateReconnecting, per Task 6.4.1b. Every check also
// doubles as a reconnect attempt when nothing is currently pooled --
// SSHRunner.Run's own client() step dials through the shared
// SSHClientPool, governed by SSHRunner's own backoff/circuit-breaker, so
// this prober does not reimplement backoff/reconnect-retry logic itself.
const defaultLivenessCheckInterval = 15 * time.Second

// defaultLivenessCheckTimeout bounds a single liveness check so a stalled
// remote can't wedge the prober's liveness-check goroutine indefinitely.
// Mirrors approval_relay.go's defaultDialTimeout convention.
const defaultLivenessCheckTimeout = 10 * time.Second

// RemoteHealthProber tracks one configured remote's SSH connection health
// and publishes push-driven connected/reconnecting/disconnected state
// transitions via HealthEventPublisher, per Epic 6.4 / Story 6.4.1.
//
// It never dials its own connection: transport must be bound to the same remote as remoteName, so
// liveness checks and the session runners share one connection. Disconnects are push-driven when
// transport implements disconnectNotifier, plus a periodic `true` probe for a connection that is up
// but not answering. Redialing is the transport's job; the prober has no Reset.
type RemoteHealthProber struct {
	transport  LivenessTransport
	remoteName string
	publisher  HealthEventPublisher

	livenessInterval time.Duration
	livenessTimeout  time.Duration

	// cost is non-nil only for kinds whose probe starts a wrapper process; it replaces the fixed
	// livenessInterval with a backed-off, start-capped schedule. nil keeps the direct-remote behavior.
	cost         *CostPolicy
	trustCheck   func() (bool, error) // nil: the remote's kind needs no host-key trust
	onStart      func()
	clock        proberClock
	onParked     func() // test seam: called once the loop is waiting for its next tick
	startsMu     sync.Mutex
	starts       []time.Time // scheduled-probe starts inside the last hour (cap bookkeeping)
	probeMu      sync.Mutex  // serializes scheduled and explicit probes: never two at once
	stateMu      sync.Mutex
	state        RemoteConnectionState
	failures     int // consecutive failed probes; drives backoff
	lastProbeErr error

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	startOnce sync.Once
	stopOnce  sync.Once
}

// RemoteHealthProberOption configures a RemoteHealthProber at construction
// time.
type RemoteHealthProberOption func(*RemoteHealthProber)

// withLivenessCheckInterval overrides the default liveness-check interval.
// Unexported: only same-package tests need a faster-than-production
// interval to keep test runtime bounded, mirroring approval_relay.go's
// withPollInterval.
func withLivenessCheckInterval(d time.Duration) RemoteHealthProberOption {
	return func(p *RemoteHealthProber) { p.livenessInterval = d }
}

// withLivenessCheckTimeout overrides the default per-check timeout.
// Unexported for the same reason as withLivenessCheckInterval.
func withLivenessCheckTimeout(d time.Duration) RemoteHealthProberOption {
	return func(p *RemoteHealthProber) { p.livenessTimeout = d }
}

// CostPolicy bounds how often a prober may start a remote-spawned wrapper process. A direct SSH
// remote has no such cost and does not use it; the caller opts in for kinds whose
// remotespec.Capabilities(kind).SpawnsProcess is true. Zero fields take the default.
type CostPolicy struct {
	MinInterval      time.Duration // spacing between probes while healthy
	MaxBackoff       time.Duration // ceiling for the doubled interval after consecutive failures
	ProbeTimeout     time.Duration // a probe still running at this age is cancelled
	MaxStartsPerHour int           // scheduled probes allowed in any rolling hour
}

// DefaultWrapperCostPolicy is the policy for process-spawning kinds: 60 s apart, doubling to 15 min
// on failure, 30 s per probe, at most 20 wrapper starts per hour.
func DefaultWrapperCostPolicy() CostPolicy {
	return CostPolicy{MinInterval: time.Minute, MaxBackoff: 15 * time.Minute, ProbeTimeout: 30 * time.Second, MaxStartsPerHour: 20}
}

func (c CostPolicy) withDefaults() CostPolicy {
	d := DefaultWrapperCostPolicy()
	if c.MinInterval <= 0 {
		c.MinInterval = d.MinInterval
	}
	if c.MaxBackoff < c.MinInterval {
		c.MaxBackoff = max(d.MaxBackoff, c.MinInterval)
	}
	if c.ProbeTimeout <= 0 {
		c.ProbeTimeout = d.ProbeTimeout
	}
	if c.MaxStartsPerHour <= 0 {
		c.MaxStartsPerHour = d.MaxStartsPerHour
	}
	return c
}

// ErrProbeTimeout marks a liveness probe cancelled because it outlived its timeout.
var ErrProbeTimeout = errors.New("sshremote: liveness probe timed out")

// ErrProbeStartCapReached is the cause reported while the hourly wrapper-start cap is exhausted.
var ErrProbeStartCapReached = errors.New("sshremote: hourly liveness-probe start cap reached")

// WithCostPolicy makes the prober schedule probes under p (see CostPolicy).
func WithCostPolicy(p CostPolicy) RemoteHealthProberOption {
	return func(h *RemoteHealthProber) {
		c := p.withDefaults()
		h.cost = &c
	}
}

// ErrNeedsTrust is the cause reported while the remote has no trusted host key.
var ErrNeedsTrust = errors.New("sshremote: remote has no trusted host key; run `stapler-squad remote trust <name>`")

// WithTrustCheck makes the prober consult check before every scheduled dial and start no wrapper
// while it reports false: the remote then reads NeedsTrust. check must re-read the known-hosts
// file on each call (the trust CLI runs in another process) and spawn nothing. A check error is
// treated as untrusted. The caller opts in for kinds whose capability row has RequiresHostKeyTrust.
func WithTrustCheck(check func() (bool, error)) RemoteHealthProberOption {
	return func(h *RemoteHealthProber) { h.trustCheck = check }
}

// WithProcessStartHook registers f to run once for every probe that starts a wrapper, scheduled or
// explicit, so a metric can count starts.
func WithProcessStartHook(f func()) RemoteHealthProberOption {
	return func(h *RemoteHealthProber) { h.onStart = f }
}

// proberClock is the time source for the probe schedule, so tests advance it without sleeping.
type proberClock interface {
	Now() time.Time
	NewTimer(d time.Duration) proberTimer
	AfterFunc(d time.Duration, f func()) proberTimer
}

type proberTimer interface {
	C() <-chan time.Time
	Stop() bool
}

type realProberClock struct{}

type realProberTimer struct{ *time.Timer }

func (t realProberTimer) C() <-chan time.Time { return t.Timer.C }

func (realProberClock) Now() time.Time { return time.Now() }
func (realProberClock) NewTimer(d time.Duration) proberTimer {
	return realProberTimer{time.NewTimer(d)}
}
func (realProberClock) AfterFunc(d time.Duration, f func()) proberTimer {
	return realProberTimer{time.AfterFunc(d, f)}
}

// NewRemoteHealthProber constructs a RemoteHealthProber for a single
// configured remote: transport runs this prober's periodic liveness checks
// and signals reconnects; it MUST be bound to the same remote as remoteName
// (see this type's doc comment) and, like a UnixDialer, has a single reader of
// its channels; publisher receives every actual state transition.
func NewRemoteHealthProber(
	transport LivenessTransport,
	remoteName string,
	publisher HealthEventPublisher,
	opts ...RemoteHealthProberOption,
) (*RemoteHealthProber, error) {
	if transport == nil {
		return nil, errors.New("sshremote: NewRemoteHealthProber: transport must not be nil")
	}
	if remoteName == "" {
		return nil, errors.New("sshremote: NewRemoteHealthProber: remoteName must not be empty")
	}
	if publisher == nil {
		return nil, errors.New("sshremote: NewRemoteHealthProber: publisher must not be nil")
	}

	p := &RemoteHealthProber{
		transport:        transport,
		remoteName:       remoteName,
		publisher:        publisher,
		livenessInterval: defaultLivenessCheckInterval,
		livenessTimeout:  defaultLivenessCheckTimeout,
		state:            RemoteConnectionStateDisconnected,
		clock:            realProberClock{},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// State returns the prober's current view of the remote's connection state.
// Exposed for tests and observability, mirroring SSHClientPool.RefCount's
// convention.
func (p *RemoteHealthProber) State() RemoteConnectionState {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.state
}

// NextProbeDelay is the wait before the next scheduled probe given the current failure streak:
// the fixed liveness interval for a direct remote, the backed-off interval under a CostPolicy.
func (p *RemoteHealthProber) NextProbeDelay() time.Duration { return p.nextDelay() }

// HasCostPolicy reports whether probes are scheduled under a CostPolicy.
func (p *RemoteHealthProber) HasCostPolicy() bool { return p.cost != nil }

// GatesOnTrust reports whether the prober starts no wrapper until the host key is trusted.
func (p *RemoteHealthProber) GatesOnTrust() bool { return p.trustCheck != nil }

// Start begins the prober's two background loops: watchConnection (the
// push-driven path, subscribed to the transport's reconnect signal)
// and runLivenessLoop (the periodic soft-degradation/reconnect-attempt
// path). Safe to call at most once per RemoteHealthProber; later calls are
// a no-op.
func (p *RemoteHealthProber) Start(ctx context.Context) {
	p.startOnce.Do(func() {
		p.ctx, p.cancel = context.WithCancel(ctx)

		var disconnects <-chan struct{} // nil blocks forever when the transport has no push signal
		if n, ok := p.transport.(disconnectNotifier); ok {
			disconnects = n.Disconnects()
		}
		p.wg.Add(2)
		go p.watchConnection(p.transport.Reconnects(), disconnects)
		go p.runLivenessLoop()

		log.Info("remote health prober started", "remote", p.remoteName)
	})
}

// Stop halts the prober's watchReconnects and runLivenessLoop goroutines
// and waits for both to exit. Safe to call multiple times, or without a
// prior Start.
//
// Stop also closes the transport if it implements io.Closer (releasing its
// reconnect subscription). The SSH adapter's own death watcher is not joined
// by that Close and drops a stale post-Stop disconnect signal.
func (p *RemoteHealthProber) Stop() {
	p.stopOnce.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
		p.wg.Wait()
		if c, ok := p.transport.(io.Closer); ok {
			_ = c.Close()
		}
		log.Info("remote health prober stopped", "remote", p.remoteName)
	})
}

// watchConnection consumes the transport's reconnect (and, when present,
// disconnect) channels for as long as the prober is running. Each reconnect --
// including the priming one if a connection already exists when Start is
// called -- means "now connected"; each disconnect means the live connection
// died and was evicted.
func (p *RemoteHealthProber) watchConnection(reconnects, disconnects <-chan struct{}) {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			return
		case _, ok := <-reconnects:
			if !ok {
				return
			}
			p.transition(RemoteConnectionStateConnected)
		case _, ok := <-disconnects:
			if !ok {
				disconnects = nil
				continue
			}
			p.transition(RemoteConnectionStateDisconnected)
		}
	}
}

// runLivenessLoop probes on a schedule until the prober is stopped. The next wait starts only after
// the current probe returns, so probes never overlap.
func (p *RemoteHealthProber) runLivenessLoop() {
	defer p.wg.Done()

	for {
		t := p.clock.NewTimer(p.nextDelay())
		if p.onParked != nil {
			p.onParked()
		}
		select {
		case <-p.ctx.Done():
			t.Stop()
			return
		case <-t.C():
			p.scheduledProbe()
		}
	}
}

// nextDelay is the fixed liveness interval for a direct remote, and for a process-spawning kind
// MinInterval doubled once per consecutive failure up to MaxBackoff.
func (p *RemoteHealthProber) nextDelay() time.Duration {
	if p.cost == nil {
		return p.livenessInterval
	}
	p.stateMu.Lock()
	n := p.failures
	p.stateMu.Unlock()
	d := p.cost.MinInterval
	for i := 0; i < n && d < p.cost.MaxBackoff; i++ {
		d *= 2
	}
	return min(d, p.cost.MaxBackoff)
}

// scheduledProbe runs one tick's probe, unless the hourly start cap is spent.
func (p *RemoteHealthProber) scheduledProbe() {
	if !p.trustedForScheduledProbe() {
		return
	}
	if p.cost != nil && !p.reserveStart() {
		p.stateMu.Lock()
		p.lastProbeErr = ErrProbeStartCapReached
		p.stateMu.Unlock()
		p.transition(RemoteConnectionStateDisconnected)
		return
	}
	_ = p.runProbe(p.ctx, p.probeTimeout())
}

// trustedForScheduledProbe is the pre-dial gate: an untrusted remote reads NeedsTrust and costs no
// wrapper start and no hourly-cap slot. It is a file read, never a spawn.
func (p *RemoteHealthProber) trustedForScheduledProbe() bool {
	if p.hostTrusted() {
		return true
	}
	p.stateMu.Lock()
	p.lastProbeErr = ErrNeedsTrust
	p.stateMu.Unlock()
	p.transition(RemoteConnectionStateNeedsTrust)
	return false
}

// hostTrusted reports whether the remote may be dialed; a prober with no trust check always may.
func (p *RemoteHealthProber) hostTrusted() bool {
	if p.trustCheck == nil {
		return true
	}
	ok, err := p.trustCheck()
	return err == nil && ok
}

// checkLiveness runs one probe at the liveness timeout; kept as the direct-drive entry for tests.
func (p *RemoteHealthProber) checkLiveness() {
	_ = p.runProbe(p.ctx, p.livenessTimeout)
}

func (p *RemoteHealthProber) probeTimeout() time.Duration {
	if p.cost != nil {
		return p.cost.ProbeTimeout
	}
	return p.livenessTimeout
}

// reserveStart claims one of the rolling hour's scheduled-start slots.
func (p *RemoteHealthProber) reserveStart() bool {
	now := p.clock.Now()
	p.startsMu.Lock()
	defer p.startsMu.Unlock()
	kept := p.starts[:0]
	for _, t := range p.starts {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	p.starts = kept
	if len(p.starts) >= p.cost.MaxStartsPerHour {
		return false
	}
	p.starts = append(p.starts, now)
	return true
}

// ProbeNow runs one probe immediately, outside the schedule and exempt from the hourly start cap
// and from the needs-trust gate: an explicit operator Test or trust action. It still honors the per-probe timeout and updates
// state, and is serialized with scheduled probes.
func (p *RemoteHealthProber) ProbeNow(ctx context.Context) error {
	return p.runProbe(ctx, p.probeTimeout())
}

// LastProbeError returns the cause of the latest failed or skipped probe, nil after a success.
func (p *RemoteHealthProber) LastProbeError() error {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.lastProbeErr
}

// runProbe runs a no-op remote command (transport.Run(ctx, "", "true")) bounded by timeout. A
// failure while connected is the Reconnecting signal a Wait()-only check cannot see; a failure
// while already down is a no-op transition, so a long outage does not flood the event bus.
func (p *RemoteHealthProber) runProbe(ctx context.Context, timeout time.Duration) error {
	p.probeMu.Lock()
	defer p.probeMu.Unlock()

	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := p.clock.AfterFunc(timeout, cancel)
	defer timer.Stop()

	if p.onStart != nil {
		p.onStart()
	}
	_, err := p.transport.Run(pctx, "", "true")

	// Stop() cancelling ctx while a probe is in flight surfaces as a context.Canceled-wrapping error,
	// indistinguishable from a genuine failure; without this guard every service restart would publish
	// a spurious connected->reconnecting transition. Mirrors watchClientDeath's identical guard.
	if ctx.Err() != nil {
		return err
	}

	if err != nil {
		if pctx.Err() != nil {
			err = fmt.Errorf("%w after %s: %w", ErrProbeTimeout, timeout, err)
		}
		p.stateMu.Lock()
		p.failures++
		p.lastProbeErr = err
		p.stateMu.Unlock()
		switch p.State() {
		case RemoteConnectionStateConnected:
			p.transition(RemoteConnectionStateReconnecting)
		case RemoteConnectionStateNeedsTrust:
			// Trusted now but the dial failed: no longer a trust problem. An explicit probe of a
			// still-untrusted remote stays NeedsTrust.
			if p.hostTrusted() {
				p.transition(RemoteConnectionStateDisconnected)
			}
		}
		return err
	}
	p.stateMu.Lock()
	p.failures = 0
	p.lastProbeErr = nil
	p.stateMu.Unlock()
	p.transition(RemoteConnectionStateConnected)
	return nil
}

// transition atomically compares-and-sets p.state, publishing via
// p.publisher ONLY when newState actually differs from the prior state --
// the "publish on state transitions... not on every tick" requirement from
// this epic's goal. The compare-and-set itself happens under stateMu; the
// publisher call happens after releasing it, so a slow/blocking publisher
// implementation can't stall the next transition's lock acquisition.
func (p *RemoteHealthProber) transition(newState RemoteConnectionState) {
	p.stateMu.Lock()
	old := p.state
	if old == newState {
		p.stateMu.Unlock()
		return
	}
	p.state = newState
	p.stateMu.Unlock()

	log.Info("remote health state transition", "remote", p.remoteName, "from", string(old), "to", string(newState))
	p.publisher.PublishRemoteHealthChanged(p.remoteName, newState, old)
}
