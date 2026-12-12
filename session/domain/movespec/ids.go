// Package movespec holds the closed value types of the session-move protocol:
// identifiers, phases, the pure transition table, the bundle projection and the
// signed activation grant. It imports only the standard library so the types can
// be shared by the bundle, store and service leaves without a dependency cycle.
package movespec

import (
	"fmt"
	"io"
	"regexp"
	"time"
)

// crockford is the ULID alphabet (no I, L, O, U).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	moveIDPattern = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
	hostIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// MoveID identifies one move attempt. It is a ULID minted on the source.
type MoveID string

// ParseMoveID validates a ULID string.
func ParseMoveID(s string) (MoveID, error) {
	if !moveIDPattern.MatchString(s) {
		return "", ErrInvalidMoveID
	}
	return MoveID(s), nil
}

// MintMoveID builds a ULID from the clock reading and 10 random bytes from entropy.
// Both are parameters so tests stay deterministic.
func MintMoveID(now time.Time, entropy io.Reader) (MoveID, error) {
	var raw [16]byte
	ms := uint64(now.UnixMilli())
	for i := 5; i >= 0; i-- {
		raw[i] = byte(ms)
		ms >>= 8
	}
	if _, err := io.ReadFull(entropy, raw[6:]); err != nil {
		return "", fmt.Errorf("mint move id: %w", err)
	}
	return MoveID(encodeULID(raw)), nil
}

// encodeULID writes 128 bits as 26 Crockford base32 characters: a 130-bit big-endian
// number whose two leading bits are zero.
func encodeULID(b [16]byte) string {
	out := make([]byte, 26)
	for i := range out {
		var v byte
		for k := 0; k < 5; k++ {
			pos := 5*i + k - 2 // bit position in the 128-bit value, negative = leading zero pad
			v <<= 1
			if pos >= 0 && b[pos/8]&(0x80>>(pos%8)) != 0 {
				v |= 1
			}
		}
		out[i] = crockford[v]
	}
	return string(out)
}

// String returns the ULID text.
func (m MoveID) String() string { return string(m) }

// Epoch is the per-session ownership generation. It is bumped only at the commit
// point and by a forced takeover, and is always persisted.
type Epoch uint64

// Next returns the following epoch.
func (e Epoch) Next() Epoch { return e + 1 }

// HostID names one stapler-squad host in a federation.
type HostID string

// ParseHostID validates a host identifier.
func ParseHostID(s string) (HostID, error) {
	if !hostIDPattern.MatchString(s) {
		return "", ErrInvalidHostID
	}
	return HostID(s), nil
}

// String returns the host id text.
func (h HostID) String() string { return string(h) }

// SessionUUID is the stapler-squad session identifier (lower-case canonical form).
type SessionUUID string

// ParseSessionUUID validates a canonical lower-case UUID.
func ParseSessionUUID(s string) (SessionUUID, error) {
	if !uuidPattern.MatchString(s) {
		return "", ErrInvalidSessionUUID
	}
	return SessionUUID(s), nil
}

// String returns the uuid text.
func (u SessionUUID) String() string { return string(u) }
