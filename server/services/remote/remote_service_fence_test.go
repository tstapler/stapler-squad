package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

var commandBearingKinds = []remotespec.RemoteKind{remotespec.KindStdio, remotespec.KindCommand, remotespec.KindSSHConfig}

// ctxThroughAuth returns the context middleware.Auth hands a handler for path and bearer token.
func ctxThroughAuth(t *testing.T, path, token string) context.Context {
	t.Helper()
	var got context.Context
	h := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Context() })
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	middleware.Auth(stubValidator{})(h).ServeHTTP(httptest.NewRecorder(), req)
	require.NotNil(t, got, "Auth did not reach the handler for %s", path)
	return got
}

func authedCtx(t *testing.T) context.Context { return ctxThroughAuth(t, fencePath, fenceToken) }

// anonymousCtx is what the default config (no require_local_auth) hands a handler: no credential recorded.
func anonymousCtx(t *testing.T) context.Context { return ctxThroughAuth(t, fenceExempt, "") }

// kindsRegistry registers a fake Factory for every kind, so no real command factory is involved.
func kindsRegistry(t *testing.T, flagOn bool) (*remoteregistry.Registry, *stubFactory) {
	t.Helper()
	f := &stubFactory{}
	reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return flagOn }))
	for _, k := range remotespec.Kinds() {
		require.NoError(t, reg.Register(k, f))
	}
	return reg, f
}

func newKindsService(t *testing.T, cfg *config.Config, flagOn bool, opts ...ServiceOption) *RemoteService {
	t.Helper()
	reg, _ := kindsRegistry(t, flagOn)
	return NewRemoteService(nil, nil, func() *config.Config { return cfg }, append([]ServiceOption{WithRegistry(reg)}, opts...)...)
}

// savedOfKind returns a valid saved remote of kind named "r-<kind>".
func savedOfKind(kind remotespec.RemoteKind) config.RemoteConfig {
	rc := config.RemoteConfig{Name: "r-" + string(kind), Kind: string(kind), BasePath: "/home/u/code"}
	switch kind {
	case remotespec.KindSSHConfig:
		rc.Alias = "dev-1"
	case remotespec.KindStdio:
		rc.Command, rc.Target = []string{"/opt/wrap", "ssh", "--stdio", "{target}"}, "dev-1"
	case remotespec.KindCommand:
		rc.Command, rc.Target = []string{"/opt/wrap", "ssh", "{target}", "--"}, "dev-1"
	default:
		rc.Host, rc.User, rc.IdentityRef = "h", "u", rc.Name
	}
	return rc
}

func createRequestFor(rc config.RemoteConfig, ack bool) *sessionv1.CreateRemoteRequest {
	return &sessionv1.CreateRemoteRequest{
		Name: rc.Name + "-new", Kind: rc.Kind, BasePath: rc.BasePath, Command: rc.Command, Target: rc.Target,
		Alias: rc.Alias, EnvPassthrough: rc.EnvPassthrough, AcknowledgeTrust: ack,
	}
}

func updateRequestFor(rc config.RemoteConfig, ack bool) *sessionv1.UpdateRemoteRequest {
	return &sessionv1.UpdateRemoteRequest{
		Name: rc.Name, Kind: rc.Kind, BasePath: rc.BasePath, Command: rc.Command, Target: rc.Target,
		Alias: rc.Alias, EnvPassthrough: rc.EnvPassthrough, AcknowledgeTrust: ack,
	}
}

func TestCreateUpdateTestTrust_should_ReturnUnauthenticated_When_DefaultConfigAndNoCredential(t *testing.T) {
	t.Parallel()
	for _, kind := range commandBearingKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			saved := savedOfKind(kind)
			cfg := &config.Config{Remotes: []config.RemoteConfig{saved}}
			svc := newKindsService(t, cfg, true)
			ctx := anonymousCtx(t)

			// acknowledge_trust=true is never authorization.
			_, err := svc.CreateRemote(ctx, connect.NewRequest(createRequestFor(saved, true)))
			assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "CreateRemote")
			_, err = svc.UpdateRemote(ctx, connect.NewRequest(updateRequestFor(saved, true)))
			assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "UpdateRemote")
			_, err = svc.TestRemoteConnection(ctx, connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: saved.Name}))
			assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "TestRemoteConnection")
			_, err = svc.TrustRemoteHostKey(ctx, connect.NewRequest(&sessionv1.TrustRemoteHostKeyRequest{RemoteName: saved.Name, Fingerprint: "SHA256:x"}))
			assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "TrustRemoteHostKey")
			assert.Len(t, cfg.Remotes, 1, "nothing was stored")
		})
	}
}

