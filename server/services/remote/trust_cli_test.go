package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/tmux"
)

func newHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	k, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	return k
}

// memKnownHosts is an in-memory HostKeyTruster so these tests need no state directory.
type memKnownHosts struct {
	mu       sync.Mutex
	entries  map[string]ssh.PublicKey
	bindings map[string]string
	writes   int
}

func newMemKnownHosts() *memKnownHosts {
	return &memKnownHosts{entries: map[string]ssh.PublicKey{}, bindings: map[string]string{}}
}

func (m *memKnownHosts) IsHostTrusted(host string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.entries[host]
	return ok, nil
}

func (m *memKnownHosts) TrustBound(host string, key ssh.PublicKey, binding string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[host] = key
	m.bindings[host] = binding
	m.writes++
	return nil
}

func (m *memKnownHosts) EnforceBinding(host, binding string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.entries[host]; !ok {
		return false, nil
	}
	if m.bindings[host] != binding {
		delete(m.entries, host)
		delete(m.bindings, host)
		return false, nil
	}
	return true, nil
}

func (m *memKnownHosts) keyFor(host string) ssh.PublicKey {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[host]
}

// wrapperTransport is a counting helper wrapper: every PresentHostKey is one wrapper start.
type wrapperTransport struct {
	key    ssh.PublicKey
	starts *atomic.Int32
	runner tmux.CommandRunner
}

func (*wrapperTransport) Pty() tmux.RemotePtyFactory            { return nil }
func (*wrapperTransport) Approval() sshremote.UnixDialer        { return nil }
func (*wrapperTransport) Liveness() sshremote.LivenessTransport { return nil }
func (*wrapperTransport) Dial(context.Context) error            { return nil }
func (*wrapperTransport) Drain()                                {}
func (*wrapperTransport) Close() error                          { return nil }
func (t *wrapperTransport) Runner() tmux.CommandRunner          { return t.runner }
func (t *wrapperTransport) PresentHostKey(context.Context) (ssh.PublicKey, error) {
	t.starts.Add(1)
	return t.key, nil
}

type wrapperFactory struct {
	key    ssh.PublicKey
	starts atomic.Int32
}

func (*wrapperFactory) Validate(*config.RemoteConfig) error { return nil }
func (f *wrapperFactory) Build(*config.RemoteConfig) (remoteregistry.Transport, error) {
	return &wrapperTransport{key: f.key, starts: &f.starts}, nil
}

// trustFixture registers one wrapper factory under every command-bearing or trust-requiring kind.
type trustFixture struct {
	deps    TrustDeps
	factory *wrapperFactory
	hosts   *memKnownHosts
	asked   []PresentedKey
}

func newTrustFixture(t *testing.T, flagOn bool, remotes ...config.RemoteConfig) *trustFixture {
	t.Helper()
	f := &trustFixture{factory: &wrapperFactory{key: newHostKey(t)}, hosts: newMemKnownHosts()}
	reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return flagOn }))
	for _, k := range remotespec.Kinds() {
		require.NoError(t, reg.Register(k, f.factory))
	}
	byName := map[string]config.RemoteConfig{}
	for _, rc := range remotes {
		byName[rc.Name] = rc
	}
	f.deps = TrustDeps{
		Registry:   reg,
		Lookup:     func(n string) (config.RemoteConfig, bool) { rc, ok := byName[n]; return rc, ok },
		KnownHosts: f.hosts,
	}
	return f
}

func (f *trustFixture) answer(yes bool, err error) {
	f.deps.Confirm = func(p PresentedKey) (bool, error) { f.asked = append(f.asked, p); return yes, err }
}

func (f *trustFixture) fingerprint() string { return sshremote.HostKeyFingerprint(f.factory.key) }

const dev1Identity = "[stdio.dev-1.invalid]:22"

func stdioRemote() config.RemoteConfig {
	rc := savedOfKind(remotespec.KindStdio)
	rc.Name = "dev-1"
	return rc
}

