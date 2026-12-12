package remote

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// presentingTransport is a stdio transport double: it presents a fixed host key and probes by
// asking the known-hosts store, as the real transport does.
type presentingTransport struct {
	stubTransport
	key     ssh.PublicKey
	known   *sshremote.KnownHostsStore
	starts  int
	failure *remotespec.ProbeStep
}

func (p *presentingTransport) PresentHostKey(context.Context) (ssh.PublicKey, error) {
	p.starts++
	return p.key, nil
}

func (p *presentingTransport) Probe(_ context.Context, _ string) (remotespec.ProbeReport, error) {
	p.starts++
	trusted, _ := p.known.IsHostTrusted(dev1Identity)
	switch {
	case p.failure != nil:
		return remotespec.ProbeReport{Steps: []remotespec.ProbeStep{*p.failure}, StderrTail: "wrapper: workspace not running\n"}, nil
	case !trusted:
		return remotespec.ProbeReport{
			Steps:              []remotespec.ProbeStep{{ID: remotespec.StepHostKey, Outcome: remotespec.OutcomeFail, Cause: "not trusted"}},
			HostKeyFingerprint: sshremote.HostKeyFingerprint(p.key),
		}, nil
	}
	return remotespec.ProbeReport{Steps: []remotespec.ProbeStep{{ID: remotespec.StepHostKey, Outcome: remotespec.OutcomePass}}}, nil
}

type presentingFactory struct{ tr *presentingTransport }

func (*presentingFactory) Validate(*config.RemoteConfig) error { return nil }
func (f *presentingFactory) Build(*config.RemoteConfig) (remoteregistry.Transport, error) {
	f.tr.closed = make(chan struct{})
	return f.tr, nil
}

type stdioRPCFixture struct {
	svc   *RemoteService
	tr    *presentingTransport
	known *sshremote.KnownHostsStore
}

func newStdioRPCFixture(t *testing.T, kinds ...remotespec.RemoteKind) *stdioRPCFixture {
	t.Helper()
	known, err := sshremote.NewKnownHostsStore(sshremote.WithKnownHostsPath(filepath.Join(t.TempDir(), "known_hosts")))
	require.NoError(t, err)
	tr := &presentingTransport{key: newHostKey(t), known: known}
	reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return true }))
	for _, k := range kinds {
		require.NoError(t, reg.Register(k, &presentingFactory{tr: tr}))
	}
	rc := stdioRemote()
	cfg := &config.Config{Remotes: []config.RemoteConfig{rc}}
	svc := NewRemoteService(known, nil, func() *config.Config { return cfg }, WithRegistry(reg),
		WithProbeCooldown(0, time.Now))
	return &stdioRPCFixture{svc: svc, tr: tr, known: known}
}

func (f *stdioRPCFixture) test(t *testing.T, ctx context.Context) *sessionv1.TestRemoteConnectionResponse {
	t.Helper()
	resp, err := f.svc.TestRemoteConnection(ctx, connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: "dev-1"}))
	require.NoError(t, err)
	return resp.Msg
}

func (f *stdioRPCFixture) trust(ctx context.Context, fingerprint string) (*sessionv1.TrustRemoteHostKeyResponse, error) {
	resp, err := f.svc.TrustRemoteHostKey(ctx, connect.NewRequest(&sessionv1.TrustRemoteHostKeyRequest{RemoteName: "dev-1", Fingerprint: fingerprint}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func TestStdioRemote_should_TestTrustAndTestAgain_When_SavedWithoutPreSaveGate(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t, remotespec.KindStdio)
	ctx := authedCtx(t)
	fingerprint := sshremote.HostKeyFingerprint(f.tr.key)

	first := f.test(t, ctx)
	assert.True(t, first.HostKeyUnknown)
	assert.Equal(t, fingerprint, first.Fingerprint)
	assert.False(t, first.Success)

	wrong, err := f.trust(ctx, "SHA256:not-the-key")
	require.NoError(t, err)
	assert.Contains(t, wrong.ErrorMessage, "fingerprint mismatch")
	trusted, _ := f.known.IsHostTrusted(dev1Identity)
	assert.False(t, trusted, "a mismatched fingerprint writes nothing")

	done, err := f.trust(ctx, fingerprint)
	require.NoError(t, err)
	assert.True(t, done.Success)
	trusted, _ = f.known.IsHostTrusted(dev1Identity)
	assert.True(t, trusted, "the entry is keyed on the stdio identity, not a host")

	second := f.test(t, ctx)
	assert.True(t, second.Success)
	require.Len(t, second.Report.GetSteps(), 1)
	assert.Equal(t, "host_key", second.Report.Steps[0].Id)
	assert.Equal(t, "pass", second.Report.Steps[0].Outcome)
	assert.NotEmpty(t, first.Report.GetSteps(), "a not-yet-trusted probe still reports its steps")
}

// Trust starts the wrapper to read its key, so a second Trust inside the cooldown must be refused
// without spawning, while Test connection (its own bucket) stays available for the UI's
// test-then-trust flow.
func TestStdioRemote_should_RefuseSecondTrustInsideCooldown_When_RemoteIsSaved(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t, remotespec.KindStdio)
	now := time.Unix(1_000_000, 0)
	WithProbeCooldown(10*time.Second, func() time.Time { return now })(f.svc)
	ctx := authedCtx(t)
	fingerprint := sshremote.HostKeyFingerprint(f.tr.key)

	_ = f.test(t, ctx)
	_, err := f.trust(ctx, "SHA256:wrong")
	require.NoError(t, err)
	startsAfterFirst := f.tr.starts

	_, err = f.trust(ctx, fingerprint)
	assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err), "second trust inside the window")
	assert.Equal(t, startsAfterFirst, f.tr.starts, "the refused call spawned nothing")

	now = now.Add(10 * time.Second)
	done, err := f.trust(ctx, fingerprint)
	require.NoError(t, err)
	assert.True(t, done.Success, "trust works again once the cooldown elapsed")
}