func TestCreateRemote_should_ReturnUnauthenticatedBeforeFlagCheck_When_FlagOffAndNoCredential(t *testing.T) {
	t.Parallel()
	svc := newKindsService(t, &config.Config{}, false)
	_, err := svc.CreateRemote(anonymousCtx(t), connect.NewRequest(createRequestFor(savedOfKind(remotespec.KindCommand), true)))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestCreateRemote_should_ReturnFailedPreconditionNamingFlag_When_AuthenticatedAndFlagOff(t *testing.T) {
	t.Parallel()
	for kind, flag := range map[remotespec.RemoteKind]string{remotespec.KindCommand: "ssh_command_remotes", remotespec.KindSSHConfig: "ssh_config_remotes"} {
		cfg := &config.Config{}
		svc := newKindsService(t, cfg, false)
		_, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(savedOfKind(kind), true)))
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), string(kind))
		assert.Contains(t, err.Error(), flag)
		assert.Empty(t, cfg.Remotes)
	}
}

func TestCreateRemote_should_ReturnInvalidArgument_When_KindUnknownOrFieldNotUsedByKind(t *testing.T) {
	t.Parallel()
	svc := newKindsService(t, &config.Config{}, true)
	bad := createRequestFor(savedOfKind(remotespec.KindCommand), true)
	bad.Kind = "telnet"
	_, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(bad))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	withHost := createRequestFor(savedOfKind(remotespec.KindCommand), true)
	withHost.Host = "x"
	_, err = svc.CreateRemote(authedCtx(t), connect.NewRequest(withHost))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "host is not used by kind command")
}

func TestCreateUpdateRemote_should_ReturnInvalidArgument_When_AcknowledgeTrustFalseForStdioCommandOrSshconfig(t *testing.T) {
	t.Parallel()
	for _, kind := range commandBearingKinds {
		saved := savedOfKind(kind)
		svc := newKindsService(t, &config.Config{Remotes: []config.RemoteConfig{saved}}, true)

		_, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(saved, false)))
		require.Error(t, err, string(kind))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "create "+string(kind))
		assert.Contains(t, err.Error(), "acknowledge_trust")

		_, err = svc.UpdateRemote(authedCtx(t), connect.NewRequest(updateRequestFor(saved, false)))
		require.Error(t, err, string(kind))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "update "+string(kind))
	}
}

func TestUpdateRemote_should_ReturnInvalidArgumentAndLeaveRemoteUnchanged_When_KindChanged(t *testing.T) {
	t.Parallel()
	saved := savedOfKind(remotespec.KindCommand)
	for _, newKind := range []string{"ssh", "", "stdio", "sshconfig"} {
		cfg := &config.Config{Remotes: []config.RemoteConfig{saved}}
		svc := newKindsService(t, cfg, true)
		req := updateRequestFor(saved, true)
		req.Kind = newKind

		_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(req))
		require.Error(t, err, newKind)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), newKind)
		assert.Contains(t, err.Error(), "kind cannot be changed; delete the remote and add it again")
		assert.Equal(t, saved, cfg.Remotes[0], "saved remote unchanged")

		// The fence runs first: an unauthenticated caller is told Unauthenticated, not about the kind.
		_, err = svc.UpdateRemote(anonymousCtx(t), connect.NewRequest(req))
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), newKind)
	}
}

