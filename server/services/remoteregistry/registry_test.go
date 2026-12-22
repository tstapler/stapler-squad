package remoteregistry

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// fakeClock fires After channels only when the test advances it.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Duration
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Duration
	ch chan time.Time
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waiters = append(c.waiters, fakeWaiter{at: c.now + d, ch: ch})
	return ch
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now += d
	kept := c.waiters[:0]
	for _, w := range c.waiters {
		if w.at <= c.now {
			w.ch <- time.Time{}
		} else {
			kept = append(kept, w)
		}
	}
	c.waiters = kept
}

// waiting reports how many After timers are armed.
func (c *fakeClock) waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// fakeTransport records its lifecycle and lets a test hold a Run open or open a stream.
type fakeTransport struct {
	runStarted chan struct{}
	runRelease chan struct{}
	drained    atomic.Bool
	closed     chan struct{}
	closeOnce  sync.Once
	streamOut  *io.PipeReader
	streamWr   *io.PipeWriter
}

func newFakeTransport() *fakeTransport {
	t := &fakeTransport{runStarted: make(chan struct{}, 4), runRelease: make(chan struct{}), closed: make(chan struct{})}
	t.streamOut, t.streamWr = io.Pipe()
	return t
}

func (t *fakeTransport) Runner() tmux.CommandRunner { return fakeRunner{t} }
func (t *fakeTransport) Pty() tmux.RemotePtyFactory { return fakePtyFactory{} }
func (t *fakeTransport) Approval() sshremote.UnixDialer {
	return nil
}
func (t *fakeTransport) Liveness() sshremote.LivenessTransport { return nil }
func (t *fakeTransport) Dial(context.Context) error            { return nil }
func (t *fakeTransport) Drain()                                { t.drained.Store(true) }
func (t *fakeTransport) Close() error {
	t.closeOnce.Do(func() { close(t.closed) })
	return nil
}
func (t *fakeTransport) isClosed() bool {
	select {
	case <-t.closed:
		return true
	default:
		return false
	}
}

type fakeRunner struct{ t *fakeTransport }

func (r fakeRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	r.t.runStarted <- struct{}{}
	<-r.t.runRelease
	return []byte("ok"), nil
}

func (r fakeRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nopWriteCloser{io.Discard}, r.t.streamOut, func() error { return nil }, nil
}
func (fakeRunner) IsRemote() bool { return true }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

type fakePtyFactory struct{}

func (fakePtyFactory) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return &fakePtySession{}, nil
}

type fakePtySession struct{ closed atomic.Bool }

func (*fakePtySession) Read([]byte) (int, error)    { return 0, io.EOF }
func (*fakePtySession) Write(p []byte) (int, error) { return len(p), nil }
func (p *fakePtySession) Close() error              { p.closed.Store(true); return nil }
func (*fakePtySession) Resize(int, int) error       { return nil }

type fakeFactory struct {
	mu        sync.Mutex
	built     []*fakeTransport
	validated int
}

func (f *fakeFactory) Validate(*config.RemoteConfig) error {
	f.mu.Lock()
	f.validated++
	f.mu.Unlock()
	return nil
}

func (f *fakeFactory) Build(*config.RemoteConfig) (Transport, error) {
	t := newFakeTransport()
	f.mu.Lock()
	f.built = append(f.built, t)
	f.mu.Unlock()
	return t, nil
}

func (f *fakeFactory) transports() []*fakeTransport {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeTransport(nil), f.built...)
}

func newFakeRegistry(t *testing.T, opts ...RegistryOption) (*Registry, *fakeFactory, *fakeClock) {
	t.Helper()
	clock := &fakeClock{}
	reg := NewRegistry(append([]RegistryOption{WithClock(clock)}, opts...)...)
	f := &fakeFactory{}
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	return reg, f, clock
}

func rc(name, host string) *config.RemoteConfig {
	return &config.RemoteConfig{Name: name, Host: host, User: "u", BasePath: "/w"}
}

