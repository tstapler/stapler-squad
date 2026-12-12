package remote

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// liveTransport gives a stub transport a non-nil Liveness view.
type liveTransport struct{ stubTransport }

type idleRunner struct{}

func (idleRunner) Run(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }
func (idleRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("unused")
}
func (idleRunner) IsRemote() bool              { return true }
func (idleRunner) Reconnects() <-chan struct{} { return nil }

func (*liveTransport) Liveness() sshremote.LivenessTransport { return idleRunner{} }

type liveFactory struct{}

func (liveFactory) Validate(*config.RemoteConfig) error { return nil }
func (liveFactory) Build(*config.RemoteConfig) (remoteregistry.Transport, error) {
	return &liveTransport{stubTransport{closed: make(chan struct{})}}, nil
}

func liveRegistry(t *testing.T) *remoteregistry.Registry {
	t.Helper()
	reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return true }))
	for _, k := range remotespec.Kinds() {
		require.NoError(t, reg.Register(k, liveFactory{}))
	}
	return reg
}

func TestBuildRemoteHealthProber_should_ApplyWrapperCostPolicy_When_KindSpawnsProcess(t *testing.T) {
	t.Parallel()
	for _, kind := range []remotespec.RemoteKind{remotespec.KindStdio, remotespec.KindCommand} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			rc := savedOfKind(kind)

			p, err := BuildRemoteHealthProber(liveRegistry(t), &rc, noopPublisher{}, newMemKnownHosts())

			require.NoError(t, err)
			assert.True(t, p.HasCostPolicy())
			assert.GreaterOrEqual(t, p.NextProbeDelay(), time.Minute, "probes are at least 60 s apart")
		})
	}
}

func TestBuildRemoteHealthProber_should_KeepDirectInterval_When_KindDoesNotSpawnProcess(t *testing.T) {
	t.Parallel()
	rc := savedOfKind(remotespec.KindSSH)

	p, err := BuildRemoteHealthProber(liveRegistry(t), &rc, noopPublisher{}, nil)

	require.NoError(t, err)
	assert.False(t, p.HasCostPolicy(), "ssh gets no cost policy")
	assert.False(t, p.GatesOnTrust(), "a kind that needs no pinned key is never gated")
	assert.Equal(t, 15*time.Second, p.NextProbeDelay())
}

func TestBuildRemoteHealthProber_should_GateOnTrust_When_KindRequiresHostKeyTrustAndNotOtherwise(t *testing.T) {
	t.Parallel()
	reg := liveRegistry(t)
	for _, kind := range remotespec.Kinds() {
		caps, _ := remotespec.Capabilities(kind)
		rc := savedOfKind(kind)

		p, err := BuildRemoteHealthProber(reg, &rc, noopPublisher{}, newMemKnownHosts())

		require.NoError(t, err, string(kind))
		assert.Equal(t, caps.RequiresHostKeyTrust, p.GatesOnTrust(), "%s: gate follows the capability row", kind)
	}
}

func TestBuildRemoteHealthProber_should_RefuseProbingUnguarded_When_TrustStoreMissingForTrustKind(t *testing.T) {
	t.Parallel()
	rc := savedOfKind(remotespec.KindStdio)

	_, err := BuildRemoteHealthProber(liveRegistry(t), &rc, noopPublisher{}, nil)

	require.Error(t, err)
}

func TestTrustCheckFor_should_AskForReservedIdentityAndSeeLaterEntries_When_Called(t *testing.T) {
	t.Parallel()
	hosts := newMemKnownHosts()
	check := trustCheckFor(remotespec.KindStdio, "dev-1", func() (string, bool) { return "binding", true }, hosts)

	before, err := check()
	require.NoError(t, err)
	require.NoError(t, hosts.TrustBound("[stdio.dev-1.invalid]:22", newHostKey(t), "binding"))
	after, err := check()

	require.NoError(t, err)
	assert.False(t, before)
	assert.True(t, after, "each call re-asks the store")
}

// createdRemote saves a remote of kind through CreateRemote (so it is on disk, as UpdateRemote
// requires) and trusts a key for its identity. Callers are not parallel: newTestRemoteService
// isolates process-wide state (HOME, keyring).
func createdRemote(t *testing.T, kind remotespec.RemoteKind) (svc *RemoteService, hosts *sshremote.KnownHostsStore, saved config.RemoteConfig, identity string) {
	t.Helper()
	svc, hosts, _ = newTestRemoteService(t, &config.Config{})
	reg, _ := kindsRegistry(t, true)
	svc.registry = reg
	_, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(savedOfKind(kind), true)))
	require.NoError(t, err)
	stored, ok := svc.loadConfig().RemoteByName(savedOfKind(kind).Name + "-new")
	require.True(t, ok)
	identity = remotespec.HostKeyIdentity(kind, stored.Name)
	require.NoError(t, hosts.Trust(identity, newHostKey(t)))
	return svc, hosts, *stored, identity
}

