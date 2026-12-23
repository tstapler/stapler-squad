package hostclaim

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/peer_request_v2_golden.json")

const (
	srcHostID = "host_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	tgtHostID = "host_01BX5ZZKBKACTAV9WEVGEMMVRZ"
)

func fixedIdentity(t *testing.T, id string, seedByte byte) HostIdentity {
	t.Helper()
	hid, err := ParseHostID(id)
	require.NoError(t, err)
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = seedByte + byte(i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return HostIdentity{ID: hid, PublicKey: priv.Public().(ed25519.PublicKey), PrivateKey: priv}
}

func exampleRequest() PeerRequestV2 {
	return PeerRequestV2{
		Method: "POST", Path: "/internal/session-move/chunk", Query: "move_id=01JEXAMPLEMOVE&offset=0",
		Timestamp: "2026-12-10T10:00:00Z", Nonce: "AAAAAAAAAAAAAAAAAAAAAA==", Audience: tgtHostID, Body: []byte("hello"),
	}
}

func TestVerifyRequestV2_should_ReturnBodyMismatch_When_BodyChangesAfterSigning(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	req := exampleRequest()
	sig := SignRequestV2(id, &req)
	require.NoError(t, VerifyRequestV2(id.PublicKey, req, sig))

	req.Body = []byte("hellp")
	err := VerifyRequestV2(id.PublicKey, req, sig)

	var perr *PeerAuthError
	require.ErrorAs(t, err, &perr)
	assert.Equal(t, ReasonBodyMismatch, perr.Reason)
}

func TestVerifyRequestV2_should_ReturnBadSignature_When_AnySignedFieldChanges(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	mutations := map[string]func(*PeerRequestV2){
		"method":    func(r *PeerRequestV2) { r.Method = "PUT" },
		"path":      func(r *PeerRequestV2) { r.Path = "/internal/session-move/prepare" },
		"query":     func(r *PeerRequestV2) { r.Query = "move_id=01JEXAMPLEMOVE&offset=1" },
		"timestamp": func(r *PeerRequestV2) { r.Timestamp = "2026-12-10T10:00:01Z" },
		"nonce":     func(r *PeerRequestV2) { r.Nonce = "AAAAAAAAAAAAAAAAAAAAAQ==" },
		"audience":  func(r *PeerRequestV2) { r.Audience = srcHostID },
		"bodyhash":  func(r *PeerRequestV2) { r.BodySHA256 = strings.Repeat("0", 64) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			req := exampleRequest()
			sig := SignRequestV2(id, &req)

			mutate(&req)
			err := VerifyRequestV2(id.PublicKey, req, sig)

			var perr *PeerAuthError
			require.ErrorAs(t, err, &perr)
			assert.Equal(t, ReasonBadSignature, perr.Reason)
		})
	}
}

func TestVerifyRequestV2_should_Fail_When_SignedByDifferentKey(t *testing.T) {
	t.Parallel()
	req := exampleRequest()
	sig := SignRequestV2(fixedIdentity(t, srcHostID, 0), &req)

	err := VerifyRequestV2(fixedIdentity(t, srcHostID, 9).PublicKey, req, sig)

	require.Error(t, err)
}

func TestSignRequestV2_should_NotVerifyAsV1_When_SamePathAndTimestamp(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	req := exampleRequest()
	sig := SignRequestV2(id, &req)

	v1 := peerRequestPayload(req.Method, req.Path, req.Timestamp)

	assert.False(t, VerifyAdvertisement(id.PublicKey, v1, sig), "a v2 signature must not satisfy the v1 verifier")
	assert.True(t, VerifyAdvertisement(id.PublicKey, req.canonical(), sig), "control: the v2 canonical bytes do verify")
}

func TestCanonicalQuery(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"", ""},
		{"offset=0&move_id=01JEXAMPLEMOVE", "move_id=01JEXAMPLEMOVE&offset=0"},
		{"b=2&a=1&a=0", "a=0&a=1&b=2"},
		{"q=a%20b", "q=a+b"},
		{"k=%2F", "k=%2F"},
	}
	for _, tc := range tests {
		got, err := CanonicalQuery(tc.in)
		require.NoError(t, err, tc.in)
		assert.Equal(t, tc.want, got, tc.in)
	}
	_, err := CanonicalQuery("a=%zz")
	require.Error(t, err)
}

func FuzzCanonicalQuery(f *testing.F) {
	for _, s := range []string{"", "a=1", "b=2&a=1", "a=%2F&b", "%zz", "a=1;b=2", strings.Repeat("a=1&", 50)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		once, err := CanonicalQuery(in)
		if err != nil {
			return
		}
		twice, err := CanonicalQuery(once)
		require.NoError(t, err)
		require.Equal(t, once, twice, "canonicalization must be idempotent")
	})
}

type goldenVector struct {
	Name         string `json:"name"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	Query        string `json:"query"`
	Timestamp    string `json:"timestamp"`
	Nonce        string `json:"nonce"`
	Audience     string `json:"audience"`
	Body         string `json:"body"`
	CanonicalHex string `json:"canonical_hex"`
	SignatureHex string `json:"signature_hex"`
}

func goldenInputs() []goldenVector {
	return []goldenVector{
		{Name: "chunk", Method: "POST", Path: "/internal/session-move/chunk", Query: "move_id=01JEXAMPLEMOVE&offset=0", Timestamp: "2026-12-10T10:00:00Z", Nonce: "AAAAAAAAAAAAAAAAAAAAAA==", Audience: tgtHostID, Body: "hello"},
		{Name: "empty_body_no_query", Method: "GET", Path: "/internal/session-move/status", Timestamp: "2026-12-10T10:00:00Z", Nonce: "AQEBAQEBAQEBAQEBAQEBAQ==", Audience: tgtHostID},
	}
}

// The golden file pins the v2 wire format: a change to the canonical string or the
// signing key handling fails here before it can strand deployed peers.
func TestPeerRequestV2_should_MatchGoldenVectors(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	vectors := goldenInputs()
	for i := range vectors {
		v := &vectors[i]
		req := PeerRequestV2{Method: v.Method, Path: v.Path, Query: v.Query, Timestamp: v.Timestamp, Nonce: v.Nonce, Audience: v.Audience, Body: []byte(v.Body)}
		sig := SignRequestV2(id, &req)
		v.CanonicalHex = hex.EncodeToString(req.canonical())
		v.SignatureHex = hex.EncodeToString(sig)
	}
	if *updateGolden {
		b, err := json.MarshalIndent(vectors, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("testdata/peer_request_v2_golden.json", append(b, '\n'), 0o644))
	}
	raw, err := os.ReadFile("testdata/peer_request_v2_golden.json")
	require.NoError(t, err)
	var want []goldenVector
	require.NoError(t, json.Unmarshal(raw, &want))
	assert.Equal(t, want, vectors)
}