// recv waits for ch with a bound so a regression fails the test instead of hanging it.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a result")
		panic("unreachable")
	}
}

func inflightOf(tr Transport) int {
	l := tr.(*leasedTransport).lease
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inflight
}

func requireClosed(t *testing.T, ft *fakeTransport) {
	t.Helper()
	select {
	case <-ft.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("transport was not closed")
	}
}

func TestRegistry_should_ReturnTheSameTransport_When_ConfigIsUnchanged(t *testing.T) {
	t.Parallel()
	reg, f, _ := newFakeRegistry(t)

	a, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	b, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)

	require.Same(t, a, b)
	require.Same(t, a.Runner(), b.Runner(), "the shared runner is the one that owns the limiter and shells")
	require.Len(t, f.transports(), 1)
}

func TestRegistry_should_BuildNewTransportAndDrainOld_When_ConfigChanges(t *testing.T) {
	t.Parallel()
	reg, f, _ := newFakeRegistry(t)
	first, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)

	second, err := reg.TransportFor(rc("r", "h2"))
	require.NoError(t, err)

	require.NotSame(t, first, second)
	old := f.transports()[0]
	requireClosed(t, old)
	require.True(t, old.drained.Load())
	require.False(t, f.transports()[1].isClosed())
}

func TestRegistry_should_FindCachedTransportByName_When_LookupHasNoEntry(t *testing.T) {
	t.Parallel()
	reg, _, _ := newFakeRegistry(t, WithLookup(func(string) (config.RemoteConfig, bool) { return config.RemoteConfig{}, false }))
	built, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)

	got, err := reg.Transport("r")
	require.NoError(t, err)
	require.Same(t, built, got)

	_, err = reg.Transport("missing")
	require.ErrorIs(t, err, ErrUnknownRemote)
}

func TestRegistry_should_BuildFromSavedConfig_When_LookedUpByName(t *testing.T) {
	t.Parallel()
	saved := rc("r", "h1")
	reg, f, _ := newFakeRegistry(t, WithLookup(func(name string) (config.RemoteConfig, bool) { return *saved, name == "r" }))

	a, err := reg.Transport("r")
	require.NoError(t, err)
	b, err := reg.Transport("r")
	require.NoError(t, err)
	require.Same(t, a, b)

	saved.Host = "h2"
	c, err := reg.Transport("r")
	require.NoError(t, err)
	require.NotSame(t, a, c)
	requireClosed(t, f.transports()[0])
}

func TestRegistry_should_ReturnTypedErrors_When_KindIsUnknownOrDisabled(t *testing.T) {
	t.Parallel()
	reg, _, _ := newFakeRegistry(t)
	cmdFactory := &fakeFactory{}
	require.NoError(t, reg.Register(remotespec.KindCommand, cmdFactory))

	_, err := reg.TransportForKind("bogus", rc("r", "h"))
	require.ErrorIs(t, err, ErrUnknownKind)

	_, err = reg.TransportForKind(remotespec.KindCommand, rc("r", "h"))
	require.ErrorIs(t, err, ErrKindDisabled, "a flag-gated kind is disabled when its flag is off")
	require.Empty(t, cmdFactory.transports())

	enabled := NewRegistry(WithFlagEnabled(func(flag string) bool { return flag == "ssh_command_remotes" }))
	require.NoError(t, enabled.Register(remotespec.KindCommand, cmdFactory))
	_, err = enabled.TransportForKind(remotespec.KindCommand, rc("r", "h"))
	require.NoError(t, err)

	_, err = reg.TransportForKind(remotespec.KindStdio, rc("r", "h"))
	require.ErrorIs(t, err, ErrKindDisabled)
	require.Error(t, reg.Register("bogus", &fakeFactory{}), "a kind without a remotespec row cannot be registered")
}

