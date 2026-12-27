package hostclaim

import (
	"net/http"
	"strconv"
	"strings"
)

const (
	// PeerPairPath is the pairing endpoint; it needs v2 like every move path.
	PeerPairPath = "/internal/peer-pair"
	// SessionMovePathPrefix covers every move endpoint, so a path added later is v2 by default.
	SessionMovePathPrefix = "/internal/session-move/"
)

// SigVersionPolicy maps a peer path to the minimum signature version it accepts, so a
// v1-signed request can never reach a move handler.
type SigVersionPolicy struct {
	exact map[string]int
}

// NewSigVersionPolicy returns a policy over the exact path table. Paths absent from it
// that are not under SessionMovePathPrefix still require v2: an unknown path fails closed.
func NewSigVersionPolicy(exact map[string]int) SigVersionPolicy {
	cp := make(map[string]int, len(exact))
	for k, v := range exact {
		cp[k] = v
	}
	return SigVersionPolicy{exact: cp}
}

// DefaultSigVersionPolicy keeps the read-only federation paths on v1 and everything else on v2.
func DefaultSigVersionPolicy() SigVersionPolicy {
	return NewSigVersionPolicy(map[string]int{
		SessionFederationEndpointPath: 1,
		SessionFederationTerminalPath: 1,
		PeerPairPath:                  2,
	})
}

// MinVersion returns the minimum signature version for path.
func (p SigVersionPolicy) MinVersion(path string) int {
	if strings.HasPrefix(path, SessionMovePathPrefix) {
		return 2
	}
	if v, ok := p.exact[path]; ok {
		return v
	}
	return 2
}

// presentedVersion reads the signature version a request claims: a missing header is v1.
func presentedVersion(h http.Header) (int, bool) {
	raw := h.Get(SigVersionHeader)
	if raw == "" {
		return 1, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > 2 {
		return 0, false
	}
	return v, true
}

// Check returns a downgrade (426) error when h presents a lower version than path requires,
// and a malformed error for an unknown version value. It returns nil when the request may proceed.
func (p SigVersionPolicy) Check(path string, h http.Header) *PeerAuthError {
	got, ok := presentedVersion(h)
	if !ok {
		return newPeerAuthError(ReasonMalformed, statusForReason(ReasonMalformed), "unknown signature version")
	}
	if got < p.MinVersion(path) {
		return newPeerAuthError(ReasonDowngrade, statusForReason(ReasonDowngrade), "this endpoint requires a v2 signed request")
	}
	return nil
}
