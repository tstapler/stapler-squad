package remote

import (
	"context"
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

// These tests write config.json through config.UpdateConfig, so they run in an isolated state
// directory and are not parallel.

func TestCreateRemote_should_SaveWithoutPreSaveGate_When_KindHasNoHostToPin(t *testing.T) {
	for _, kind := range []remotespec.RemoteKind{remotespec.KindCommand, remotespec.KindStdio, remotespec.KindSSHConfig} {
		cfg := &config.Config{}
		svc, _, keyStore := newTestRemoteService(t, cfg)
		reg, _ := kindsRegistry(t, true)
		svc.registry = reg
		saved := savedOfKind(kind)

		resp, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(saved, true)))

		require.NoError(t, err, string(kind))
		assert.Equal(t, string(kind), resp.Msg.Remote.Kind)
		assert.Equal(t, saved.Command, resp.Msg.Remote.Command)
		stored, ok := cfg.RemoteByName(saved.Name + "-new")
		require.True(t, ok)
		assert.Equal(t, string(kind), stored.Kind)
		assert.Empty(t, stored.IdentityRef, "kinds without an identity field get none")
		_, _, getErr := keyStore.GetIdentity(authedCtx(t), saved.Name+"-new")
		assert.ErrorIs(t, getErr, sshremote.ErrIdentityNotFound, "no keychain identity is generated for %s", kind)
	}
}

func TestUpdateRemote_should_PersistAndEvictTransport_When_AuthenticatedEditsSavedCommandRemote(t *testing.T) {
	cfg := &config.Config{}
	svc, _, _ := newTestRemoteService(t, cfg)
	reg, f := kindsRegistry(t, true)
	svc.registry = reg
	ctx := authedCtx(t)
	saved := savedOfKind(remotespec.KindCommand)
	saved.Name += "-new"
	_, err := svc.CreateRemote(ctx, connect.NewRequest(createRequestFor(savedOfKind(remotespec.KindCommand), true)))
	require.NoError(t, err)
	stored, _ := cfg.RemoteByName(saved.Name)
	_, err = reg.TransportFor(stored)
	require.NoError(t, err)
	require.Len(t, f.built, 1)

	req := updateRequestFor(saved, true)
	req.Command = []string{"/opt/wrap2", "ssh", "{target}", "--"}
	req.EnvPassthrough = []string{"AWS_PROFILE"}
	resp, err := svc.UpdateRemote(ctx, connect.NewRequest(req))

	require.NoError(t, err)
	assert.Equal(t, req.Command, resp.Msg.Remote.Command)
	onDisk := config.LoadConfig()
	got, ok := onDisk.RemoteByName(saved.Name)
	require.True(t, ok)
	assert.Equal(t, req.Command, got.Command)
	assert.Equal(t, "command", got.Kind, "kind is preserved")
	select {
	case <-f.built[0].closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the old transport was not evicted and closed after UpdateRemote")
	}
}

func TestUpdateRemote_should_ReturnInvalidArgument_When_EditViolatesKindFields(t *testing.T) {
	cfg := &config.Config{}
	svc, _, _ := newTestRemoteService(t, cfg)
	reg, _ := kindsRegistry(t, true)
	svc.registry = reg
	ctx := authedCtx(t)
	_, err := svc.CreateRemote(ctx, connect.NewRequest(createRequestFor(savedOfKind(remotespec.KindCommand), true)))
	require.NoError(t, err)
	saved := savedOfKind(remotespec.KindCommand)
	saved.Name += "-new"

	req := updateRequestFor(saved, true)
	req.Host = "x"
	_, err = svc.UpdateRemote(ctx, connect.NewRequest(req))

	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "host is not used by kind command")
}

func TestCapabilitiesToProto_should_MirrorTableRowFieldForField_When_EveryKind(t *testing.T) {
	t.Parallel()
	for _, kind := range remotespec.Kinds() {
		row, _ := remotespec.Capabilities(kind)
		got := capabilitiesToProto(kind)
		require.NotNil(t, got)
		assert.Equal(t, row.RequiresHostKeyTrust, got.RequiresHostKeyTrust, string(kind))
		assert.Equal(t, row.CommandBearing, got.CommandBearing, string(kind))
		assert.Equal(t, row.SpawnsProcess == remotespec.SpawnAlways, got.SpawnsProcess, string(kind))
		assert.Equal(t, row.SupportsDraftTest, got.SupportsDraftTest, string(kind))
		assert.Equal(t, row.FlagName, got.FlagName, string(kind))
		assert.Equal(t, row.PathConditional, got.PathConditional, string(kind))
		var want []string
		for _, f := range row.AllowedFields {
			want = append(want, string(f))
		}
		assert.Equal(t, want, got.AllowedFields, string(kind))
	}
	assert.Nil(t, capabilitiesToProto("telnet"))
}

