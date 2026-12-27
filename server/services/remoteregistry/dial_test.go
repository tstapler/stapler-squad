package remoteregistry

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// Not parallel: WithIsolatedStateDir and keyring.MockInit isolate process-wide state (HOME, keyring).
func newIsolatedStores(t *testing.T) (*sshremote.KnownHostsStore, *sshremote.KeyStore) {
	t.Helper()
	svctest.WithIsolatedStateDir(t)
	keyring.MockInit()
	knownHosts, err := sshremote.NewKnownHostsStore()
	require.NoError(t, err)
	return knownHosts, sshremote.NewKeyStore()
}

func testPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	k, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	return k
}

func TestRemoteAddr(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"example.com":      "example.com:22",
		"example.com:2222": "example.com:2222",
		"10.0.0.5":         "10.0.0.5:22",
		"[::1]:2200":       "[::1]:2200",
		"::1":              "[::1]:22",
	}
	for in, want := range cases {
		require.Equal(t, want, RemoteAddr(in), in)
	}
}

// A rotated or re-pinned host key under the same address and identity must change the
// fingerprint so the pool dials again and re-checks the key.
func TestResolveDialIdentity_should_ChangeFingerprint_When_HostKeyPinChanges(t *testing.T) {
	knownHosts, keyStore := newIsolatedStores(t)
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
	knownHosts, keyStore := newIsolatedStores(t)
	t.Cleanup(keyring.MockInit)
	keyring.MockInitWithError(errors.New("keychain is locked"))

	_, err := ResolveDialIdentity(context.Background(), keyStore, knownHosts, "any-identity", "h.example.test:22")
	require.Error(t, err)
	require.ErrorContains(t, err, "keychain is locked")
	require.NotErrorIs(t, err, sshremote.ErrIdentityNotFound)
}

// A missing identity is a stable answer; the auth methods and fingerprint come from one read.
func TestResolveDialIdentity_should_ReturnAuthAndFingerprintFromOneRead_When_IdentityExists(t *testing.T) {
	knownHosts, keyStore := newIsolatedStores(t)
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
