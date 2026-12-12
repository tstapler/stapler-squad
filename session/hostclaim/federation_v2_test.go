package hostclaim

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var v2Now = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

const (
	chunkPath   = "/internal/session-move/chunk"
	preparePath = "/internal/session-move/prepare"
)

type gateFunc func(HostID) (bool, string)

func (f gateFunc) AllowAcceptFrom(h HostID) (bool, string) { return f(h) }

func allowAll(HostID) (bool, string)       { return true, "" }
func denyUnapproved(HostID) (bool, string) { return false, ReasonUntrusted }

type v2Fixture struct {
	reg      *HostRegistry
	source   HostIdentity
	cfg      V2Config
	rejected []string
}

func newV2Fixture(t *testing.T, gate TrustGate) *v2Fixture {
	t.Helper()
	f := &v2Fixture{source: fixedIdentity(t, srcHostID, 0)}
	reg, err := NewHostRegistryWithClock(t.TempDir(), time.Hour, fixedClock{v2Now})
	require.NoError(t, err)
	_, accepted, err := reg.Advertise(BuildAdvertisement(f.source, []string{"203.0.113.5:8444"}, v2Now))
	require.NoError(t, err)
	require.True(t, accepted)
	f.reg = reg
	f.cfg = V2Config{
		Self:         mustHost(t, tgtHostID),
		Nonces:       NewNonceCache(NonceCacheConfig{GlobalCap: 1000, PerHostQuota: 100, TTL: time.Minute}),
		Gate:         gate,
		Policy:       DefaultSigVersionPolicy(),
		ProcessStart: v2Now.Add(-time.Hour),
		OnReject:     func(reason string) { f.rejected = append(f.rejected, reason) },
	}
	return f
}

// signed builds a v2-signed POST to path stamped at, with a deterministic nonce.
func (f *v2Fixture) signed(t *testing.T, path, rawQuery string, body []byte, at time.Time, nonceByte byte) (http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "https://peer.invalid"+path+"?"+rawQuery, bytes.NewReader(body))
	require.NoError(t, err)
	nonce, err := SignOutgoing(req, f.source, f.cfg.Self, body, at, bytes.NewReader(bytes.Repeat([]byte{nonceByte}, 16)))
	require.NoError(t, err)
	return req.Header, nonce
}

func (f *v2Fixture) inbound(h http.Header, path, rawQuery string, body []byte, now time.Time) InboundV2 {
	return InboundV2{Header: h, Method: http.MethodPost, Path: path, RawQuery: rawQuery, Body: bytes.NewReader(body), Now: now}
}

func reasonOf(t *testing.T, err error) (*PeerAuthError, bool) {
	t.Helper()
	var perr *PeerAuthError
	if err == nil {
		return nil, false
	}
	require.ErrorAs(t, err, &perr)
	return perr, true
}

func TestAuthorizePeerRequestV2_should_AcceptAndCommitNonce_When_SignedAndTrusted(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	body := []byte("hello")
	h, _ := f.signed(t, chunkPath, "move_id=01JEXAMPLEMOVE&offset=0", body, v2Now, 1)

	host, verifier, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "move_id=01JEXAMPLEMOVE&offset=0", body, v2Now), f.cfg)

	require.NoError(t, err)
	assert.Equal(t, f.source.ID, host)
	got, err := io.ReadAll(verifier)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
	assert.Empty(t, f.rejected)
}

func TestAuthorizePeerRequestV2_should_ReadNoBody_When_StageOneRuns(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	body := []byte("hello")
	h, _ := f.signed(t, chunkPath, "offset=0", body, v2Now, 1)
	src := &countingReader{r: bytes.NewReader(body)}
	in := f.inbound(h, chunkPath, "offset=0", body, v2Now)
	in.Body = src

	_, _, err := f.reg.AuthorizePeerRequestV2(in, f.cfg)

	require.NoError(t, err)
	assert.Zero(t, src.n, "no body byte is read before the trust gate and the handler drain")
}

func TestAuthorizePeerRequestV2_should_ReturnReplayedNonce_When_SameBytesArriveAgain(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", []byte("x"), v2Now, 1)
	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", []byte("x"), v2Now), f.cfg)
	require.NoError(t, err)

	_, _, err = f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", []byte("x"), v2Now.Add(5*time.Second)), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonReplayedNonce, perr.Reason)
	assert.Equal(t, []string{ReasonReplayedNonce}, f.rejected)
}

func TestAuthorizePeerRequestV2_should_ReturnSkewNamingTheHost_When_StampTooFarAhead(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now.Add(70*time.Second), 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonSkew, perr.Reason)
	assert.Contains(t, perr.Message, "check the clock on "+srcHostID)
}

func TestAuthorizePeerRequestV2_should_ReturnSkew_When_StampPredatesProcessStart(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	f.cfg.ProcessStart = v2Now
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now.Add(-10*time.Second), 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonSkew, perr.Reason, "within 30 s of now but before this process started")
}

func TestAuthorizePeerRequestV2_should_ReturnAudience_When_AddressedToAnotherHost(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)
	f.cfg.Self = mustHost(t, srcHostID)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonAudience, perr.Reason)
}

