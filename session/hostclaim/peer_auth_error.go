package hostclaim

import "net/http"

// Bounded reason labels for peer_signature_rejected_total{reason} and the HTTP answer.
const (
	ReasonSkew          = "skew"
	ReasonAudience      = "audience"
	ReasonReplayedNonce = "replayed_nonce"
	ReasonUntrusted     = "untrusted"
	ReasonDirection     = "direction"
	ReasonBodyMismatch  = "body_mismatch"
	ReasonDowngrade     = "downgrade"
	ReasonBadSignature  = "bad_signature"
	ReasonMalformed     = "malformed"
	ReasonNotEnrolled   = "not_enrolled"
)

// PeerAuthError is a rejected peer request: Reason is the metric label, Status the HTTP
// answer and Message the operator-facing sentence.
type PeerAuthError struct {
	Reason  string
	Status  int
	Message string
}

func (e *PeerAuthError) Error() string { return e.Reason + ": " + e.Message }

func newPeerAuthError(reason string, status int, msg string) *PeerAuthError {
	return &PeerAuthError{Reason: reason, Status: status, Message: msg}
}

// TrustGate answers whether an enrolled host may send move traffic to this one. The
// operator-approval store (session/peertrust) satisfies it. A nil gate denies.
type TrustGate interface {
	// AllowAcceptFrom reports whether from is approved to send to this host; when it is not,
	// reason is ReasonUntrusted or ReasonDirection.
	AllowAcceptFrom(from HostID) (allowed bool, reason string)
}

func statusForReason(reason string) int {
	switch reason {
	case ReasonUntrusted, ReasonDirection, ReasonAudience:
		return http.StatusForbidden
	case ReasonDowngrade:
		return http.StatusUpgradeRequired
	case ReasonBodyMismatch, ReasonMalformed:
		return http.StatusBadRequest
	default:
		return http.StatusUnauthorized
	}
}