func TestRegistry_should_RegisterOnlyKindsInTheRemotespecTable(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	require.NoError(t, RegisterBuiltinFactories(reg, BuiltinDeps{}))

	table := map[remotespec.RemoteKind]bool{}
	for _, k := range remotespec.Kinds() {
		_, ok := remotespec.Capabilities(k)
		require.True(t, ok)
		table[k] = true
	}
	for _, k := range reg.Kinds() {
		require.True(t, table[k], "registered kind %q is not a remotespec table key", k)
	}
	require.Equal(t, []remotespec.RemoteKind{remotespec.KindSSH, remotespec.KindSSHConfig, remotespec.KindStdio}, reg.Kinds(), "command (exec transport) is not built under Path A")
	for _, k := range []remotespec.RemoteKind{remotespec.KindStdio, remotespec.KindCommand, remotespec.KindSSHConfig} {
		caps, _ := remotespec.Capabilities(k)
		require.True(t, caps.PathConditional, "%s must stay PathConditional", k)
	}
}

func TestRegistry_should_ValidateThroughTheKindFactory(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	require.NoError(t, RegisterBuiltinFactories(reg, BuiltinDeps{}))

	require.NoError(t, reg.Validate(rc("r", "h")))
	require.Error(t, reg.Validate(&config.RemoteConfig{Name: "r"}))
}

// kindSwitchPattern is the Story 2.1.4 gate: kind behavior lives behind the registry and the
// remotespec table, so the remote paths contain no switch on a kind and no case on a kind constant.
var kindSwitchPattern = regexp.MustCompile(`switch[^{]*[Kk]ind\b|case +(remotespec\.)?Kind[A-Z]`)

func TestRemotePaths_should_ContainNoKindSwitch_When_ScannedOutsideTheRegistry(t *testing.T) {
	t.Parallel()
	roots := []string{
		".", "../remote", "../sessioncreate", "../../../session/sshremote", "../../../session/sshtransport",
		"../../../session/proccontract", "../../../session/pane", "../../../session/cmdtransport",
	}
	if _, err := os.Stat("../../../config/types.go"); err != nil {
		t.Skip("repository sources are not in this sandbox (Bazel runfiles); the native go test run enforces the gate")
	}
	files := []string{"../../../config/types.go"}
	for _, root := range roots {
		matches, err := filepath.Glob(filepath.Join(root, "*.go"))
		require.NoError(t, err)
		files = append(files, matches...)
	}
	require.NotEmpty(t, files)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		require.Falsef(t, kindSwitchPattern.Match(src), "%s switches on a remote kind; ask the registry or the remotespec table instead", f)
	}
}

func TestRegistry_should_FinishInFlightRunBeforeClosing_When_Evicted(t *testing.T) {
	t.Parallel()
	reg, f, _ := newFakeRegistry(t)
	old, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	ft := f.transports()[0]

	runDone := make(chan error, 1)
	go func() {
		_, runErr := old.Runner().Run(context.Background(), "", "x")
		runDone <- runErr
	}()
	recv(t, ft.runStarted)

	require.Equal(t, 1, inflightOf(old), "a running Run counts as in-flight")

	reg.Evict("r")

	next, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	require.NotSame(t, old, next, "the next lookup builds from the new transport, not the draining one")
	require.True(t, ft.drained.Load(), "idle resources close at once")
	require.False(t, ft.isClosed(), "an in-flight Run keeps the old transport open")

	close(ft.runRelease)
	require.NoError(t, recv(t, runDone))
	requireClosed(t, ft)
}

func TestRegistry_should_KeepStreamUntilDeadline_When_EvictedWithLiveStream(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reg, f, clock := newFakeRegistry(t)
		tr, err := reg.TransportFor(rc("r", "h1"))
		require.NoError(t, err)
		ft := f.transports()[0]
		_, stdout, _, err := tr.Runner().Start(context.Background(), "", "tmux")
		require.NoError(t, err)

		reg.Evict("r")
		synctest.Wait() // the drain goroutine is now blocked on the fake clock
		require.Equal(t, 1, clock.waiting(), "the drain deadline timer is armed")

		clock.Advance(DefaultDrainTimeout - time.Second)
		readErr := make(chan error, 1)
		go func() { _, e := stdout.Read(make([]byte, 1)); readErr <- e }()
		synctest.Wait()
		select {
		case <-readErr:
			t.Fatal("the stream was closed before the drain deadline")
		default:
		}
		require.False(t, ft.isClosed())

		clock.Advance(time.Second)
		synctest.Wait()
		select {
		case e := <-readErr:
			require.Error(t, e, "the stream is force-closed at the deadline")
		default:
			t.Fatal("the stream was not closed at the deadline")
		}
		require.True(t, ft.isClosed())
	})
}