func TestTrustSavedRemote_should_WriteEntryOnlyAfterYes_When_OperatorConfirms(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	f.answer(true, nil)

	res, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})

	require.NoError(t, err)
	assert.Equal(t, dev1Identity, res.Identity)
	assert.Equal(t, f.fingerprint(), res.Fingerprint)
	assert.False(t, res.Replacing)
	require.Len(t, f.asked, 1, "asked exactly once, with the identity and fingerprint")
	assert.Equal(t, dev1Identity, f.asked[0].Identity)
	assert.Equal(t, f.factory.key.Marshal(), f.hosts.keyFor(dev1Identity).Marshal())
	assert.EqualValues(t, 1, f.factory.starts.Load())
}

func TestTrustSavedRemote_should_WriteNothing_When_OperatorDeclinesOrAnswerFails(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		yes bool
		err error
	}{"no": {false, nil}, "eof": {false, io.EOF}}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTrustFixture(t, true, stdioRemote())
			f.answer(c.yes, c.err)

			_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})

			require.ErrorIs(t, err, ErrTrustDeclined)
			assert.Zero(t, f.hosts.writes)
		})
	}
}

func TestTrustSavedRemote_should_WriteNothing_When_NoConfirmerIsConfigured(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())

	_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})

	require.ErrorIs(t, err, ErrTrustDeclined)
	assert.Zero(t, f.hosts.writes)
}

func TestTrustSavedRemote_should_TrustWithoutPrompt_When_PinnedFingerprintMatches(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	f.answer(false, errors.New("must not be asked"))

	_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1", Fingerprint: f.fingerprint()})

	require.NoError(t, err)
	assert.Empty(t, f.asked)
	assert.NotNil(t, f.hosts.keyFor(dev1Identity))
}

func TestTrustSavedRemote_should_ExitWithMismatchAndWriteNothing_When_PinnedFingerprintDiffers(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	f.answer(true, nil)

	_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1", Fingerprint: "SHA256:wrong"})

	require.ErrorIs(t, err, ErrTrustFingerprintMismatch)
	assert.Zero(t, f.hosts.writes)
	assert.Empty(t, f.asked, "a pin never falls back to the prompt")
}

func TestTrustSavedRemote_should_RefuseAndSpawnNothing_When_FlagOffUnknownNameOrKindNeedsNoTrust(t *testing.T) {
	t.Parallel()
	cmdRemote := savedOfKind(remotespec.KindCommand)
	cases := []struct {
		name    string
		flagOn  bool
		remote  string
		wantErr error
	}{
		{"flag off", false, "dev-1", remoteregistry.ErrKindDisabled},
		{"unknown name", true, "nope", ErrTrustUnknownRemote},
		{"kind without RequiresHostKeyTrust", true, cmdRemote.Name, ErrTrustNotRequired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newTrustFixture(t, c.flagOn, stdioRemote(), cmdRemote)
			f.answer(true, nil)

			_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: c.remote})

			require.ErrorIs(t, err, c.wantErr)
			assert.Zero(t, f.factory.starts.Load(), "nothing spawned")
			assert.Zero(t, f.hosts.writes)
			assert.Empty(t, f.asked)
		})
	}
}

func TestTrustSavedRemote_should_ReplaceOldEntryOnlyAfterConfirmation_When_KeyAlreadyTrusted(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	oldKey := newHostKey(t)
	require.NoError(t, f.hosts.TrustBound(dev1Identity, oldKey, "old"))
	f.hosts.writes = 0

	f.answer(false, nil)
	_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})
	require.ErrorIs(t, err, ErrTrustDeclined)
	assert.Equal(t, oldKey.Marshal(), f.hosts.keyFor(dev1Identity).Marshal(), "declined: the old entry stays")
	require.Len(t, f.asked, 1)
	assert.True(t, f.asked[0].Replacing, "the prompt says it replaces a trusted key")

	f.answer(true, nil)
	_, err = TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})
	require.NoError(t, err)
	assert.Equal(t, f.factory.key.Marshal(), f.hosts.keyFor(dev1Identity).Marshal(), "confirmed: replaced")
}