func requireTrusted(t *testing.T, hosts *sshremote.KnownHostsStore, identity string, want bool, msg string) {
	t.Helper()
	trusted, err := hosts.IsHostTrusted(identity)
	require.NoError(t, err)
	assert.Equal(t, want, trusted, msg)
}

func TestUpdateRemote_should_ClearTrustedKey_When_TargetOrCommandChangesOnTrustKind(t *testing.T) {
	edits := map[string]func(*sessionv1.UpdateRemoteRequest){
		"target": func(r *sessionv1.UpdateRemoteRequest) { r.Target = "dev-2" },
		"command": func(r *sessionv1.UpdateRemoteRequest) {
			r.Command = []string{"/opt/wrap2", "ssh", "--stdio", "{target}"}
		},
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			svc, hosts, saved, identity := createdRemote(t, remotespec.KindStdio)
			req := updateRequestFor(saved, true)
			edit(req)

			_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(req))

			require.NoError(t, err)
			requireTrusted(t, hosts, identity, false, "the remote returns to needs-trust, not a key mismatch")
		})
	}
}

func TestUpdateRemote_should_KeepTrustedKey_When_OnlyBasePathChanges(t *testing.T) {
	svc, hosts, saved, identity := createdRemote(t, remotespec.KindStdio)
	req := updateRequestFor(saved, true)
	req.BasePath = "/home/u/other"

	_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(req))

	require.NoError(t, err)
	requireTrusted(t, hosts, identity, true, "an edit that changes nothing executed keeps trust")
}

func TestUpdateRemote_should_NotTouchKnownHosts_When_KindDoesNotRequireTrust(t *testing.T) {
	svc, hosts, saved, identity := createdRemote(t, remotespec.KindCommand)
	req := updateRequestFor(saved, true)
	req.Target = "dev-2"

	_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(req))

	require.NoError(t, err)
	requireTrusted(t, hosts, identity, true, "the clear is keyed on RequiresHostKeyTrust, not on the edit")
}

func TestTrustCheckFor_should_KeepFreshTrust_When_RemoteWasEditedAfterProberBuilt(t *testing.T) {
	t.Parallel()
	hosts := newMemKnownHosts()
	old := savedOfKind(remotespec.KindStdio)
	edited := old
	edited.Command = []string{"/opt/wrap2", "ssh", "--stdio", "{target}"}
	saved := old
	opts := proberOptions{lookup: func(string) (config.RemoteConfig, bool) { return saved, true }}
	check := trustCheckFor(remotespec.KindStdio, old.Name, opts.bindingSource(&old), hosts)

	// The owner edits the command and re-trusts under the new binding; the prober was built for the old one.
	saved = edited
	identity := remotespec.HostKeyIdentity(remotespec.KindStdio, old.Name)
	require.NoError(t, hosts.TrustBound(identity, newHostKey(t), remotespec.IdentityBinding(remotespec.KindStdio, edited.Target, edited.Command)))
	ok, err := check()

	require.NoError(t, err)
	assert.True(t, ok, "the check judges the edited remote's binding")
	trusted, _ := hosts.IsHostTrusted(identity)
	assert.True(t, trusted, "the freshly trusted key survives the prober's tick")
}

func TestTrustCheckFor_should_ReadUntrusted_When_RemoteNoLongerSaved(t *testing.T) {
	t.Parallel()
	hosts := newMemKnownHosts()
	rc := savedOfKind(remotespec.KindStdio)
	opts := proberOptions{lookup: func(string) (config.RemoteConfig, bool) { return config.RemoteConfig{}, false }}

	ok, err := trustCheckFor(remotespec.KindStdio, rc.Name, opts.bindingSource(&rc), hosts)()

	require.NoError(t, err)
	assert.False(t, ok)
}

func TestRemoteService_should_NotifyRemotesChanged_When_CreateUpdateDeleteSucceed(t *testing.T) {
	svc, _, saved, _ := createdRemote(t, remotespec.KindStdio)
	calls := 0
	svc.onRemotesChanged = func() { calls++ }

	_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(updateRequestFor(saved, true)))
	require.NoError(t, err)
	assert.Equal(t, 1, calls, "update")

	_, err = svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(savedOfKind(remotespec.KindCommand), true)))
	require.NoError(t, err)
	assert.Equal(t, 2, calls, "create")

	_, err = svc.DeleteRemote(authedCtx(t), connect.NewRequest(&sessionv1.DeleteRemoteRequest{Name: saved.Name}))
	require.NoError(t, err)
	assert.Equal(t, 3, calls, "delete")

	_, err = svc.UpdateRemote(authedCtx(t), connect.NewRequest(&sessionv1.UpdateRemoteRequest{Name: "missing", Kind: "stdio", AcknowledgeTrust: true}))
	require.Error(t, err)
	assert.Equal(t, 3, calls, "a failed call does not notify")
}