// The form tests, shows the fingerprint, trusts, then tests again straight away to confirm. That
// second test checks the state trust just changed, so the first test must not put it in cooldown.
func TestStdioRemote_should_AllowTestRightAfterATrust_When_TheFirstTestJustRan(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t, remotespec.KindStdio)
	now := time.Unix(1_000_000, 0)
	WithProbeCooldown(10*time.Second, func() time.Time { return now })(f.svc)
	ctx := authedCtx(t)

	first := f.test(t, ctx)
	require.True(t, first.HostKeyUnknown, "the first test presents the key")
	trusted, err := f.trust(ctx, sshremote.HostKeyFingerprint(f.tr.key))
	require.NoError(t, err)
	require.True(t, trusted.Success)

	after := f.test(t, ctx)
	assert.NotContains(t, after.ErrorMessage, "a moment ago", "a test right after trust must run, not be refused")
}

func TestStdioRemote_should_KeepStderrOnlyInStructuredReport_When_ProbeFails(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t, remotespec.KindStdio)
	f.tr.failure = &remotespec.ProbeStep{ID: remotespec.StepSSHBanner, Outcome: remotespec.OutcomeFail, Cause: "wrapper exited before writing an SSH banner"}

	got := f.test(t, authedCtx(t))

	assert.False(t, got.Success)
	assert.False(t, got.HostKeyUnknown)
	assert.Contains(t, got.ErrorMessage, "ssh_banner: wrapper exited before writing an SSH banner")
	assert.NotContains(t, got.ErrorMessage, "workspace not running", "stderr stays in the structured report")
	require.NotNil(t, got.Report)
	assert.Contains(t, got.Report.StderrTail, "workspace not running")
}

func TestStdioRemote_should_RefuseTrustWithoutAuthAndStartNothing_When_CallerUnauthenticated(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t, remotespec.KindStdio)

	_, err := f.trust(anonymousCtx(t), sshremote.HostKeyFingerprint(f.tr.key))

	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	assert.Zero(t, f.tr.starts, "the fence runs before any wrapper is spawned")
}

func TestStdioRemote_should_ReportUnavailable_When_KindHasNoFactory(t *testing.T) {
	t.Parallel()
	f := newStdioRPCFixture(t) // no kind registered

	_, err := f.svc.TestRemoteConnection(authedCtx(t), connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: "dev-1"}))
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	_, err = f.trust(authedCtx(t), "SHA256:x")
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}

func TestReportToResponse_should_MapReportShapes(t *testing.T) {
	t.Parallel()
	pass := remotespec.ProbeStep{ID: remotespec.StepHostKey, Outcome: remotespec.OutcomePass}
	warn := remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomeWarn, Cause: "x"}
	fail := remotespec.ProbeStep{ID: remotespec.StepTmuxGit, Outcome: remotespec.OutcomeFail, Cause: "not found on the remote: tmux"}

	assert.True(t, reportToResponse(remotespec.ProbeReport{Steps: []remotespec.ProbeStep{pass, warn}}).Success, "warnings do not fail a probe")
	got := reportToResponse(remotespec.ProbeReport{Steps: []remotespec.ProbeStep{pass, fail}})
	assert.False(t, got.Success)
	assert.Equal(t, "tmux_git: not found on the remote: tmux", got.ErrorMessage)
	require.Len(t, got.Report.Steps, 2)
	assert.Equal(t, "fail", got.Report.Steps[1].Outcome)
	unknown := reportToResponse(remotespec.ProbeReport{Steps: []remotespec.ProbeStep{fail}, HostKeyFingerprint: "SHA256:abc"})
	assert.True(t, unknown.HostKeyUnknown)
	assert.Equal(t, "SHA256:abc", unknown.Fingerprint)
}

func TestMapTransportError_should_BeRetryable_When_RemoteEvictedDuringBuild(t *testing.T) {
	t.Parallel()
	rc := &config.RemoteConfig{Name: "dev-1"}

	err := mapTransportError(rc, fmt.Errorf("%w: %q", remoteregistry.ErrEvictedDuringBuild, rc.Name))

	assert.Equal(t, connect.CodeAborted, connect.CodeOf(err))
}