func TestRemoteConfigToProto_should_CopyFieldsAndSplitPort_When_RedactOffAndOn(t *testing.T) {
	t.Parallel()
	rc := &config.RemoteConfig{Name: "n", Host: "h:2222", User: "u", BasePath: "/b", IdentityRef: "n", Target: "t", Alias: "a", Command: []string{"/opt/w", "{target}", "--"}, EnvPassthrough: []string{"E"}}
	open := remoteConfigToProto(rc, false)
	assert.Equal(t, "h", open.Host)
	assert.Equal(t, int32(2222), open.Port)
	assert.True(t, open.HasIdentity)
	assert.Equal(t, "ssh", open.Kind, "empty kind reads as ssh")
	assert.Equal(t, "t", open.Target)
	assert.Equal(t, "a", open.Alias)
	assert.Equal(t, rc.Command, open.Command)

	redacted := remoteConfigToProto(rc, true)
	assert.True(t, redacted.CommandRedacted)
	assert.Empty(t, redacted.Command)
	assert.Equal(t, "t", redacted.Target)
}

func TestDeleteRemote_should_ResetProbeCooldown_When_RemoteDeletedAndRecreated(t *testing.T) {
	saved := savedOfKind(remotespec.KindCommand)
	cfg := &config.Config{Remotes: []config.RemoteConfig{saved}}
	svc, _, _ := newTestRemoteService(t, cfg)
	reg, _ := kindsRegistry(t, true)
	svc.registry = reg
	now := time.Unix(1_000_000, 0)
	svc.cooldown = newProbeCooldown(10*time.Second, func() time.Time { return now })
	svc.savedProbe = func(context.Context, *config.RemoteConfig) (*sessionv1.TestRemoteConnectionResponse, error) {
		return &sessionv1.TestRemoteConnectionResponse{Success: true}, nil
	}
	ctx := authedCtx(t)
	test := func() error {
		_, err := svc.TestRemoteConnection(ctx, connect.NewRequest(&sessionv1.TestRemoteConnectionRequest{RemoteName: saved.Name}))
		return err
	}
	require.NoError(t, test())
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(test()))

	_, err := svc.DeleteRemote(ctx, connect.NewRequest(&sessionv1.DeleteRemoteRequest{Name: saved.Name}))
	require.NoError(t, err)
	cfg.Remotes = []config.RemoteConfig{saved}

	assert.NoError(t, test(), "a recreated remote starts with no cooldown")
}

func TestRemoteConfigToProto_should_ReturnOnlyKindNameAndRedactedFlag_When_CommandBearingAndRedacted(t *testing.T) {
	t.Parallel()
	rc := &config.RemoteConfig{Kind: "command", Name: "n", Host: "h:2222", User: "u", BasePath: "/b", IdentityRef: "n", Target: "t", Alias: "a", Command: []string{"/opt/w", "{target}"}}
	got := remoteConfigToProto(rc, true)
	assert.Equal(t, "command", got.Kind)
	assert.Equal(t, "n", got.Name)
	assert.True(t, got.CommandRedacted)
	assert.Empty(t, got.Target)
	assert.Empty(t, got.Alias)
	assert.Empty(t, got.Host)
	assert.Empty(t, got.User)
	assert.Empty(t, got.BasePath)
	assert.Zero(t, got.Port)

	ssh := remoteConfigToProto(&config.RemoteConfig{Name: "s", Host: "h", User: "u"}, true)
	assert.Equal(t, "h", ssh.Host, "ssh remotes keep their host when redacting")
}

func TestDeleteRemote_should_RefuseUnauthenticatedCaller_When_RemoteIsCommandBearing(t *testing.T) {
	saved := savedOfKind(remotespec.KindCommand)
	svc, _, _ := newTestRemoteService(t, &config.Config{Remotes: []config.RemoteConfig{saved}})

	_, err := svc.DeleteRemote(anonymousCtx(t), connect.NewRequest(&sessionv1.DeleteRemoteRequest{Name: saved.Name}))

	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

type pinningFactory struct{ stubFactory }

func (pinningFactory) Pin(rc *config.RemoteConfig) error {
	rc.Command = append([]string{"/resolved/" + rc.Command[0]}, rc.Command[1:]...)
	return nil
}

func TestCreateRemote_should_SavePinnedCommand_When_FactoryPinsAtSave(t *testing.T) {
	cfg := &config.Config{}
	svc, _, _ := newTestRemoteService(t, cfg)
	reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return true }))
	require.NoError(t, reg.Register(remotespec.KindStdio, &pinningFactory{}))
	svc.registry = reg
	saved := savedOfKind(remotespec.KindStdio)
	saved.Command[0] = "wrap"

	resp, err := svc.CreateRemote(authedCtx(t), connect.NewRequest(createRequestFor(saved, true)))

	require.NoError(t, err)
	assert.Equal(t, "/resolved/wrap", resp.Msg.Remote.Command[0])
	stored, ok := cfg.RemoteByName(saved.Name + "-new")
	require.True(t, ok)
	assert.Equal(t, "/resolved/wrap", stored.Command[0], "the saved config names what will run")
}