func TestAuthorizePeerRequestV2_should_ReturnBadSignature_When_QueryTamperedInTransit(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=4194304", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonBadSignature, perr.Reason)
}

func TestAuthorizePeerRequestV2_should_ReturnNotEnrolled_When_HostUnknown(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	f.source = fixedIdentity(t, "host_01CZ7YJ5K9QFQ3N3N3N3N3N3N3", 7)
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonNotEnrolled, perr.Reason)
}

func TestAuthorizePeerRequestV2_should_NotCommitNonce_When_TrustGateDenies(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(denyUnapproved))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonUntrusted, perr.Reason)
	assert.Equal(t, http.StatusForbidden, perr.Status)
	assert.Zero(t, f.cfg.Nonces.Len(), "the nonce is committed only after the trust gate")
}

func TestAuthorizePeerRequestV2_should_FailClosed_When_NoTrustGateConfigured(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, nil)
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonUntrusted, perr.Reason)
}

func TestAuthorizePeerRequestV2_should_NotFlushTrustedNonces_When_PendingKeyFloods(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)
	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)
	require.NoError(t, err)

	pending := newV2Fixture(t, gateFunc(denyUnapproved))
	pending.cfg.Nonces = f.cfg.Nonces
	for i := 0; i < 2_000; i++ {
		hp, _ := pending.signed(t, chunkPath, fmt.Sprintf("offset=%d", i), nil, v2Now, byte(i%250)+2)
		_, _, _ = pending.reg.AuthorizePeerRequestV2(pending.inbound(hp, chunkPath, fmt.Sprintf("offset=%d", i), nil, v2Now), pending.cfg)
	}

	assert.Equal(t, 1, f.cfg.Nonces.Len(), "an unapproved key commits no nonce")
	_, _, err = f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now.Add(time.Second)), f.cfg)
	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonReplayedNonce, perr.Reason, "the earlier trusted nonce still blocks its replay")
}

func TestAuthorizePeerRequestV2_should_RejectWithDowngrade_When_V1SignedRequestHitsV2Path(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h := http.Header{}
	SignPeerRequest(h, f.source, http.MethodPost, preparePath, v2Now)

	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, preparePath, "", nil, v2Now), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonDowngrade, perr.Reason)
	assert.Equal(t, http.StatusUpgradeRequired, perr.Status)
	assert.Equal(t, []string{ReasonDowngrade}, f.rejected, "peer_signature_rejected_total{reason=downgrade} fires once")
}

func TestAuthorizePeerRequestV2_should_FailAtDrain_When_BodyDiffersFromSignedHash(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h, _ := f.signed(t, chunkPath, "offset=0", []byte("hello"), v2Now, 1)

	_, verifier, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", []byte("hellp"), v2Now), f.cfg)
	require.NoError(t, err, "stage 1 cannot see the body")
	_, err = io.ReadAll(verifier)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonBodyMismatch, perr.Reason)
}

func TestAuthorizePeerRequestV2_should_ReturnMalformed_When_HeadersMissing(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	for _, drop := range []string{PeerNonceHeader, PeerBodySHA256Header, PeerAudienceHeader, ClaimLookupSignatureHeader, ClaimLookupTimestampHeader} {
		h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)
		h.Del(drop)

		_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)

		perr, _ := reasonOf(t, err)
		require.NotNil(t, perr, drop)
		assert.True(t, strings.Contains("malformed bad_signature", perr.Reason), "%s: %s", drop, perr.Reason)
	}
}

// v1 callers are untouched: the existing verifier still accepts a v1 request.
func TestAuthorizePeerRequest_should_StillAcceptV1_When_V2Exists(t *testing.T) {
	t.Parallel()
	f := newV2Fixture(t, gateFunc(allowAll))
	h := http.Header{}
	SignPeerRequest(h, f.source, http.MethodGet, SessionFederationEndpointPath, v2Now)

	got, err := f.reg.AuthorizePeerRequest(h, http.MethodGet, SessionFederationEndpointPath, v2Now)

	require.NoError(t, err)
	assert.Equal(t, f.source.ID, got)
}

// Replay is reported before the trust decision, so a revoked peer's replay reads as a replay.
func TestAuthorizePeerRequestV2_should_ReportReplayBeforeTrust_When_GateNowDenies(t *testing.T) {
	t.Parallel()
	allow := true
	f := newV2Fixture(t, gateFunc(func(HostID) (bool, string) { return allow, ReasonUntrusted }))
	h, _ := f.signed(t, chunkPath, "offset=0", nil, v2Now, 1)
	_, _, err := f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now), f.cfg)
	require.NoError(t, err)
	allow = false

	_, _, err = f.reg.AuthorizePeerRequestV2(f.inbound(h, chunkPath, "offset=0", nil, v2Now.Add(time.Second)), f.cfg)

	perr, _ := reasonOf(t, err)
	require.NotNil(t, perr)
	assert.Equal(t, ReasonReplayedNonce, perr.Reason)
}
