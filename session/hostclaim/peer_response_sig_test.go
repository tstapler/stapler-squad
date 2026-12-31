package hostclaim

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVerifyResponseV2_should_Fail_When_BodySwappedByAttacker(t *testing.T) {
	t.Parallel()
	target := fixedIdentity(t, tgtHostID, 20)
	good := []byte(`{"phase":"IMPORTED"}`)
	sig := SignResponseV2(target, "N1", http.StatusOK, good)
	require.NoError(t, VerifyResponseV2(target.PublicKey, "N1", http.StatusOK, good, sig))

	err := VerifyResponseV2(target.PublicKey, "N1", http.StatusOK, []byte(`{"phase":"ACTIVE"}`), sig)

	require.ErrorIs(t, err, ErrBadResponseSignature)
}

func TestVerifyResponseV2_should_Fail_When_BoundToADifferentRequestNonce(t *testing.T) {
	t.Parallel()
	target := fixedIdentity(t, tgtHostID, 20)
	body := []byte(`{"phase":"IMPORTED"}`)
	sig := SignResponseV2(target, "N1", http.StatusOK, body)

	require.ErrorIs(t, VerifyResponseV2(target.PublicKey, "N2", http.StatusOK, body, sig), ErrBadResponseSignature)
	require.ErrorIs(t, VerifyResponseV2(target.PublicKey, "N1", http.StatusAccepted, body, sig), ErrBadResponseSignature, "status is covered")
}

func TestVerifyResponseV2_should_Fail_When_HeaderMissingOrMalformed(t *testing.T) {
	t.Parallel()
	target := fixedIdentity(t, tgtHostID, 20)

	require.ErrorIs(t, VerifyResponseV2(target.PublicKey, "N1", 200, nil, ""), ErrBadResponseSignature)
	require.ErrorIs(t, VerifyResponseV2(target.PublicKey, "N1", 200, nil, "!!notbase64"), ErrBadResponseSignature)
}

func TestVerifyResponseV2_should_Fail_When_SignedByAnotherKey(t *testing.T) {
	t.Parallel()
	sig := SignResponseV2(fixedIdentity(t, tgtHostID, 20), "N1", 200, nil)

	require.ErrorIs(t, VerifyResponseV2(fixedIdentity(t, srcHostID, 0).PublicKey, "N1", 200, nil, sig), ErrBadResponseSignature)
}

func TestSignResponseHeader_should_RoundTripThroughRecorder(t *testing.T) {
	t.Parallel()
	target := fixedIdentity(t, tgtHostID, 20)
	rec := httptest.NewRecorder()
	body := []byte(`{"ok":true}`)

	SetResponseSignature(rec.Header(), target, "N1", http.StatusOK, body)

	require.NoError(t, VerifyResponseV2(target.PublicKey, "N1", http.StatusOK, body, rec.Header().Get(PeerResponseSigHeader)))
}

func TestSignOutgoing_should_SetEveryV2HeaderAndHashBodyOnce(t *testing.T) {
	t.Parallel()
	source := fixedIdentity(t, srcHostID, 0)
	body := []byte("hello")
	req, err := http.NewRequest(http.MethodPost, "https://peer.invalid"+chunkPath+"?offset=0&move_id=01JEXAMPLEMOVE", bytes.NewReader(body))
	require.NoError(t, err)

	nonce, err := SignOutgoing(req, source, mustHost(t, tgtHostID), body, v2Now, bytes.NewReader(bytes.Repeat([]byte{1}, 16)))

	require.NoError(t, err)
	assert.Equal(t, "AQEBAQEBAQEBAQEBAQEBAQ==", nonce)
	assert.Equal(t, "2", req.Header.Get(SigVersionHeader))
	assert.Equal(t, nonce, req.Header.Get(PeerNonceHeader))
	assert.Equal(t, HashBody(body), req.Header.Get(PeerBodySHA256Header))
	assert.Equal(t, tgtHostID, req.Header.Get(PeerAudienceHeader))
	assert.Equal(t, srcHostID, req.Header.Get(ClaimLookupHostHeader))
	assert.Equal(t, "2026-12-10T10:00:00Z", req.Header.Get(ClaimLookupTimestampHeader))
	assert.NotEmpty(t, req.Header.Get(ClaimLookupSignatureHeader))
}

func TestSignOutgoing_should_ReturnError_When_EntropyExhausted(t *testing.T) {
	t.Parallel()
	req, err := http.NewRequest(http.MethodGet, "https://peer.invalid"+chunkPath, nil)
	require.NoError(t, err)

	_, err = SignOutgoing(req, fixedIdentity(t, srcHostID, 0), mustHost(t, tgtHostID), nil, v2Now, bytes.NewReader([]byte{1, 2}))

	require.Error(t, err)
}