func TestUpdateRemote_should_ReturnNotFound_When_RemoteMissingAndCallerAuthenticated(t *testing.T) {
	t.Parallel()
	svc := newKindsService(t, &config.Config{}, true)
	_, err := svc.UpdateRemote(authedCtx(t), connect.NewRequest(&sessionv1.UpdateRemoteRequest{Name: "nope", Kind: "command", AcknowledgeTrust: true}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestListRemotes_should_RedactCommandAndSetCommandRedacted_When_CallerUnauthenticated(t *testing.T) {
	t.Parallel()
	cmd := savedOfKind(remotespec.KindCommand)
	cmd.EnvPassthrough = []string{"AWS_PROFILE"}
	cfg := &config.Config{Remotes: []config.RemoteConfig{cmd, savedOfKind(remotespec.KindSSH)}}
	// The flag is off: a saved remote of a disabled kind is still listed.
	svc := newKindsService(t, cfg, false)

	anon, err := svc.ListRemotes(anonymousCtx(t), connect.NewRequest(&sessionv1.ListRemotesRequest{}))
	require.NoError(t, err)
	require.Len(t, anon.Msg.Remotes, 2)
	got := anon.Msg.Remotes[0]
	assert.Equal(t, "command", got.Kind)
	assert.Empty(t, got.Command)
	assert.Empty(t, got.ResolvedBinary)
	assert.Empty(t, got.EnvPassthrough)
	assert.True(t, got.CommandRedacted)
	assert.False(t, anon.Msg.Remotes[1].CommandRedacted, "an ssh remote has nothing to redact")

	authed, err := svc.ListRemotes(authedCtx(t), connect.NewRequest(&sessionv1.ListRemotesRequest{}))
	require.NoError(t, err)
	got = authed.Msg.Remotes[0]
	assert.Equal(t, "command", got.Kind)
	assert.Equal(t, cmd.Command, got.Command)
	assert.Equal(t, "/opt/wrap", got.ResolvedBinary)
	assert.Equal(t, []string{"AWS_PROFILE"}, got.EnvPassthrough)
	assert.False(t, got.CommandRedacted)
	require.NotNil(t, got.Capabilities)
	assert.True(t, got.Capabilities.CommandBearing)
	assert.False(t, got.Capabilities.RequiresHostKeyTrust)
}

func TestTestRemoteConnection_should_ReturnResourceExhausted_When_SecondProbeInsideCooldown(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000_000, 0)
	probes := 0
	probe := func(context.Context, *config.RemoteConfig) (*sessionv1.TestRemoteConnectionResponse, error) {
		probes++
		return &sessionv1.TestRemoteConnectionResponse{Success: true}, nil
	}
	a, b := savedOfKind(remotespec.KindCommand), savedOfKind(remotespec.KindStdio)
	cfg := &config.Config{Remotes: []config.RemoteConfig{a, b}}
	svc := newKindsService(t, cfg, true, WithSavedProbe(probe), WithProbeCooldown(10*time.Second, func() time.Time { return now }))
	test := func(name string) error {
		_, err := svc.TestRemoteConnection(authedCtx(t), connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: name}))
		return err
	}

	require.NoError(t, test(a.Name))
	now = now.Add(9 * time.Second)
	assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(test(a.Name)))
	assert.NoError(t, test(b.Name), "another remote has its own cooldown")
	now = now.Add(time.Second)
	assert.NoError(t, test(a.Name), "cooldown elapsed")
	assert.Equal(t, 3, probes, "the refused call spawned nothing")
}

func TestTestRemoteConnection_should_NotStartCooldown_When_CallerUnauthenticated(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000_000, 0)
	saved := savedOfKind(remotespec.KindCommand)
	probe := func(context.Context, *config.RemoteConfig) (*sessionv1.TestRemoteConnectionResponse, error) {
		return &sessionv1.TestRemoteConnectionResponse{Success: true}, nil
	}
	svc := newKindsService(t, &config.Config{Remotes: []config.RemoteConfig{saved}}, true, WithSavedProbe(probe), WithProbeCooldown(10*time.Second, func() time.Time { return now }))
	req := &sessionv1.TestRemoteConnectionRequest{RemoteName: saved.Name}
	_, err := svc.TestRemoteConnection(anonymousCtx(t), connect.NewRequest(req))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = svc.TestRemoteConnection(authedCtx(t), connect.NewRequest(req))
	assert.NoError(t, err)
}

func TestTestRemoteConnection_should_ReturnUnimplemented_When_NoProbeIsInstalledForSavedCommandRemote(t *testing.T) {
	t.Parallel()
	saved := savedOfKind(remotespec.KindCommand)
	svc := newKindsService(t, &config.Config{Remotes: []config.RemoteConfig{saved}}, true)
	_, err := svc.TestRemoteConnection(authedCtx(t), connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: saved.Name}))
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err), "never falls through to a direct ssh dial of an empty host")
}
