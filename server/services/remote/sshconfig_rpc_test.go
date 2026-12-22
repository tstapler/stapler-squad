package remote

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshconfig"
)

type fakeAliasResolver struct {
	aliases      []string
	aliasesErr   error
	resolveCalls int
	cfg          sshconfig.ResolvedSSHConfig
}

func (f *fakeAliasResolver) Aliases() ([]string, error) { return f.aliases, f.aliasesErr }
func (f *fakeAliasResolver) Resolve(context.Context, remotespec.SSHConfigAlias) (sshconfig.ResolvedSSHConfig, error) {
	f.resolveCalls++
	return f.cfg, nil
}

func aliasService(t *testing.T, flagOn bool, fake *fakeAliasResolver) *RemoteService {
	t.Helper()
	return newKindsService(t, &config.Config{}, flagOn, WithSSHConfigResolver(fake))
}

func TestResolveSSHAlias_UnauthenticatedReturnsUnauthenticated(t *testing.T) {
	t.Parallel()
	fake := &fakeAliasResolver{aliases: []string{"dev-box"}}
	s := aliasService(t, true, fake)
	req := connect.NewRequest(&sessionv1.ResolveSSHAliasRequest{HostEntry: "dev-box"})

	_, err := s.ResolveSSHAlias(anonymousCtx(t), req)
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = s.ListSSHAliases(anonymousCtx(t), connect.NewRequest(&sessionv1.ListSSHAliasesRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	assert.Zero(t, fake.resolveCalls)
}

func TestResolveSSHAlias_FlagOffReturnsFailedPrecondition(t *testing.T) {
	t.Parallel()
	fake := &fakeAliasResolver{aliases: []string{"dev-box"}}
	s := aliasService(t, false, fake)

	_, err := s.ResolveSSHAlias(authedCtx(t), connect.NewRequest(&sessionv1.ResolveSSHAliasRequest{HostEntry: "dev-box"}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.ListSSHAliases(authedCtx(t), connect.NewRequest(&sessionv1.ListSSHAliasesRequest{}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Zero(t, fake.resolveCalls)
}

func TestResolveSSHAlias_FreeTypedAliasRejected(t *testing.T) {
	t.Parallel()
	fake := &fakeAliasResolver{aliases: []string{"dev-box", "ci-box"}}
	s := aliasService(t, true, fake)

	for _, typed := range []string{"evil.example.com", "dev", "-oProxyCommand=x"} {
		_, err := s.ResolveSSHAlias(authedCtx(t), connect.NewRequest(&sessionv1.ResolveSSHAliasRequest{HostEntry: typed}))
		require.Error(t, err, typed)
		assert.Contains(t, []connect.Code{connect.CodeNotFound, connect.CodeInvalidArgument}, connect.CodeOf(err), typed)
	}
	assert.Zero(t, fake.resolveCalls, "no ssh -G for an alias that was not selected from the list")
}

func TestResolveSSHAlias_ResolvesAListedAlias(t *testing.T) {
	t.Parallel()
	fake := &fakeAliasResolver{
		aliases: []string{"dev-box"},
		cfg: sshconfig.ResolvedSSHConfig{
			Host: "dev.example.com", Port: 2222, User: "u", IdentityFiles: []string{"~/.ssh/id"},
			ProxyJump: "jump.example.com", ProxyCommand: "secret --token x", Unsupported: []string{"certificatefile"},
		},
	}
	s := aliasService(t, true, fake)

	resp, err := s.ResolveSSHAlias(authedCtx(t), connect.NewRequest(&sessionv1.ResolveSSHAliasRequest{HostEntry: "dev-box"}))

	require.NoError(t, err)
	info := resp.Msg.Info
	assert.Equal(t, "dev.example.com", info.Host)
	assert.EqualValues(t, 2222, info.Port)
	assert.Equal(t, "jump.example.com", info.ProxyVia)
	assert.Equal(t, []string{"certificatefile"}, info.Unsupported)
	assert.NotContains(t, resp.Msg.String(), "secret", "a ProxyCommand argv is never sent")
	assert.Equal(t, 1, fake.resolveCalls)
}

func TestListSSHAliases_ReportsBlockedConfig(t *testing.T) {
	t.Parallel()
	s := aliasService(t, true, &fakeAliasResolver{aliasesErr: &sshconfig.BlockedError{Directive: "Match exec"}})
	resp, err := s.ListSSHAliases(authedCtx(t), connect.NewRequest(&sessionv1.ListSSHAliasesRequest{}))
	require.NoError(t, err)
	assert.Contains(t, resp.Msg.BlockedReason, "Match exec")
	assert.Empty(t, resp.Msg.Aliases)
}

func TestListSSHAliases_ListsAliases(t *testing.T) {
	t.Parallel()
	s := aliasService(t, true, &fakeAliasResolver{aliases: []string{"ci-box", "dev-box"}})
	resp, err := s.ListSSHAliases(authedCtx(t), connect.NewRequest(&sessionv1.ListSSHAliasesRequest{}))
	require.NoError(t, err)
	assert.Equal(t, []string{"ci-box", "dev-box"}, resp.Msg.Aliases)
}
