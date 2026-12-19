package auth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
)

var pairNow = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

type pairFlags struct{ on bool }

func (f *pairFlags) PeerWriteChannelEnabled() bool { return f.on }

type pairFixture struct {
	handler http.Handler
	target  hostclaim.HostIdentity
	source  hostclaim.HostIdentity
	trust   *peertrust.Store
	offers  *peertrust.OfferStore
	flags   *pairFlags
	denied  []string
	now     time.Time
	// pinSeen is the leaf pin the target serves on the connection under test.
	pinSeen string
}

func seeded(t *testing.T, seed byte, id string) hostclaim.HostIdentity {
	t.Helper()
	hid, err := hostclaim.ParseHostID(id)
	require.NoError(t, err)
	s := make([]byte, ed25519.SeedSize)
	for i := range s {
		s[i] = seed + byte(i)
	}
	priv := ed25519.NewKeyFromSeed(s)
	return hostclaim.HostIdentity{ID: hid, PublicKey: priv.Public().(ed25519.PublicKey), PrivateKey: priv}
}

func newPairFixture(t *testing.T) *pairFixture {
	t.Helper()
	f := &pairFixture{
		target:  seeded(t, 20, "host_01BX5ZZKBKACTAV9WEVGEMMVRZ"),
		source:  seeded(t, 0, "host_01ARZ3NDEKTSV4RRFFQ69G5FAV"),
		flags:   &pairFlags{on: true},
		now:     pairNow,
		pinSeen: "pin-T",
	}
	reg, err := hostclaim.NewHostRegistryWithClock(t.TempDir(), time.Hour, fixedPairClock{pairNow})
	require.NoError(t, err)
	_, ok, err := reg.Advertise(hostclaim.BuildAdvertisement(f.source, []string{"203.0.113.5:8444"}, pairNow))
	require.NoError(t, err)
	require.True(t, ok)
	f.trust, err = peertrust.NewStore(t.TempDir())
	require.NoError(t, err)
	f.trust.OnApprovalDenied = func(r string) { f.denied = append(f.denied, r) }
	f.offers, err = peertrust.NewOfferStore(t.TempDir())
	require.NoError(t, err)
	mux := http.NewServeMux()
	RegisterPeerPairRoute(mux, PeerPairDeps{
		Identity: f.target, Registry: reg, Trust: f.trust, Offers: f.offers, Flags: f.flags,
		TLSPinFor: func(*http.Request) string { return f.pinSeen }, ProcessStart: pairNow.Add(-time.Hour),
		Now: func() time.Time { return f.now }, OnDenied: func(r string) { f.denied = append(f.denied, r) },
	})
	f.handler = mux
	return f
}

type fixedPairClock struct{ t time.Time }

func (c fixedPairClock) Now() time.Time { return c.t }

// post sends a v2-signed POST as source and returns the recorder and the request nonce.
func (f *pairFixture) post(t *testing.T, payload any) (*httptest.ResponseRecorder, string, []byte) {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, hostclaim.PeerPairPath, bytes.NewReader(body))
	nonce, err := hostclaim.SignOutgoing(req, f.source, f.target.ID, body, f.now, nil)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec, nonce, body
}

func (f *pairFixture) hello(t *testing.T) pairHelloResponse {
	t.Helper()
	rec, nonce, _ := f.post(t, map[string]string{"phase": "hello"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, hostclaim.VerifyResponseV2(f.target.PublicKey, nonce, rec.Code, rec.Body.Bytes(), rec.Header().Get(hostclaim.PeerResponseSigHeader)))
	var h pairHelloResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &h))
	return h
}

func (f *pairFixture) proveBody(t *testing.T, code string, h pairHelloResponse, tPinSeenByS string) map[string]any {
	t.Helper()
	key, err := peertrust.MACKey(code)
	require.NoError(t, err)
	nS := bytes.Repeat([]byte{5}, 16)
	tr := peertrust.Transcript{SID: f.source.ID.String(), SPub: f.source.PublicKey, SPin: "pin-S", TID: h.HostID, TPub: h.PublicKey, TPin: tPinSeenByS, NS: nS, NT: h.NonceT}
	return map[string]any{
		"phase": "prove", "s_pub": f.source.PublicKey, "s_pin": "pin-S", "n_s": nS, "n_t": h.NonceT,
		"display_name": "owner-laptop", "mac_s": peertrust.ProofS(key, tr),
	}
}

