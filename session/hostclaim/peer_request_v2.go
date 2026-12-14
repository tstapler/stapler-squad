package hostclaim

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// Headers added by peer-request-v2 beside the three the v1 request already carries.
const (
	SigVersionHeader      = "X-Peer-Sig-Version"
	PeerNonceHeader       = "X-Peer-Nonce"
	PeerBodySHA256Header  = "X-Peer-Body-SHA256"
	PeerAudienceHeader    = "X-Peer-Audience"
	PeerResponseSigHeader = "X-Peer-Resp-Sig"

	// peerRequestV2Tag domain-separates v2 signatures from v1 and from every other signed payload.
	peerRequestV2Tag = "peer-request-v2\n"
)

// PeerRequestV2 is the signed content of one peer request. BodySHA256 is the lowercase hex
// digest the signature covers: SignRequestV2 fills it from Body, and a verifier takes it
// from the X-Peer-Body-SHA256 header so stage 1 never reads the body.
type PeerRequestV2 struct {
	Method, Path, Query, Timestamp, Nonce, Audience string
	BodySHA256                                      string
	Body                                            []byte
}

// HashBody returns the lowercase hex SHA-256 of body.
func HashBody(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// CanonicalQuery sorts a raw query's pairs by key then value and re-encodes them, so two
// spellings of one query sign identically. It is idempotent.
func CanonicalQuery(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", fmt.Errorf("canonical query: %w", err)
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		vs := append([]string(nil), values[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(url.QueryEscape(k))
			b.WriteByte('=')
			b.WriteString(url.QueryEscape(v))
		}
	}
	return b.String(), nil
}

// canonical returns the signed bytes. Every field is newline-delimited after a fixed tag;
// none of the fields can contain a newline (the receiver rejects control characters in the
// header-supplied ones), so no two distinct requests share an encoding.
func (r PeerRequestV2) canonical() []byte {
	hash := r.BodySHA256
	if hash == "" {
		hash = HashBody(r.Body)
	}
	return []byte(peerRequestV2Tag + r.Method + "\n" + r.Path + "\n" + r.Query + "\n" +
		r.Timestamp + "\n" + r.Nonce + "\n" + r.Audience + "\n" + hash)
}

// SignRequestV2 sets r.BodySHA256 from r.Body when empty and returns the Ed25519 signature
// over the canonical bytes. r.Query must already be canonical.
func SignRequestV2(identity HostIdentity, r *PeerRequestV2) []byte {
	if r.BodySHA256 == "" {
		r.BodySHA256 = HashBody(r.Body)
	}
	return identity.Sign(r.canonical())
}

// VerifyRequestV2 checks the signature over the claimed body hash (bad_signature), then
// that Body hashes to it (body_mismatch). Stage-1 verification of an inbound request passes
// a nil Body and skips the second step.
func VerifyRequestV2(pub ed25519.PublicKey, r PeerRequestV2, sig []byte) error {
	if r.BodySHA256 == "" {
		r.BodySHA256 = HashBody(r.Body)
	}
	if !VerifyAdvertisement(pub, r.canonical(), sig) {
		return newPeerAuthError(ReasonBadSignature, statusForReason(ReasonBadSignature), "signature does not verify")
	}
	if r.Body != nil && HashBody(r.Body) != r.BodySHA256 {
		return newPeerAuthError(ReasonBodyMismatch, statusForReason(ReasonBodyMismatch), "body does not match the signed hash")
	}
	return nil
}
