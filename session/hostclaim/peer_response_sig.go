package hostclaim

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
)

// ErrBadResponseSignature means a peer response did not verify; the caller must not act on it.
var ErrBadResponseSignature = errors.New("hostclaim: peer response signature invalid")

const peerResponseV2Tag = "peer-response-v2\n"

func responsePayload(requestNonce string, status int, body []byte) []byte {
	return []byte(peerResponseV2Tag + requestNonce + "\n" + strconv.Itoa(status) + "\n" + HashBody(body))
}

// SignResponseV2 signs request_nonce || status || sha256(body) with the responder's key and
// returns the base64 header value, binding the response to the one request it answers.
func SignResponseV2(identity HostIdentity, requestNonce string, status int, body []byte) string {
	return base64.StdEncoding.EncodeToString(identity.Sign(responsePayload(requestNonce, status, body)))
}

// SetResponseSignature sets X-Peer-Resp-Sig on h. Call it with the exact status and body to be written.
func SetResponseSignature(h http.Header, identity HostIdentity, requestNonce string, status int, body []byte) {
	h.Set(PeerResponseSigHeader, SignResponseV2(identity, requestNonce, status, body))
}

// VerifyResponseV2 checks a response signature against the responder's pinned key.
func VerifyResponseV2(pub ed25519.PublicKey, requestNonce string, status int, body []byte, sigHeader string) error {
	sig, err := base64.StdEncoding.DecodeString(sigHeader)
	if err != nil || len(sig) == 0 {
		return ErrBadResponseSignature
	}
	if !VerifyAdvertisement(pub, responsePayload(requestNonce, status, body), sig) {
		return ErrBadResponseSignature
	}
	return nil
}
