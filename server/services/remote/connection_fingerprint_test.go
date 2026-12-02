package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/sshremote"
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

func testPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	k, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	return k
}

// A rotated or re-pinned host key under the same address and identity must change the
// fingerprint so the pool dials again and re-checks the key.
func TestResolveDialIdentity_should_ChangeFingerprint_When_HostKeyPinChanges(t *testing.T) {
	_, knownHosts, keyStore := newTestRemoteService(t, &config.Config{})
	ctx := context.Background()
	const addr = "pin-change.example.test:22"
	fp := func() string {
		id, err := ResolveDialIdentity(ctx, keyStore, knownHosts, "", addr)
		require.NoError(t, err)
		return id.Fingerprint
	}

	none := fp()
	require.NoError(t, knownHosts.Trust(addr, testPublicKey(t)))
	first := fp()
	require.NoError(t, knownHosts.Trust(addr, testPublicKey(t)))
	second := fp()

	require.NotEqual(t, none, first)
	require.NotEqual(t, first, second)
	require.Equal(t, second, fp(), "an unchanged pin must keep the fingerprint")
}

// A keystore failure other than "not found" (a locked keychain) is an error. It must not
// be folded into the fingerprint, or one blip would look like a rotated key and retire a
// healthy pooled connection.
func TestResolveDialIdentity_should_ReturnError_When_KeystoreFailsForAnotherReason(t *testing.T) {
	_, knownHosts, keyStore := newTestRemoteService(t, &config.Config{})
	t.Cleanup(keyring.MockInit)
	keyring.MockInitWithError(errors.New("keychain is locked"))

	_, err := ResolveDialIdentity(context.Background(), keyStore, knownHosts, "any-identity", "h.example.test:22")
	require.Error(t, err)
	require.ErrorContains(t, err, "keychain is locked")
	require.NotErrorIs(t, err, sshremote.ErrIdentityNotFound)
}

// A missing identity is a stable answer; the auth methods and fingerprint come from one read.
func TestResolveDialIdentity_should_ReturnAuthAndFingerprintFromOneRead_When_IdentityExists(t *testing.T) {
	_, knownHosts, keyStore := newTestRemoteService(t, &config.Config{})
	ctx := context.Background()
	_, err := keyStore.GenerateOrDescribeIdentity(ctx, "has-identity")
	require.NoError(t, err)

	id, err := ResolveDialIdentity(ctx, keyStore, knownHosts, "has-identity", "h.example.test:22")
	require.NoError(t, err)
	require.Len(t, id.Auth, 1)
	missing, err := ResolveDialIdentity(ctx, keyStore, knownHosts, "never-generated", "h.example.test:22")
	require.NoError(t, err)
	require.Empty(t, missing.Auth)
	require.NotEqual(t, id.Fingerprint, missing.Fingerprint)
}
