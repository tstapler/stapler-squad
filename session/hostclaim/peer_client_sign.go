package hostclaim

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"time"
)

// SignOutgoing sets every v2 header on req and returns the nonce, which the caller keeps to
// verify the response. The body is hashed here, once; pass the same bytes the request will send.
// entropy is the nonce source (crypto/rand when nil).
func SignOutgoing(req *http.Request, identity HostIdentity, audience HostID, body []byte, at time.Time, entropy io.Reader) (string, error) {
	if entropy == nil {
		entropy = rand.Reader
	}
	var raw [16]byte
	if _, err := io.ReadFull(entropy, raw[:]); err != nil {
		return "", fmt.Errorf("mint nonce: %w", err)
	}
	query, err := CanonicalQuery(req.URL.RawQuery)
	if err != nil {
		return "", err
	}
	signed := PeerRequestV2{
		Method: req.Method, Path: req.URL.Path, Query: query,
		Timestamp: at.UTC().Format(time.RFC3339), Nonce: base64.StdEncoding.EncodeToString(raw[:]),
		Audience: audience.String(), Body: body,
	}
	sig := SignRequestV2(identity, &signed)
	h := req.Header
	if h == nil {
		h = http.Header{}
		req.Header = h
	}
	h.Set(ClaimLookupHostHeader, identity.ID.String())
	h.Set(ClaimLookupTimestampHeader, signed.Timestamp)
	h.Set(ClaimLookupSignatureHeader, base64.StdEncoding.EncodeToString(sig))
	h.Set(SigVersionHeader, "2")
	h.Set(PeerNonceHeader, signed.Nonce)
	h.Set(PeerBodySHA256Header, signed.BodySHA256)
	h.Set(PeerAudienceHeader, signed.Audience)
	return signed.Nonce, nil
}
