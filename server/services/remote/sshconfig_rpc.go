package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshconfig"
)

// sshAliasResolver is what the two alias RPCs need from session/sshconfig; tests substitute a fake.
type sshAliasResolver interface {
	Aliases() ([]string, error)
	Resolve(ctx context.Context, alias remotespec.SSHConfigAlias) (sshconfig.ResolvedSSHConfig, error)
}

// WithSSHConfigResolver replaces the resolver behind ListSSHAliases and ResolveSSHAlias.
func WithSSHConfigResolver(r sshAliasResolver) ServiceOption {
	return func(s *RemoteService) { s.aliasResolver = r }
}

var (
	defaultAliasResolverOnce sync.Once
	defaultAliasResolver     *sshconfig.Resolver
)

func (s *RemoteService) sshAliasResolver() sshAliasResolver {
	if s.aliasResolver != nil {
		return s.aliasResolver
	}
	defaultAliasResolverOnce.Do(func() {
		defaultAliasResolver = sshconfig.New(sshconfig.ConfigPathFromEnv(os.Getenv))
	})
	return defaultAliasResolver
}

// +api: remote:list-ssh-aliases
// ListSSHAliases lists the concrete Host names in the ssh config. It needs an authenticated caller and
// the ssh_config_remotes flag, and never spawns ssh.
func (s *RemoteService) ListSSHAliases(
	ctx context.Context,
	_ *connect.Request[sessionv1.ListSSHAliasesRequest],
) (*connect.Response[sessionv1.ListSSHAliasesResponse], error) {
	if _, err := s.gate(ctx, remotespec.KindSSHConfig); err != nil {
		return nil, err
	}
	aliases, err := s.sshAliasResolver().Aliases()
	var blocked *sshconfig.BlockedError
	switch {
	case errors.As(err, &blocked):
		return connect.NewResponse(&sessionv1.ListSSHAliasesResponse{BlockedReason: err.Error()}), nil
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&sessionv1.ListSSHAliasesResponse{Aliases: aliases}), nil
}

// +api: remote:resolve-ssh-alias
// ResolveSSHAlias runs `ssh -G` for an alias selected from ListSSHAliases. A typed alias that is not in
// that list, or that fails the alias grammar, is rejected before anything is spawned.
func (s *RemoteService) ResolveSSHAlias(
	ctx context.Context,
	req *connect.Request[sessionv1.ResolveSSHAliasRequest],
) (*connect.Response[sessionv1.ResolveSSHAliasResponse], error) {
	if _, err := s.gate(ctx, remotespec.KindSSHConfig); err != nil {
		return nil, err
	}
	alias, err := remotespec.NewSSHConfigAlias(req.Msg.HostEntry)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	resolver := s.sshAliasResolver()
	listed, err := resolver.Aliases()
	var blocked *sshconfig.BlockedError
	switch {
	case errors.As(err, &blocked):
		return connect.NewResponse(&sessionv1.ResolveSSHAliasResponse{ErrorMessage: err.Error()}), nil
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if !slices.Contains(listed, alias.String()) {
		return nil, connect.NewError(connect.CodeNotFound,
			fmt.Errorf("alias %q is not one of the Host entries in the ssh config; pick it from the list", alias))
	}
	cfg, err := resolver.Resolve(ctx, alias)
	if err != nil {
		return connect.NewResponse(&sessionv1.ResolveSSHAliasResponse{ErrorMessage: aliasErrorMessage(err)}), nil
	}
	return connect.NewResponse(&sessionv1.ResolveSSHAliasResponse{Info: &sessionv1.SSHAliasInfo{
		HostEntry: alias.String(), Host: cfg.Host, Port: int32(cfg.Port), User: cfg.User,
		IdentityFiles: cfg.IdentityFiles, ProxyVia: cfg.Via(), Unsupported: cfg.Unsupported,
	}}), nil
}

func aliasErrorMessage(err error) string {
	if errors.Is(err, sshconfig.ErrSSHNotFound) {
		return "ssh was not found on PATH; install OpenSSH to use ssh_config aliases"
	}
	return err.Error()
}
