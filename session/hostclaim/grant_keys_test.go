package hostclaim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

func TestGrantKeyResolver_should_ResolvePinnedKey_When_HostEnrolled(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, nil)
	resolver := GrantKeyResolver{Registry: f.reg}

	key, ok := resolver.PublicKey(movespec.HostID(srcHostID))

	require.True(t, ok)
	assert.Equal(t, f.source.PublicKey, key)
}

func TestGrantKeyResolver_should_ReportUnknown_When_HostNotEnrolledOrMalformed(t *testing.T) {
	t.Parallel()
	resolver := GrantKeyResolver{Registry: newV2Fixture(t, nil).reg}

	_, ok := resolver.PublicKey(movespec.HostID("host_01CZ7YJ5K9QFQ3N3N3N3N3N3N3"))
	assert.False(t, ok)
	_, ok = resolver.PublicKey(movespec.HostID("not-a-host"))
	assert.False(t, ok)
	_, ok = GrantKeyResolver{}.PublicKey(movespec.HostID(srcHostID))
	assert.False(t, ok, "a nil registry resolves nothing")
}

// End to end: a grant signed by the enrolled source verifies on the target through the adapter.
func TestGrantKeyResolver_should_VerifyGrantSignedByEnrolledSource(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, nil)
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	grant := movespec.ActivationGrant{
		MoveID: "01JEXAMPLEMOVE00000000000A", SessionUUID: "7f3c2a10-1111-4222-8333-944455556666",
		From: movespec.HostID(srcHostID), To: movespec.HostID(tgtHostID), Epoch: 3,
		BundleSHA256: HashBody([]byte("bundle")), NotBefore: now, Expires: now.Add(movespec.DefaultGrantTTL),
	}
	signed := movespec.SignGrant(grant, f.source.PrivateKey)

	token, err := signed.Verify(movespec.HostID(tgtHostID), now, 30*time.Second, GrantKeyResolver{Registry: f.reg})

	require.NoError(t, err)
	require.NoError(t, token.Require())
}

func TestGrantKeyResolver_should_RejectGrant_When_SignerKeyDiffersFromPinned(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, nil)
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	grant := movespec.ActivationGrant{
		MoveID: "01JEXAMPLEMOVE00000000000A", SessionUUID: "7f3c2a10-1111-4222-8333-944455556666",
		From: movespec.HostID(srcHostID), To: movespec.HostID(tgtHostID), Epoch: 3, NotBefore: now, Expires: now.Add(time.Minute),
	}
	forged := movespec.SignGrant(grant, fixedIdentity(t, srcHostID, 99).PrivateKey)

	_, err := forged.Verify(movespec.HostID(tgtHostID), now, 30*time.Second, GrantKeyResolver{Registry: f.reg})

	require.ErrorIs(t, err, movespec.ErrBadSignature)
}
