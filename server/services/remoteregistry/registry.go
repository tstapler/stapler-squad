package remoteregistry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

// Drain deadlines: a transport evicted by an edit or delete gets the long one so live session
// streams can finish; server shutdown gets the short one.
const (
	DefaultDrainTimeout    = 5 * time.Minute
	DefaultCloseAllTimeout = 5 * time.Second
)

// Factory builds the Transport for one remote kind. It carries no capability data: the
// remotespec table is the only source of per-kind behavior.
type Factory interface {
	// Validate checks the config fields this kind needs.
	Validate(rc *config.RemoteConfig) error
	// Build creates a Transport for rc; it must not call back into the Registry.
	Build(rc *config.RemoteConfig) (Transport, error)
}

// Clock is the registry's only time source, so tests drive the drain deadline without sleeping.
type Clock interface {
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Registry caches one Transport per remote, builds it through the Factory for the remote's
// kind, and owns its lifetime: Evict and CloseAll drain instead of killing.
type Registry struct {
	lookup       func(name string) (config.RemoteConfig, bool)
	flagEnabled  func(flag string) bool
	clock        Clock
	sshPool      *sshtransport.SSHClientPool
	drainTimeout time.Duration
	closeTimeout time.Duration

	mu        sync.Mutex
	factories map[remotespec.RemoteKind]Factory
	cache     map[string]*cacheEntry
	evictGen  map[string]uint64 // per remote name with a build in flight, bumped by Evict so that Build can tell it went stale
	building  map[string]int    // in-flight Build count per remote name
	closed    bool

	wg        sync.WaitGroup // drain goroutines
	shutdown  chan struct{}  // closed by CloseAll so in-progress drains switch to the short deadline
	closeCtx  context.Context
	closeOnce sync.Once

	forced    []*leasedTransport // transports cached at CloseAll, force-ended once the drains finish or ctx ends
	forceOnce sync.Once
}

type cacheEntry struct {
	kind        remotespec.RemoteKind
	tr          *leasedTransport
	fingerprint string
}

// RegistryOption configures NewRegistry.
type RegistryOption func(*Registry)

// WithLookup sets how Transport(name) finds a remote's saved config. Without it only transports
// already cached by TransportFor can be found by name.
func WithLookup(lookup func(name string) (config.RemoteConfig, bool)) RegistryOption {
	return func(r *Registry) { r.lookup = lookup }
}

// LookupFromConfig adapts a config loader to the lookup shape WithLookup and BuiltinDeps take.
func LookupFromConfig(load func() *config.Config) func(string) (config.RemoteConfig, bool) {
	return func(name string) (config.RemoteConfig, bool) {
		rc, ok := load().RemoteByName(name)
		if !ok {
			return config.RemoteConfig{}, false
		}
		return *rc, true
	}
}

// FlagsFromConfig adapts a config loader to the reader WithFlagEnabled takes. It re-reads the config
// on every call, so a flag set in config.json applies without a restart.
func FlagsFromConfig(load func() *config.Config) func(string) bool {
	return func(name string) bool { return load().GetFeatureFlag(name) }
}

// WithSSHPool replaces the process-wide SSH client pool the ssh factory dials through (the
// test-injection seam formerly on sessioncreate Deps).
func WithSSHPool(pool *sshtransport.SSHClientPool) RegistryOption {
	return func(r *Registry) { r.sshPool = pool }
}

// WithFlagEnabled supplies the feature-flag reader for kinds gated by remotespec's FlagName.
// Without it every gated kind is disabled.
func WithFlagEnabled(enabled func(flag string) bool) RegistryOption {
	return func(r *Registry) { r.flagEnabled = enabled }
}

// WithClock replaces the real clock (drain deadlines).
func WithClock(c Clock) RegistryOption { return func(r *Registry) { r.clock = c } }

// WithDrainTimeouts overrides the Evict and CloseAll drain deadlines.
func WithDrainTimeouts(evict, closeAll time.Duration) RegistryOption {
	return func(r *Registry) { r.drainTimeout, r.closeTimeout = evict, closeAll }
}

// NewRegistry returns an empty registry; register kinds with Register or RegisterBuiltinFactories.
func NewRegistry(opts ...RegistryOption) *Registry {
	r := &Registry{
		clock:        realClock{},
		sshPool:      sshtransport.DefaultSSHClientPool(),
		drainTimeout: DefaultDrainTimeout,
		closeTimeout: DefaultCloseAllTimeout,
		factories:    map[remotespec.RemoteKind]Factory{},
		cache:        map[string]*cacheEntry{},
		evictGen:     map[string]uint64{},
		building:     map[string]int{},
		shutdown:     make(chan struct{}),
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Register installs the Factory for kind. kind must have a row in the remotespec table.
func (r *Registry) Register(kind remotespec.RemoteKind, f Factory) error {
	if _, ok := remotespec.Capabilities(kind); !ok {
		return fmt.Errorf("%w: %q has no remotespec row", ErrUnknownKind, kind)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.factories[kind]; dup {
		return fmt.Errorf("remote kind %q already registered", kind)
	}
	r.factories[kind] = f
	if b, ok := f.(registryBinder); ok {
		b.bindRegistry(r)
	}
	return nil
}

// registryBinder lets a factory re-check its kind's feature flag at connect time through the
// registry that owns it, so a held transport stops dialing when the flag is switched off.
type registryBinder interface{ bindRegistry(r *Registry) }

// Kinds lists the registered kinds in a stable order.
func (r *Registry) Kinds() []remotespec.RemoteKind {
	r.mu.Lock()
	defer r.mu.Unlock()
	kinds := make([]remotespec.RemoteKind, 0, len(r.factories))
	for k := range r.factories {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	return kinds
}

// SSHPool is the pool the ssh factory dials through.
func (r *Registry) SSHPool() *sshtransport.SSHClientPool { return r.sshPool }

// Capabilities returns the remotespec row for kind, or ErrUnknownKind.
func (r *Registry) Capabilities(kind remotespec.RemoteKind) (remotespec.KindCapabilities, error) {
	caps, ok := remotespec.Capabilities(kind)
	if !ok {
		return remotespec.KindCapabilities{}, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return caps, nil
}

// Validate runs rc's kind Factory.Validate.
func (r *Registry) Validate(rc *config.RemoteConfig) error {
	f, _, err := r.factoryFor(KindOf(rc))
	if err != nil {
		return err
	}
	return f.Validate(rc)
}

// Pinner is an optional Factory capability: Pin rewrites rc at save time so it names what will run
// (the stdio kind resolves Command[0] to the vetted absolute path).
type Pinner interface {
	Pin(rc *config.RemoteConfig) error
}

// Pin runs rc's kind Factory.Pin when the kind has one, after Validate has accepted rc.
func (r *Registry) Pin(rc *config.RemoteConfig) error {
	f, _, err := r.factoryFor(KindOf(rc))
	if err != nil {
		return err
	}
	if p, ok := f.(Pinner); ok {
		return p.Pin(rc)
	}
	return nil
}

// KindOf is the one place a remote's kind is read; the empty kind is ssh. An unknown stored kind
// is returned as is so lookups fail with ErrUnknownKind instead of falling back to ssh.
func KindOf(rc *config.RemoteConfig) remotespec.RemoteKind {
	if rc.Kind == "" {
		return remotespec.KindSSH
	}
	return remotespec.RemoteKind(rc.Kind)
}

// CheckEnabled returns kind's capability row, or ErrUnknownKind, or ErrKindDisabled when the kind's
// feature flag is off. It checks no Factory, so it works before one is registered.
func (r *Registry) CheckEnabled(kind remotespec.RemoteKind) (remotespec.KindCapabilities, error) {
	caps, err := r.Capabilities(kind)
	if err != nil {
		return caps, err
	}
	if caps.FlagName != "" && (r.flagEnabled == nil || !r.flagEnabled(caps.FlagName)) {
		return caps, fmt.Errorf("%w: %s is off for kind %q", ErrKindDisabled, caps.FlagName, kind)
	}
	return caps, nil
}

func (r *Registry) factoryFor(kind remotespec.RemoteKind) (Factory, remotespec.KindCapabilities, error) {
	caps, err := r.CheckEnabled(kind)
	if err != nil {
		if errors.Is(err, ErrKindDisabled) {
			r.evictKind(kind)
		}
		return nil, caps, err
	}
	r.mu.Lock()
	f, ok := r.factories[kind]
	r.mu.Unlock()
	if !ok {
		return nil, caps, fmt.Errorf("%w: kind %q has no registered factory", ErrUnknownKind, kind)
	}
	return f, caps, nil
}

// Transport returns the cached Transport for the saved remote name, building it on first use or
// after its config changed. A remote the lookup cannot find is served from the cache if
// TransportFor built it earlier, else ErrUnknownRemote.
func (r *Registry) Transport(name string) (Transport, error) {
	if r.lookup != nil {
		if rc, ok := r.lookup(name); ok {
			return r.TransportFor(&rc)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.cache[name]; ok {
		return e.tr, nil
	}
	return nil, fmt.Errorf("%w: %q", ErrUnknownRemote, name)
}

// TransportFor is Transport for a config the caller already holds.
func (r *Registry) TransportFor(rc *config.RemoteConfig) (Transport, error) {
	return r.TransportForKind(KindOf(rc), rc)
}

// TransportForKind is TransportFor with the kind named explicitly. A build that an Evict raced is
// retried once against the new config; a second race returns ErrEvictedDuringBuild.
func (r *Registry) TransportForKind(kind remotespec.RemoteKind, rc *config.RemoteConfig) (Transport, error) {
	f, _, err := r.factoryFor(kind)
	if err != nil {
		return nil, err
	}
	fp, err := fingerprint(kind, rc)
	if err != nil {
		return nil, err
	}
	key := r.cacheKey(kind, rc, fp)
	tr, err := r.buildOrCached(kind, f, key, fp, rc)
	if errors.Is(err, ErrEvictedDuringBuild) {
		tr, err = r.buildOrCached(kind, f, key, fp, rc)
	}
	return tr, err
}

// buildOrCached returns the cached transport for key or builds and caches one, tracking the build
// in flight so Evict knows whether to invalidate it.
func (r *Registry) buildOrCached(kind remotespec.RemoteKind, f Factory, key, fp string, rc *config.RemoteConfig) (Transport, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrRegistryClosed
	}
	if e, ok := r.cache[key]; ok && e.fingerprint == fp {
		r.mu.Unlock()
		return e.tr, nil
	}
	gen := r.evictGen[rc.Name]
	r.building[rc.Name]++
	r.mu.Unlock()

	// Build outside the lock: it can read keychain and known-hosts files.
	inner, err := f.Build(rc)
	r.mu.Lock()
	stale := r.evictGen[rc.Name] != gen // read before endBuildLocked prunes the generation
	r.endBuildLocked(rc.Name)
	if err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if r.closed {
		r.mu.Unlock()
		_ = inner.Close()
		return nil, ErrRegistryClosed
	}
	if stale {
		r.mu.Unlock()
		_ = inner.Close() // Evict ran during Build: caching this would resurrect an evicted transport
		return nil, fmt.Errorf("%w: %q", ErrEvictedDuringBuild, rc.Name)
	}
	if e, ok := r.cache[key]; ok {
		if e.fingerprint == fp {
			r.mu.Unlock()
			_ = inner.Close() // lost the race to an identical build
			return e.tr, nil
		}
		r.drainLocked(key, e, r.drainTimeout, false)
		delete(r.cache, key)
	}
	e := &cacheEntry{kind: kind, tr: newLeasedTransport(inner), fingerprint: fp}
	r.cache[key] = e
	r.mu.Unlock()
	return e.tr, nil
}

// endBuildLocked drops a name's evict generation once its last in-flight build ends, so evictGen
// only holds names that currently have a build to invalidate.
func (r *Registry) endBuildLocked(name string) {
	if r.building[name]--; r.building[name] <= 0 {
		delete(r.building, name)
		delete(r.evictGen, name)
	}
}

// draftKeyPrefix namespaces the cache slot of a config that differs from the saved remote of the
// same name, so testing an unsaved edit never evicts the live transport.
const draftKeyPrefix = "\x00draft\x00"

// cacheKey is the remote's name for a saved config and a draft-namespaced name for a config that
// differs from the saved one. Without a lookup every config is treated as saved.
func (r *Registry) cacheKey(kind remotespec.RemoteKind, rc *config.RemoteConfig, fp string) string {
	if r.lookup == nil {
		return rc.Name
	}
	saved, ok := r.lookup(rc.Name)
	if !ok {
		return rc.Name
	}
	if savedFP, err := fingerprint(kind, &saved); err == nil && savedFP == fp {
		return rc.Name
	}
	return draftKeyPrefix + rc.Name
}

func fingerprint(kind remotespec.RemoteKind, rc *config.RemoteConfig) (string, error) {
	b, err := json.Marshal(rc)
	if err != nil {
		return "", fmt.Errorf("fingerprint remote %q: %w", rc.Name, err)
	}
	sum := sha256.Sum256(append([]byte(kind+"\x00"), b...))
	return hex.EncodeToString(sum[:]), nil
}

// Evict removes name's cached transport and drains it: the next lookup builds a new one, idle
// resources close at once, and the old transport closes when its in-flight work ends or at the
// drain deadline (live streams are then closed with a WARN). A name with no cached transport is a no-op.
func (r *Registry) Evict(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.building[name] > 0 {
		r.evictGen[name]++
	}
	for _, key := range []string{name, draftKeyPrefix + name} {
		if e, ok := r.cache[key]; ok {
			delete(r.cache, key)
			r.drainLocked(name, e, r.drainTimeout, false)
		}
	}
}

// evictKind drains every cached transport of kind with the short shutdown deadline. It is the
// flag-off path: a cached transport of a disabled kind must not outlive the next lookup.
func (r *Registry) evictKind(kind remotespec.RemoteKind) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, e := range r.cache {
		if e.kind != kind {
			continue
		}
		delete(r.cache, key)
		r.drainLocked(key, e, r.closeTimeout, true)
	}
}

// drainLocked starts the drain goroutine for e; r.mu is held so wg.Add cannot race CloseAll's Wait.
// force also ends the transport's pooled connection once it is closed (the flag-off path, where no
// replacement transport will share it).
func (r *Registry) drainLocked(name string, e *cacheEntry, timeout time.Duration, force bool) {
	idle := e.tr.lease.startDrain()
	e.tr.Drain()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.awaitIdle(name, e.tr, idle, timeout)
		if err := e.tr.Close(); err != nil {
			log.Warn("close drained remote transport", "remote", name, "err", err)
		}
		if force {
			e.tr.Shutdown()
		}
	}()
}

// awaitIdle waits for the transport to go idle; at the deadline it closes the remaining streams.
// Once CloseAll starts, a drain still waiting for its long deadline moves to the short one.
func (r *Registry) awaitIdle(name string, tr *leasedTransport, idle <-chan struct{}, timeout time.Duration) {
	select {
	case <-idle:
		return
	default:
	}
	select {
	case <-idle:
		return
	case <-r.clock.After(timeout):
	case <-r.shutdown:
		select {
		case <-idle:
			return
		case <-r.clock.After(r.closeTimeout):
		case <-r.closeCtx.Done():
		}
	}
	n := tr.lease.closeStreams()
	log.Warn("remote transport drain deadline reached; closed live streams", "remote", name, "streams", n)
}

// CloseAll drains every cached transport (and any drain still running) with the short
// deadline, closes them, and waits for that to finish or ctx to end. The registry then refuses
// new lookups. Safe to call more than once.
func (r *Registry) CloseAll(ctx context.Context) error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closeCtx = ctx
		r.closed = true
		for name, e := range r.cache {
			r.forced = append(r.forced, e.tr)
			r.drainLocked(name, e, r.closeTimeout, false)
			delete(r.cache, name)
		}
		r.mu.Unlock()
		close(r.shutdown)
	})
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	// A transport's Close leaves its pooled connection for a replacement to share; at shutdown
	// there is none, so end what remains, which also kills a wrapper that ignored stdin EOF.
	r.forceOnce.Do(func() {
		r.mu.Lock()
		forced := r.forced
		r.mu.Unlock()
		for _, tr := range forced {
			tr.Shutdown()
		}
	})
	return err
}