type stepRunner struct{ tmux.CommandRunner }

func TestTrustSavedRemote_should_RunProbeAfterTrustAndReturnReport_When_ProbeConfigured(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	f.answer(true, nil)
	want := remotespec.ProbeReport{Steps: []remotespec.ProbeStep{
		{ID: remotespec.StepTmuxGit, Outcome: remotespec.OutcomeFail, Cause: "not found on the remote: git"},
	}}
	var trustedAtProbe bool
	f.deps.Probe = func(_ context.Context, _ remoteregistry.Transport, rc *config.RemoteConfig) (remotespec.ProbeReport, error) {
		trustedAtProbe, _ = f.hosts.IsHostTrusted(dev1Identity)
		assert.Equal(t, "dev-1", rc.Name)
		return want, nil
	}

	res, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})

	require.NoError(t, err, "a failed step does not undo the trust")
	require.NotNil(t, res.Report)
	assert.True(t, res.Report.Failed())
	assert.True(t, trustedAtProbe, "the probe runs after the entry is written")
}

func TestTrustSavedRemote_should_NotProbe_When_TrustDeclined(t *testing.T) {
	t.Parallel()
	f := newTrustFixture(t, true, stdioRemote())
	f.answer(false, nil)
	f.deps.Probe = func(context.Context, remoteregistry.Transport, *config.RemoteConfig) (remotespec.ProbeReport, error) {
		t.Error("probe must not run when trust was declined")
		return remotespec.ProbeReport{}, nil
	}

	_, err := TrustSavedRemote(context.Background(), f.deps, TrustOptions{Name: "dev-1"})

	require.ErrorIs(t, err, ErrTrustDeclined)
}

func TestSharedStepsProbe_should_PassRunnerAndBasePath_When_Adapting(t *testing.T) {
	t.Parallel()
	runner := stepRunner{}
	var gotBase string
	probe := SharedStepsProbe(func(_ context.Context, r tmux.CommandRunner, base string) (remotespec.ProbeReport, error) {
		gotBase = base
		assert.Equal(t, runner, r)
		return remotespec.ProbeReport{}, nil
	})

	_, err := probe(context.Background(), &wrapperTransport{runner: runner}, &config.RemoteConfig{BasePath: "/home/u/code"})

	require.NoError(t, err)
	assert.Equal(t, "/home/u/code", gotBase)
}

// probingTransport is a wrapper transport that also has the kind's own probe.
type probingTransport struct {
	wrapperTransport
	report remotespec.ProbeReport
}

func (p *probingTransport) Probe(context.Context, string) (remotespec.ProbeReport, error) {
	return p.report, nil
}

func TestPreferTransportProbe_should_UseTransportProbeElseFallback(t *testing.T) {
	t.Parallel()
	fallbackReport := remotespec.ProbeReport{Steps: []remotespec.ProbeStep{{ID: remotespec.StepBasePath, Outcome: remotespec.OutcomePass}}}
	ownReport := remotespec.ProbeReport{Steps: []remotespec.ProbeStep{{ID: remotespec.StepSSHBanner, Outcome: remotespec.OutcomePass}}}
	fallbackCalls := 0
	probe := PreferTransportProbe(func(context.Context, remoteregistry.Transport, *config.RemoteConfig) (remotespec.ProbeReport, error) {
		fallbackCalls++
		return fallbackReport, nil
	})
	rc := stdioRemote()

	got, err := probe(context.Background(), &probingTransport{report: ownReport}, &rc)
	require.NoError(t, err)
	assert.Equal(t, ownReport, got)
	assert.Zero(t, fallbackCalls, "the transport's own probe replaces the shared steps")

	got, err = probe(context.Background(), &wrapperTransport{}, &rc)
	require.NoError(t, err)
	assert.Equal(t, fallbackReport, got)
	assert.Equal(t, 1, fallbackCalls)
}
