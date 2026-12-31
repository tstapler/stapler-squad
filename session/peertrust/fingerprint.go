package peertrust

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

// Fingerprint is SHA-256 of a peer's Ed25519 public key: all 256 bits, never truncated.
type Fingerprint [32]byte

// FingerprintOf returns the fingerprint of key.
func FingerprintOf(key []byte) Fingerprint { return sha256.Sum256(key) }

// Hex returns the 64 lowercase hex digits.
func (f Fingerprint) Hex() string { return hex.EncodeToString(f[:]) }

// Display returns 16 groups of 4 hex digits separated by spaces, the form the operator
// reads from one console and types at the other.
func (f Fingerprint) Display() string {
	h := f.Hex()
	groups := make([]string, 0, 16)
	for i := 0; i < len(h); i += 4 {
		groups = append(groups, h[i:i+4])
	}
	return strings.Join(groups, " ")
}

// Equal compares in constant time.
func (f Fingerprint) Equal(o Fingerprint) bool { return subtle.ConstantTimeCompare(f[:], o[:]) == 1 }

// ParseFingerprint accepts the 64 hex digits with any spacing or case.
func ParseFingerprint(s string) (Fingerprint, error) {
	var fp Fingerprint
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	if len(clean) != 64 {
		return fp, fmt.Errorf("fingerprint must be 64 hex digits, got %d", len(clean))
	}
	b, err := hex.DecodeString(clean)
	if err != nil {
		return fp, fmt.Errorf("fingerprint is not hex: %w", err)
	}
	copy(fp[:], b)
	return fp, nil
}
