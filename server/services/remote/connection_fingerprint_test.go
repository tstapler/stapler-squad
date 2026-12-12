package remote

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

// A CreateRemote that loses the race for a name must not leave the identity it just
// generated behind.
func TestCreateRemote_should_RemoveGeneratedIdentity_When_NameAlreadyOnDisk(t *testing.T) {
	remoteName := uniqueRemoteName(t)
	addr, hostKey := startRemoteTestSSHServer(t)
	cfg := &config.Config{} // the injected view does not know about the remote yet
	svc, knownHosts, keyStore := newTestRemoteService(t, cfg)
	ctx := context.Background()
	require.NoError(t, knownHosts.Trust(addr, hostKey))
	require.NoError(t, config.UpdateConfig(func(disk *config.Config) error {
		disk.Remotes = append(disk.Remotes, config.RemoteConfig{Name: remoteName, Host: addr, User: "u", BasePath: "/x"})
		return nil
	}))

	_, err := svc.CreateRemote(ctx, connect.NewRequest(&sessionv1.CreateRemoteRequest{
		Name: remoteName, Host: addr, User: "testuser", BasePath: "/srv/workspaces",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	_, _, getErr := keyStore.GetIdentity(ctx, remoteName)
	require.Error(t, getErr, "the identity generated for the failed create must be removed")
}