func TestRegistry_should_CloseTransportAtOnce_When_LastStreamEndsBeforeDeadline(t *testing.T) {
	t.Parallel()
	reg, f, _ := newFakeRegistry(t)
	tr, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	_, stdout, _, err := tr.Runner().Start(context.Background(), "", "tmux")
	require.NoError(t, err)
	p, err := tr.Pty().StartPty(context.Background(), &pty.Winsize{}, "", "tmux")
	require.NoError(t, err)

	reg.Evict("r")
	require.False(t, f.transports()[0].isClosed())
	require.NoError(t, stdout.Close())
	require.False(t, f.transports()[0].isClosed(), "the PTY session is still open")
	require.NoError(t, p.Close())

	requireClosed(t, f.transports()[0])
}

func TestRegistry_should_BeNoop_When_EvictingUnknownRemote(t *testing.T) {
	t.Parallel()
	reg, _, _ := newFakeRegistry(t)
	reg.Evict("never-built")
}

// Not parallel: goleak inspects every goroutine in the process, so it must not overlap other tests.
func TestRegistry_should_LeakNothing_When_CloseAllDrainsEveryTransport(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	reg, f, clock := newFakeRegistry(t)
	idle, err := reg.TransportFor(rc("idle", "h"))
	require.NoError(t, err)
	busy, err := reg.TransportFor(rc("busy", "h"))
	require.NoError(t, err)
	_, _, _, err = busy.Runner().Start(context.Background(), "", "tmux")
	require.NoError(t, err)
	evicted, err := reg.TransportFor(rc("evicted", "h"))
	require.NoError(t, err)
	_, _, _, err = evicted.Runner().Start(context.Background(), "", "tmux")
	require.NoError(t, err)
	reg.Evict("evicted") // still waiting on its 5 minute deadline when shutdown starts
	require.NotNil(t, idle)

	done := make(chan error, 1)
	go func() { done <- reg.CloseAll(context.Background()) }()
	// Each of the two non-idle drains arms its own deadline and, once shutdown starts, re-arms the 5 s one.
	require.Eventually(t, func() bool { return clock.waiting() == 4 }, 5*time.Second, time.Millisecond)
	clock.Advance(DefaultCloseAllTimeout)

	require.NoError(t, recv(t, done))
	for _, ft := range f.transports() {
		require.True(t, ft.isClosed())
	}
	_, err = reg.TransportFor(rc("late", "h"))
	require.ErrorIs(t, err, ErrRegistryClosed)
	require.NoError(t, reg.CloseAll(context.Background()), "a second CloseAll is a no-op")
}

func TestRegistry_should_ReturnContextError_When_CloseAllOutlastsItsContext(t *testing.T) {
	t.Parallel()
	reg, _, _ := newFakeRegistry(t)
	tr, err := reg.TransportFor(rc("r", "h"))
	require.NoError(t, err)
	_, _, _, err = tr.Runner().Start(context.Background(), "", "tmux")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ErrorIs(t, reg.CloseAll(ctx), context.Canceled)
}

