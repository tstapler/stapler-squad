package movespec

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// grantDomainTag separates grant signatures from every other signed payload.
const grantDomainTag = "ssq-move-grant-v1"

// DefaultGrantTTL is how long a grant stays valid. The source enforces it against
// its own monotonic clock; the target's wall-clock check is defence in depth.
const DefaultGrantTTL = 15 * time.Minute

// maxGrantBytes bounds an inbound grant before decoding.
const maxGrantBytes = 4 << 10

// ActivationGrant authorises one target to start one imported session at one epoch.
type ActivationGrant struct {
	MoveID       MoveID      `json:"move_id"`
	SessionUUID  SessionUUID `json:"session_uuid"`
	From         HostID      `json:"from"`
	To           HostID      `json:"to"`
	Epoch        Epoch       `json:"epoch"`
	BundleSHA256 string      `json:"bundle_sha256"`
	NotBefore    time.Time   `json:"nbf"`
	Expires      time.Time   `json:"exp"`
}

// SignedGrant is a grant plus the source host's Ed25519 signature over it.
type SignedGrant struct {
	Grant     ActivationGrant `json:"grant"`
	Signature []byte          `json:"signature"`
}

// KeyResolver supplies the pinned public key of a host. The implementation lives
// with the peer registry; this package only declares the port.
type KeyResolver interface {
	PublicKey(HostID) (ed25519.PublicKey, bool)
}

// ActivationToken is proof that a grant verified for this host. Its fields are
// unexported and the only constructor is SignedGrant.Verify, so a caller cannot
// build one; the zero value and nil are invalid.
type ActivationToken struct {
	grant ActivationGrant
	valid bool
}

// Valid reports whether the token came from a successful Verify.
func (t *ActivationToken) Valid() bool { return t != nil && t.valid }

// Require returns ErrNoToken for nil and the zero token.
func (t *ActivationToken) Require() error {
	if !t.Valid() {
		return ErrNoToken
	}
	return nil
}

// Grant returns the verified grant. It is the zero grant for an invalid token.
func (t *ActivationToken) Grant() ActivationGrant {
	if !t.Valid() {
		return ActivationGrant{}
	}
	return t.grant
}

// canonical is the signed byte string: tag, then each field length-prefixed so no
// two distinct grants share an encoding.
func (g ActivationGrant) canonical() []byte {
	var b bytes.Buffer
	writeField := func(s string) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(s)))
		b.Write(n[:])
		b.WriteString(s)
	}
	writeField(grantDomainTag)
	writeField(string(g.MoveID))
	writeField(string(g.SessionUUID))
	writeField(string(g.From))
	writeField(string(g.To))
	writeField(fmt.Sprintf("%d", uint64(g.Epoch)))
	writeField(g.BundleSHA256)
	writeField(g.NotBefore.UTC().Format(time.RFC3339Nano))
	writeField(g.Expires.UTC().Format(time.RFC3339Nano))
	return b.Bytes()
}

// SignGrant signs g with the source host's private key.
func SignGrant(g ActivationGrant, priv ed25519.PrivateKey) SignedGrant {
	return SignedGrant{Grant: g, Signature: ed25519.Sign(priv, g.canonical())}
}

// Verify checks audience, signature and validity window on host self and returns
// the only value activate accepts. The order is audience, signature, time, so a
// well-signed expired grant reports ErrGrantExpired and a tampered one
// ErrBadSignature. skew widens the window on both sides (defence in depth only).
func (s SignedGrant) Verify(self HostID, now time.Time, skew time.Duration, keys KeyResolver) (*ActivationToken, error) {
	g := s.Grant
	if g.To != self {
		return nil, ErrAudienceMismatch
	}
	pub, ok := keys.PublicKey(g.From)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, ErrUnknownSigner
	}
	if len(s.Signature) != ed25519.SignatureSize || !ed25519.Verify(pub, g.canonical(), s.Signature) {
		return nil, ErrBadSignature
	}
	if now.Add(skew).Before(g.NotBefore) {
		return nil, ErrGrantNotYetValid
	}
	if now.Add(-skew).After(g.Expires) {
		return nil, ErrGrantExpired
	}
	return &ActivationToken{grant: g, valid: true}, nil
}

// Marshal encodes the signed grant for the wire.
func (s SignedGrant) Marshal() ([]byte, error) { return json.Marshal(s) }

// UnmarshalSignedGrant strictly decodes a signed grant and validates its identifiers.
func UnmarshalSignedGrant(raw []byte) (SignedGrant, error) {
	var s SignedGrant
	if len(raw) > maxGrantBytes {
		return s, ErrBadSignature
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return SignedGrant{}, fmt.Errorf("%w: %v", ErrBadSignature, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return SignedGrant{}, fmt.Errorf("%w: trailing data", ErrBadSignature)
	}
	g := s.Grant
	if _, err := ParseMoveID(string(g.MoveID)); err != nil {
		return SignedGrant{}, err
	}
	if _, err := ParseSessionUUID(string(g.SessionUUID)); err != nil {
		return SignedGrant{}, err
	}
	if _, err := ParseHostID(string(g.From)); err != nil {
		return SignedGrant{}, err
	}
	if _, err := ParseHostID(string(g.To)); err != nil {
		return SignedGrant{}, err
	}
	return s, nil
}
