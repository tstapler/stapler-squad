package peertrust

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func entropy(b byte) io.Reader { return bytes.NewReader(bytes.Repeat([]byte{b}, 64)) }

func newOffers(t *testing.T) *OfferStore {
	t.Helper()
	o, err := NewOfferStore(t.TempDir())
	require.NoError(t, err)
	return o
}

func transcript() Transcript {
	return Transcript{
		SID: "host_01ARZ3NDEKTSV4RRFFQ69G5FAV", SPub: keyFor(1), SPin: "pin-S",
		TID: hostTGT, TPub: keyFor(2), TPin: "pin-T",
		NS: bytes.Repeat([]byte{1}, 16), NT: bytes.Repeat([]byte{2}, 16),
	}
}

func TestCreateOffer_should_MintA26CharCode_AndExpireAfter300s(t *testing.T) {
	t.Parallel()
	o := newOffers(t)

	offer, err := o.Create(entropy(7), t0)

	require.NoError(t, err)
	assert.Regexp(t, `^[0-9A-HJKMNP-TV-Z]{26}$`, offer.Code)
	assert.True(t, offer.ExpiresAt.Equal(t0.Add(300*time.Second)))
}

func TestCreateOffer_should_NotPersistThePlaintextCode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	o, err := NewOfferStore(dir)
	require.NoError(t, err)

	offer, err := o.Create(entropy(9), t0)
	require.NoError(t, err)

	raw, err := os.ReadFile(filepath.Join(dir, offersFileName))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), offer.Code)
	info, err := os.Stat(filepath.Join(dir, offersFileName))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestRedeem_should_ReturnKeyThatMatchesTheCode_When_LiveAndUnused(t *testing.T) {
	t.Parallel()
	o := newOffers(t)
	offer, err := o.Create(entropy(7), t0)
	require.NoError(t, err)
	hello, err := o.Hello(t0.Add(time.Second))
	require.NoError(t, err)

	key, err := o.Redeem(hello.NonceT, t0.Add(2*time.Second))

	require.NoError(t, err)
	want, err := MACKey(offer.Code)
	require.NoError(t, err)
	assert.Equal(t, want, key)
}

func TestRedeem_should_ReturnExpiredOrUsed_When_RedeemedTwice(t *testing.T) {
	t.Parallel()
	o := newOffers(t)
	_, err := o.Create(entropy(7), t0)
	require.NoError(t, err)
	hello, err := o.Hello(t0)
	require.NoError(t, err)
	_, err = o.Redeem(hello.NonceT, t0)
	require.NoError(t, err)

	_, err = o.Redeem(hello.NonceT, t0.Add(time.Second))

	require.ErrorIs(t, err, ErrPairingExpiredOrUsed)
}

func TestRedeem_should_ReturnExpiredOrUsed_When_301sElapsed(t *testing.T) {
	t.Parallel()
	o := newOffers(t)
	_, err := o.Create(entropy(7), t0)
	require.NoError(t, err)
	hello, err := o.Hello(t0)
	require.NoError(t, err)

	_, err = o.Redeem(hello.NonceT, t0.Add(301*time.Second))

	require.ErrorIs(t, err, ErrPairingExpiredOrUsed)
}

func TestRedeem_should_ReturnExpiredOrUsed_When_NonceUnknown(t *testing.T) {
	t.Parallel()
	o := newOffers(t)
	_, err := o.Create(entropy(7), t0)
	require.NoError(t, err)

	_, err = o.Redeem(bytes.Repeat([]byte{9}, 16), t0)

	require.ErrorIs(t, err, ErrPairingExpiredOrUsed)
}

func TestHello_should_Fail_When_NoLiveOffer(t *testing.T) {
	t.Parallel()
	o := newOffers(t)
	_, err := o.Hello(t0)
	require.ErrorIs(t, err, ErrPairingExpiredOrUsed)

	_, err = o.Create(entropy(7), t0)
	require.NoError(t, err)
	_, err = o.Hello(t0.Add(400 * time.Second))
	require.ErrorIs(t, err, ErrPairingExpiredOrUsed)
}

func TestMACKey_should_AcceptSpacedLowercaseCode_And_RejectBadCodes(t *testing.T) {
	t.Parallel()
	a, err := MACKey("K9Q47WXM2ABCD5FGH6JKM3NPQ8")
	require.NoError(t, err)
	b, err := MACKey("k9q4 7wxm-2abc d5fg h6jk m3np q8")
	require.NoError(t, err)
	assert.Equal(t, a, b)
	for _, bad := range []string{"", "SHORT", strings.Repeat("U", 26), strings.Repeat("A", 27)} {
		_, err := MACKey(bad)
		require.Error(t, err, bad)
	}
}

func TestProofs_should_VerifyOnlyUnderTheSameCodeAndTranscript(t *testing.T) {
	t.Parallel()
	key, err := MACKey("K9Q47WXM2ABCD5FGH6JKM3NPQ8")
	require.NoError(t, err)
	tr := transcript()
	macS, macT := ProofS(key, tr), ProofT(key, tr)

	assert.True(t, VerifyProof(macS, ProofS(key, tr)))
	assert.False(t, VerifyProof(macS, macT), "the two directions carry distinct tags")
	other, err := MACKey("A9Q47WXM2ABCD5FGH6JKM3NPQ8")
	require.NoError(t, err)
	assert.False(t, VerifyProof(macS, ProofS(other, tr)), "a different code")
}

func TestPairing_should_FailPairing_When_RelayTampersPinOrKey(t *testing.T) {
	t.Parallel()
	key, err := MACKey("K9Q47WXM2ABCD5FGH6JKM3NPQ8")
	require.NoError(t, err)
	real := transcript()
	macS := ProofS(key, real) // what S computes over the transcript it believes (real T pin)

	tamperedPin := real
	tamperedPin.TPin = "relay-pin" // T's side of the transcript differs from the relay-forwarded one
	tamperedKey := real
	tamperedKey.TPub = ed25519.PublicKey(bytes.Repeat([]byte{0xEE}, 32))

	assert.False(t, VerifyProof(macS, ProofS(key, tamperedPin)), "substituted pin")
	assert.False(t, VerifyProof(macS, ProofS(key, tamperedKey)), "substituted key")
}

func TestTranscript_should_NotCollide_When_FieldBoundariesShift(t *testing.T) {
	t.Parallel()
	key, err := MACKey("K9Q47WXM2ABCD5FGH6JKM3NPQ8")
	require.NoError(t, err)
	a := transcript()
	b := transcript()
	a.SPin, a.TID = "pin-S", "xhost"
	b.SPin, b.TID = "pin-Sx", "host"

	assert.False(t, VerifyProof(ProofS(key, a), ProofS(key, b)), "fields are length-prefixed")
}

func TestOfferFile_should_NotHoldTheMACKeyInReadableCode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	o, err := NewOfferStore(dir)
	require.NoError(t, err)
	offer, err := o.Create(entropy(5), t0)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(dir, offersFileName))
	require.NoError(t, err)
	var doc struct {
		Offers []map[string]any `json:"offers"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	require.Len(t, doc.Offers, 1)
	for k, v := range doc.Offers[0] {
		assert.NotEqual(t, offer.Code, v, k)
	}
}