func TestPeerPairRoute_should_Answer404_When_PeerWriteChannelOff(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	f.flags.on = false

	rec, _, _ := f.post(t, map[string]string{"phase": "hello"})

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestPeerPairRoute_should_ApproveBothDirections_When_ProofVerifies(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)

	rec, nonce, reqBody := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, hostclaim.VerifyResponseV2(f.target.PublicKey, nonce, rec.Code, rec.Body.Bytes(), rec.Header().Get(hostclaim.PeerResponseSigHeader)))
	var resp struct {
		MACT []byte `json:"mac_t"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	key, _ := peertrust.MACKey(offer.Code)
	want := peertrust.ProofT(key, peertrust.Transcript{SID: f.source.ID.String(), SPub: f.source.PublicKey, SPin: "pin-S", TID: h.HostID, TPub: h.PublicKey, TPin: h.TLSPin, NS: bytes.Repeat([]byte{5}, 16), NT: h.NonceT})
	assert.True(t, peertrust.VerifyProof(want, resp.MACT), "S can verify T's proof")

	p, ok, err := f.trust.Get(f.source.ID.String())
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, peertrust.StateApproved, p.State)
	assert.True(t, p.MayMoveToPeer && p.MayAcceptFromPeer)
	assert.Equal(t, "pin-S", p.TLSPin)
	assert.NotContains(t, string(reqBody), offer.Code, "the code never crosses the wire")
	assert.NotContains(t, rec.Body.String(), offer.Code)
}

func TestPairing_should_FailPairing_When_RelayTampersPinOrKey(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)

	// S believes the relay's pin for T, so its transcript differs from the one T builds.
	rec, _, _ := f.post(t, f.proveBody(t, offer.Code, h, "relay-pin"))

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "pairing_transcript_mismatch")
	_, ok, err := f.trust.Get(f.source.ID.String())
	require.NoError(t, err)
	assert.False(t, ok, "nothing is approved or pinned")
	assert.Equal(t, []string{"pairing_transcript_mismatch"}, f.denied)
}

func TestPairing_should_Return403ExpiredOrUsed_When_CodeReused(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)
	first, _, _ := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))
	require.Equal(t, http.StatusOK, first.Code)
	f.now = f.now.Add(time.Second)

	rec, _, _ := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "pairing_expired_or_used")
}

func TestPairing_should_Return403ExpiredOrUsed_When_301sElapsed(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)
	f.now = f.now.Add(301 * time.Second)

	rec, _, _ := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "pairing_expired_or_used")
	_, ok, _ := f.trust.Get(f.source.ID.String())
	assert.False(t, ok)
}

func TestPairing_should_Return403_When_NoOfferExistsForHello(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)

	rec, _, _ := f.post(t, map[string]string{"phase": "hello"})

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "pairing_expired_or_used")
}

func TestPairing_should_Return426_When_RequestIsV1Signed(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	req := httptest.NewRequest(http.MethodPost, hostclaim.PeerPairPath, bytes.NewReader([]byte(`{"phase":"hello"}`)))
	hostclaim.SignPeerRequest(req.Header, f.source, http.MethodPost, hostclaim.PeerPairPath, f.now)
	rec := httptest.NewRecorder()

	f.handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUpgradeRequired, rec.Code)
}

func TestPairing_should_RejectProof_When_SPubDiffersFromEnrolledKey(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)
	body := f.proveBody(t, offer.Code, h, h.TLSPin)
	body["s_pub"] = seeded(t, 90, "host_01ARZ3NDEKTSV4RRFFQ69G5FAV").PublicKey

	rec, _, _ := f.post(t, body)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	_, ok, _ := f.trust.Get(f.source.ID.String())
	assert.False(t, ok)
}

func TestPairing_should_Return400_When_PhaseUnknownOrBodyMalformed(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	rec, _, _ := f.post(t, map[string]string{"phase": "bogus"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	body := []byte("{not json")
	req := httptest.NewRequest(http.MethodPost, hostclaim.PeerPairPath, bytes.NewReader(body))
	_, err := hostclaim.SignOutgoing(req, f.source, f.target.ID, body, f.now, nil)
	require.NoError(t, err)
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPeerPairRoute_should_BindThePinOfTheServedLeaf_When_ConnectionIsLoopback(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	f.pinSeen = "pin-loopback-leaf"
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)

	h := f.hello(t)
	require.Equal(t, "pin-loopback-leaf", h.TLSPin, "hello reports the leaf served on this connection")
	rec, _, _ := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestPeerPairRoute_should_Reject_When_InitiatorSawADifferentLeafThanTheOneServed(t *testing.T) {
	t.Parallel()
	f := newPairFixture(t)
	offer, err := f.offers.Create(nil, pairNow)
	require.NoError(t, err)
	h := f.hello(t)
	f.pinSeen = "pin-lan-leaf" // the prove arrives on a connection served a different leaf

	rec, _, _ := f.post(t, f.proveBody(t, offer.Code, h, h.TLSPin))

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "pairing_transcript_mismatch")
}