// Not parallel: WithIsolatedStateDir and keyring.MockInit isolate process-wide state (HOME, keyring).
func TestSSHTransport_should_GiveEachConsumerItsOwnView_When_SharedByNameLookups(t *testing.T) {
	knownHosts, keyStore := newIsolatedStores(t)
	reg := NewRegistry(WithSSHPool(sshtransport.NewSSHClientPool()))
	require.NoError(t, RegisterBuiltinFactories(reg, BuiltinDeps{Stores: func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return keyStore, knownHosts }}))
	tr, err := reg.TransportFor(&config.RemoteConfig{Name: "r", Host: "127.0.0.1:1", User: "u", BasePath: "/w", IdentityRef: "r"})
	require.NoError(t, err)

	first, second := tr.Approval(), tr.Approval()
	require.NotSame(t, first, second, "reconnect channels are single-reader, so each relay needs its own view")
	require.NoError(t, first.(io.Closer).Close(), "a relay Stop closes its own view")

	again, err := reg.Transport("r")
	require.NoError(t, err)
	require.Same(t, tr, again, "a consumer Stop must not evict or close the shared transport")
	require.Same(t, tr.Runner(), again.Runner())
	require.NoError(t, reg.CloseAll(context.Background()))
}

// gatedFactory blocks Build for the remote named slow until release is closed.
type gatedFactory struct {
	fakeFactory
	slow    string
	entered chan struct{}
	release chan struct{}
}

func (f *gatedFactory) Build(rc *config.RemoteConfig) (Transport, error) {
	if rc.Name == f.slow {
		f.entered <- struct{}{}
		<-f.release
	}
	return f.fakeFactory.Build(rc)
}

func TestRegistry_should_NotStallOtherRemotes_When_OneBuildIsSlow(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithClock(&fakeClock{}))
	f := &gatedFactory{slow: "slow", entered: make(chan struct{}, 1), release: make(chan struct{})}
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	slowDone := make(chan error, 1)
	go func() { _, err := reg.TransportFor(rc("slow", "h1")); slowDone <- err }()
	recv(t, f.entered)

	fast := make(chan error, 1)
	go func() { _, err := reg.TransportFor(rc("fast", "h1")); fast <- err }()

	require.NoError(t, recv(t, fast), "a second remote must not wait on the slow build")
	close(f.release)
	require.NoError(t, recv(t, slowDone))
}

func TestRegistry_should_CloseTheLosingTransport_When_TwoBuildsRaceForOneRemote(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithClock(&fakeClock{}))
	f := &gatedFactory{slow: "r", entered: make(chan struct{}, 2), release: make(chan struct{})}
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	type result struct {
		tr  Transport
		err error
	}
	res := make(chan result, 2)
	for range 2 {
		go func() { tr, err := reg.TransportFor(rc("r", "h1")); res <- result{tr, err} }()
	}
	recv(t, f.entered)
	recv(t, f.entered)
	close(f.release)

	a, b := recv(t, res), recv(t, res)

	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Same(t, a.tr, b.tr)
	built := f.transports()
	require.Len(t, built, 2)
	closed := 0
	for _, ft := range built {
		if ft.isClosed() {
			closed++
		}
	}
	require.Equal(t, 1, closed, "exactly the losing build is closed")
}

func TestRegistry_should_KeepLiveTransport_When_DraftConfigSharesSavedName(t *testing.T) {
	t.Parallel()
	saved := rc("r", "h1")
	reg, f, _ := newFakeRegistry(t, WithLookup(func(name string) (config.RemoteConfig, bool) { return *saved, name == "r" }))
	live, err := reg.Transport("r")
	require.NoError(t, err)

	draft, err := reg.TransportFor(rc("r", "attacker-host"))
	require.NoError(t, err)

	require.NotSame(t, live, draft)
	require.False(t, f.transports()[0].isClosed())
	require.False(t, f.transports()[0].drained.Load(), "the saved remote's transport must not be drained")
	again, err := reg.Transport("r")
	require.NoError(t, err)
	require.Same(t, live, again)
}

// stepFactory blocks the first len(gates) Builds, in order, until the matching gate closes.
type stepFactory struct {
	fakeFactory
	entered chan struct{}
	gates   []chan struct{}
	next    atomic.Int32
}

