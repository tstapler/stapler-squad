package hostclaim

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// V2Config is what a handler wires into AuthorizePeerRequestV2.
type V2Config struct {
	Self         HostID      // this host; a request must name it as audience
	Nonces       *NonceCache // required
	Gate         TrustGate   // nil denies every request
	Policy       SigVersionPolicy
	ProcessStart time.Time     // a stamp before this is rejected, closing the restart replay gap
	MaxSkew      time.Duration // 30 s when zero
	// OnReject is the peer_signature_rejected_total hook, called once per rejected request.
	OnReject func(reason string)
}

// InboundV2 is the part of an HTTP request the verifier needs. Body is wrapped, not read.
type InboundV2 struct {
	Header   http.Header
	Method   string
	Path     string
	RawQuery string
	Body     io.Reader
	Now      time.Time
}

// AuthorizePeerRequestV2 verifies a peer-request-v2 request in two stages. Stage 1 checks
// version policy, enrolment, skew, audience, the signature over the claimed body hash and a
// read-only nonce Peek, reading no body. The trust gate runs next, and only then is the nonce
// committed. The returned BodyVerifier fails at EOF on a body that hashes differently; the
// handler must drain it before committing any effect. AuthorizePeerRequest (v1) is untouched.
func (r *HostRegistry) AuthorizePeerRequestV2(in InboundV2, cfg V2Config) (HostID, *BodyVerifier, error) {
	host, verifier, perr := r.authorizeV2(in, cfg)
	if perr != nil {
		if cfg.OnReject != nil {
			cfg.OnReject(perr.Reason)
		}
		return HostID{}, nil, perr
	}
	return host, verifier, nil
}

func (r *HostRegistry) authorizeV2(in InboundV2, cfg V2Config) (HostID, *BodyVerifier, *PeerAuthError) {
	if perr := cfg.Policy.Check(in.Path, in.Header); perr != nil {
		return HostID{}, nil, perr
	}
	if v, _ := presentedVersion(in.Header); v < 2 {
		return HostID{}, nil, newPeerAuthError(ReasonMalformed, statusForReason(ReasonMalformed), "a v2 verifier was given a v1 request")
	}
	req, host, sig, perr := parseV2Headers(in)
	if perr != nil {
		return HostID{}, nil, perr
	}
	pinned, ok := r.Lookup(host)
	if !ok {
		return HostID{}, nil, newPeerAuthError(ReasonNotEnrolled, statusForReason(ReasonNotEnrolled), "host not enrolled")
	}
	if perr := checkV2Time(req.Timestamp, host, in.Now, cfg); perr != nil {
		return HostID{}, nil, perr
	}
	if req.Audience != cfg.Self.String() {
		return HostID{}, nil, newPeerAuthError(ReasonAudience, statusForReason(ReasonAudience), "request is addressed to another host")
	}
	if err := VerifyRequestV2(pinned.PublicKey, req, sig); err != nil {
		perr, _ := err.(*PeerAuthError)
		return HostID{}, nil, perr
	}
	if cfg.Nonces.Peek(host, req.Nonce, in.Now) {
		return HostID{}, nil, newPeerAuthError(ReasonReplayedNonce, statusForReason(ReasonReplayedNonce), "request nonce was already used")
	}
	if cfg.Gate == nil {
		return HostID{}, nil, newPeerAuthError(ReasonUntrusted, statusForReason(ReasonUntrusted), "peer is not approved")
	}
	if allowed, reason := cfg.Gate.AllowAcceptFrom(host); !allowed {
		if reason != ReasonDirection {
			reason = ReasonUntrusted
		}
		return HostID{}, nil, newPeerAuthError(reason, statusForReason(reason), "peer is not approved for this operation")
	}
	if !cfg.Nonces.Commit(host, req.Nonce, in.Now) {
		return HostID{}, nil, newPeerAuthError(ReasonReplayedNonce, statusForReason(ReasonReplayedNonce), "request nonce was already used")
	}
	return host, NewBodyVerifier(in.Body, req.BodySHA256), nil
}

// parseV2Headers reads and shape-checks the signed fields; header values may not carry
// control characters, so the newline-delimited canonical string stays unambiguous.
func parseV2Headers(in InboundV2) (PeerRequestV2, HostID, []byte, *PeerAuthError) {
	malformed := func(msg string) (PeerRequestV2, HostID, []byte, *PeerAuthError) {
		return PeerRequestV2{}, HostID{}, nil, newPeerAuthError(ReasonMalformed, statusForReason(ReasonMalformed), msg)
	}
	host, err := ParseHostID(in.Header.Get(ClaimLookupHostHeader))
	if err != nil {
		return malformed("missing or malformed host id")
	}
	req := PeerRequestV2{
		Method: in.Method, Path: in.Path,
		Timestamp:  in.Header.Get(ClaimLookupTimestampHeader),
		Nonce:      in.Header.Get(PeerNonceHeader),
		Audience:   in.Header.Get(PeerAudienceHeader),
		BodySHA256: in.Header.Get(PeerBodySHA256Header),
	}
	for _, v := range []string{req.Timestamp, req.Nonce, req.Audience, req.BodySHA256} {
		if v == "" || strings.ContainsAny(v, "\r\n\x00") {
			return malformed("missing or malformed signed header")
		}
	}
	if len(req.BodySHA256) != 64 {
		return malformed("malformed body hash")
	}
	if req.Query, err = CanonicalQuery(in.RawQuery); err != nil {
		return malformed("malformed query")
	}
	sig, err := base64.StdEncoding.DecodeString(in.Header.Get(ClaimLookupSignatureHeader))
	if err != nil || len(sig) == 0 {
		return malformed("malformed signature")
	}
	return req, host, sig, nil
}

func checkV2Time(timestamp string, host HostID, now time.Time, cfg V2Config) *PeerAuthError {
	at, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return newPeerAuthError(ReasonMalformed, statusForReason(ReasonMalformed), "malformed timestamp")
	}
	maxSkew := cfg.MaxSkew
	if maxSkew <= 0 {
		maxSkew = peerRequestMaxSkew
	}
	if skew := now.Sub(at); skew > maxSkew || skew < -maxSkew {
		return newPeerAuthError(ReasonSkew, statusForReason(ReasonSkew), fmt.Sprintf("check the clock on %s", host))
	}
	if !cfg.ProcessStart.IsZero() && at.Before(cfg.ProcessStart) {
		return newPeerAuthError(ReasonSkew, statusForReason(ReasonSkew), "request predates this process start; retry with a fresh signature")
	}
	return nil
}
