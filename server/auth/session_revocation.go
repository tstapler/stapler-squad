package auth

import (
	"crypto/sha256"
	"encoding/hex"
)

// RevocationListener is told which sessions were ended on purpose (logout, revocation,
// passkey removal), by a predicate over session ref and RP ID. Expiry is not reported.
type RevocationListener = func(match func(ref, rpID string) bool)

func sessionRef(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SessionRef names a live session without exposing its token.
func (sm *SessionManager) SessionRef(token string) (ref, rpID string, ok bool) {
	info, ok := sm.SessionInfo(token)
	if !ok {
		return "", "", false
	}
	return sessionRef(token), info.RPID, true
}

// OnRevoke registers fn for every later revocation.
func (sm *SessionManager) OnRevoke(fn RevocationListener) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.revocationListeners = append(sm.revocationListeners, fn)
}

// notifyRevoked must be called without sm.mu held.
func (sm *SessionManager) notifyRevoked(match func(ref, rpID string) bool) {
	sm.mu.Lock()
	listeners := sm.revocationListeners
	sm.mu.Unlock()
	for _, fn := range listeners {
		fn(match)
	}
}