func newStepFactory(blocked int) *stepFactory {
	f := &stepFactory{entered: make(chan struct{}, blocked+1)}
	for range blocked {
		f.gates = append(f.gates, make(chan struct{}))
	}
	return f
}

func (f *stepFactory) Build(rc *config.RemoteConfig) (Transport, error) {
	if i := int(f.next.Add(1)) - 1; i < len(f.gates) {
		f.entered <- struct{}{}
		<-f.gates[i]
	}
	return f.fakeFactory.Build(rc)
}

func TestRegistry_should_RebuildOnce_When_EvictedDuringBuild(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithClock(&fakeClock{}))
	f := newStepFactory(1)
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	type result struct {
		tr  Transport
		err error
	}
	done := make(chan result, 1)
	go func() { tr, err := reg.TransportFor(rc("r", "h1")); done <- result{tr, err} }()
	recv(t, f.entered)

	reg.Evict("r")
	close(f.gates[0])

	got := recv(t, done)
	require.NoError(t, got.err, "an Evict racing the build is retried, not surfaced")
	built := f.transports()
	require.Len(t, built, 2)
	requireClosed(t, built[0])
	require.False(t, built[1].isClosed())
	again, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	require.Same(t, got.tr, again, "the rebuilt transport is the cached one")
}

func TestRegistry_should_DropStaleBuild_When_EvictedDuringBothBuilds(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithClock(&fakeClock{}))
	f := newStepFactory(2)
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	done := make(chan error, 1)
	go func() { _, err := reg.TransportFor(rc("r", "h1")); done <- err }()
	for i := range 2 {
		recv(t, f.entered)
		reg.Evict("r")
		close(f.gates[i])
	}

	require.ErrorIs(t, recv(t, done), ErrEvictedDuringBuild)
	built := f.transports()
	require.Len(t, built, 2)
	requireClosed(t, built[0])
	requireClosed(t, built[1])
	reg.mu.Lock()
	defer reg.mu.Unlock()
	require.Empty(t, reg.cache, "a build that raced an Evict must not be cached")
}

func TestRegistry_should_NotRetainEvictState_When_NoBuildIsInFlight(t *testing.T) {
	t.Parallel()
	reg, _, _ := newFakeRegistry(t)
	reg.Evict("never-built")
	_, err := reg.TransportFor(rc("r", "h1"))
	require.NoError(t, err)
	reg.Evict("r")

	reg.mu.Lock()
	defer reg.mu.Unlock()
	require.Empty(t, reg.evictGen, "evict generations are kept only while a build for the name is in flight")
}

func TestRegistry_should_DrainLiveStreamsWithShortDeadline_When_KindFlagTurnsOff(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var on atomic.Bool
		on.Store(true)
		clock := &fakeClock{}
		reg := NewRegistry(WithClock(clock), WithFlagEnabled(func(string) bool { return on.Load() }))
		f := &fakeFactory{}
		require.NoError(t, reg.Register(remotespec.KindStdio, f))
		stdio := &config.RemoteConfig{Name: "r", Kind: "stdio", Command: []string{"/bin/w"}}
		tr, err := reg.TransportFor(stdio)
		require.NoError(t, err)
		ft := f.transports()[0]
		_, stdout, _, err := tr.Runner().Start(context.Background(), "", "tmux")
		require.NoError(t, err)

		on.Store(false)
		_, err = reg.TransportFor(stdio)
		require.ErrorIs(t, err, ErrKindDisabled)
		synctest.Wait()
		require.Equal(t, 1, clock.waiting(), "the drain deadline timer is armed")
		require.False(t, ft.isClosed(), "a live stream is given the short grace first")

		clock.Advance(DefaultCloseAllTimeout)
		readErr := make(chan error, 1)
		go func() { _, e := stdout.Read(make([]byte, 1)); readErr <- e }()
		synctest.Wait()
		require.Error(t, <-readErr, "the stream is force-closed at the short deadline")
		require.True(t, ft.isClosed())
	})
}
