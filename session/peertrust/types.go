// Package peertrust holds the operator's approval decisions about enrolled peers. Trust is
// kept apart from the TOFU key pin in the host registry: enrolment is open to anyone who can
// reach the port, so only an operator action through a channel an HTTP caller lacks (the
// peer CLI or a hand edit of the trust file) moves a peer to approved.
package peertrust

import (
	"errors"
	"time"
)

// TrustState is the operator's decision about a peer.
type TrustState string

// Trust states.
const (
	StatePending  TrustState = "pending"
	StateApproved TrustState = "approved"
	StateRevoked  TrustState = "revoked"
)

// Direction says which way an approval allows moves. Directions are from the local host's view.
type Direction string

// Approval directions.
const (
	DirectionSend    Direction = "send"    // MayMoveToPeer only
	DirectionReceive Direction = "receive" // MayAcceptFromPeer only
	DirectionBoth    Direction = "both"
)

// PeerTrust is one peer's trust record.
type PeerTrust struct {
	HostID    string `json:"host_id"`
	PublicKey []byte `json:"public_key"`
	// TLSPin is the pin the peer last presented; ApprovedPin is the pin recorded at approval.
	TLSPin      string `json:"tls_pin,omitempty"`
	ApprovedPin string `json:"approved_pin,omitempty"`
	DisplayName string `json:"display_name,omitempty"`

	State             TrustState `json:"state"`
	MayMoveToPeer     bool       `json:"may_move_to_peer"`
	MayAcceptFromPeer bool       `json:"may_accept_from_peer"`
	// IdentityChanged is set when the peer later presents a different key or pin than the one
	// pinned or approved; the gate blocks the peer until the operator approves it again.
	IdentityChanged bool `json:"identity_changed,omitempty"`

	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ApprovedAt  time.Time `json:"approved_at,omitempty"`
}

// Fingerprint is the full SHA-256 fingerprint of the peer's key.
func (p PeerTrust) Fingerprint() Fingerprint { return FingerprintOf(p.PublicKey) }

// ObserveInput is what a peer presented when it enrolled or re-advertised.
type ObserveInput struct {
	HostID      string
	PublicKey   []byte
	TLSPin      string
	DisplayName string
}

// Errors returned by the store.
var (
	ErrUnknownPeer         = errors.New("peertrust: unknown peer")
	ErrFingerprintMismatch = errors.New("peertrust: typed fingerprint does not match the pending peer")
	ErrKeyConflict         = errors.New("peertrust: host is pinned to a different key")
)
