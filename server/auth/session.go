package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	// sessionTokenLength is the number of random bytes for auth tokens and
	// WebAuthn ceremony session IDs.
	sessionTokenLength = 32

	// authTokenTTL is how long an authenticated session lasts.
	authTokenTTL = 30 * 24 * time.Hour

	// proxySessionTTL is how long a passkey session minted on a proxy origin
	// lasts; shorter than authTokenTTL because that origin is reachable by anyone
	// the proxy admits.
	proxySessionTTL = 12 * time.Hour

	// ceremonySessionTTL is how long a WebAuthn ceremony (register/login) is
	// valid. Must be long enough for the user to complete the browser flow.
	ceremonySessionTTL = 5 * time.Minute

	// AuthCookieName is the name of the HTTP session cookie.
	AuthCookieName = "cs_auth"
)

// SessionManager manages two distinct token spaces:
//  1. WebAuthn ceremony sessions (short-lived, indexed by a random key stored
//     in the browser session storage during the ceremony).
//  2. Authenticated sessions (long-lived, persisted to disk so they survive
//     server restarts).
type SessionManager struct {
	revocationListeners []RevocationListener // +checklocks:mu
	mu                  sync.Mutex
	ceremonies          map[string]*ceremony    // key → ceremony session
	authSessions        map[string]*authSession // sessionRef(token) → auth session
	hashTokens          bool                    // new sessions are stored by hash; raw records are not loaded
	droppedRefs         map[string]bool         // raw sessions dropped at load, replayed to revocation listeners
	sessionsPath        string                  // file path for persistence; empty = in-memory only
	stopCleanup         chan struct{}           // closed by Close to stop the cleanup goroutine
	closeOnce           sync.Once
	now                 func() time.Time // injected clock; defaults to the wall clock
	metrics             *authMetrics     // nil = no counters
}

// SessionManagerOption customizes NewSessionManager.
type SessionManagerOption func(*SessionManager)

// WithClock replaces the wall clock, so expiry is deterministic in tests.
func WithClock(now func() time.Time) SessionManagerOption {
	return func(sm *SessionManager) { sm.now = now }
}

// WithTokenHashing stores new sessions by the hash of their token and drops the
// stored raw-token sessions at load, so those sign in again. Sessions stored by
// hash load either way.
func WithTokenHashing(on bool) SessionManagerOption {
	return func(sm *SessionManager) { sm.hashTokens = on }
}

type ceremony struct {
	data      webauthn.SessionData
	expiresAt time.Time
	kind      ceremonyKind
	// rpID is the serving RP ID the ceremony began on ("" for the LAN RP IDs); a
	// finish on another RP ID is refused, see Handler.FinishLogin.
	rpID string
}

type ceremonyKind int

const (
	ceremonyRegister ceremonyKind = iota
	ceremonyLogin
)

// SessionMethod is how a stored session was created. The zero value marks a
// legacy row written before the field existed.
type SessionMethod string

const (
	// SessionMethodLegacy is the zero value: a row with no or an unrecognised method.
	SessionMethodLegacy SessionMethod = ""
	// SessionMethodLocalCode is a session minted by the one-time-code exchange.
	SessionMethodLocalCode SessionMethod = "local_code"
	// SessionMethodPasskey is a session minted by a WebAuthn ceremony.
	SessionMethodPasskey SessionMethod = "passkey"
)

// UnmarshalJSON maps any unrecognised string to the legacy zero value so a
// hand-edited or future-version file still loads.
func (m *SessionMethod) UnmarshalJSON(b []byte) error {
	var raw string
	if err := json.Unmarshal(b, &raw); err != nil {
		*m = SessionMethodLegacy
		return nil //nolint:nilerr // a malformed method must not discard the session
	}
	switch SessionMethod(raw) {
	case SessionMethodLocalCode, SessionMethodPasskey:
		*m = SessionMethod(raw)
	default:
		*m = SessionMethodLegacy
	}
	return nil
}

// AuthMethod is the status-level, derived view of how a caller authenticated.
// It is a superset of SessionMethod and is never stored.
type AuthMethod string

const (
	AuthMethodLocalCode AuthMethod = "local_code"
	AuthMethodPasskey   AuthMethod = "passkey"
	// AuthMethodToken is the raw local API token presented as a cookie (no expiry).
	AuthMethodToken AuthMethod = "token"
	// AuthMethodUnknown is a legacy session row with no recorded method.
	AuthMethodUnknown AuthMethod = "unknown"
)

// AuthMethod converts a stored method to its derived form; legacy becomes unknown.
func (m SessionMethod) AuthMethod() AuthMethod {
	switch m {
	case SessionMethodLocalCode:
		return AuthMethodLocalCode
	case SessionMethodPasskey:
		return AuthMethodPasskey
	default:
		return AuthMethodUnknown
	}
}

// SessionInfo describes a live session for status reporting.
type SessionInfo struct {
	// RPID is the proxy RP ID the session was minted on; "" for LAN and legacy sessions.
	RPID      string
	Method    SessionMethod
	CreatedAt time.Time
	ExpiresAt time.Time
}

type authSession struct {
	// Exactly one of Token and TokenHash is set.
	Token     string        `json:"token,omitempty"`
	TokenHash string        `json:"token_hash,omitempty"`
	Method    SessionMethod `json:"method,omitempty"`
	// RPID confines the session to one proxy origin; absent in every record
	// written before the field existed, which therefore load as LAN class.
	RPID      string    `json:"rp_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// NewSessionManager creates a SessionManager. If sessionsPath is non-empty,
// auth sessions are loaded from and persisted to that file so they survive
// server restarts (user stays logged in across rebuilds).
func NewSessionManager(sessionsPath string, opts ...SessionManagerOption) *SessionManager {
	sm := &SessionManager{
		ceremonies:   make(map[string]*ceremony),
		authSessions: make(map[string]*authSession),
		sessionsPath: sessionsPath,
		stopCleanup:  make(chan struct{}),
		now:          time.Now,
	}
	for _, o := range opts {
		o(sm)
	}
	if sessionsPath != "" {
		sm.loadFromDisk()
	}
	go sm.cleanup()
	return sm
}

// persistedSessions is the JSON format used on disk.
type persistedSessions struct {
	Sessions []*authSession `json:"sessions"`
	// Hashed is a separate key so a binary that predates it ignores these rows
	// instead of loading them under an empty token.
	Hashed []*authSession `json:"hashed_sessions,omitempty"`
}

// loadFromDisk restores auth sessions from disk, ignoring already-expired ones.
func (sm *SessionManager) loadFromDisk() {
	data, err := os.ReadFile(sm.sessionsPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Warn("auth: failed to read sessions file", "err", err)
		}
		return
	}
	var p persistedSessions
	if err := json.Unmarshal(data, &p); err != nil {
		log.Warn("auth: failed to parse sessions file", "err", err)
		return
	}
	now := sm.now()
	add := func(key string, s *authSession) {
		if now.Before(s.ExpiresAt) {
			sm.authSessions[key] = s
		}
	}
	for _, s := range p.Hashed {
		if s.TokenHash != "" {
			add(s.TokenHash, s)
		}
	}
	for _, s := range p.Sessions {
		switch {
		case s.Token == "":
		case sm.hashTokens:
			if now.Before(s.ExpiresAt) {
				if sm.droppedRefs == nil {
					sm.droppedRefs = make(map[string]bool)
				}
				sm.droppedRefs[sessionRef(s.Token)] = true
			}
		default:
			add(sessionRef(s.Token), s)
		}
	}
	log.Info("auth: loaded active sessions from disk", "count", len(sm.authSessions))
	if dropped := len(sm.droppedRefs); dropped > 0 {
		log.Info("auth: dropped sessions stored with a raw token; they must sign in again", "count", dropped)
		sm.saveToDisk()
	}
}

// saveToDisk writes all non-expired auth sessions to disk.
// Must be called with sm.mu held.
func (sm *SessionManager) saveToDisk() {
	if sm.sessionsPath == "" {
		return
	}
	now := sm.now()
	var p persistedSessions
	for _, s := range sm.authSessions {
		switch {
		case !now.Before(s.ExpiresAt):
		case s.TokenHash != "":
			p.Hashed = append(p.Hashed, s)
		default:
			p.Sessions = append(p.Sessions, s)
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		log.Warn("auth: failed to marshal sessions", "err", err)
		return
	}
	if err := os.WriteFile(sm.sessionsPath, data, 0600); err != nil {
		log.Warn("auth: failed to write sessions file", "err", err)
	}
}

// StoreCeremony stores the WebAuthn session data for an in-progress ceremony
// and returns a random key the client must echo back.
func (sm *SessionManager) StoreCeremony(kind ceremonyKind, data webauthn.SessionData) (string, error) {
	return sm.StoreCeremonyForRP(kind, data, "")
}

// StoreCeremonyForRP is StoreCeremony recording the RP ID the ceremony began on.
func (sm *SessionManager) StoreCeremonyForRP(kind ceremonyKind, data webauthn.SessionData, rpID string) (string, error) {
	key, err := randomHex(sessionTokenLength)
	if err != nil {
		return "", err
	}

	sm.mu.Lock()
	defer sm.mu.Unlock()

	sm.ceremonies[key] = &ceremony{
		data:      data,
		expiresAt: sm.now().Add(ceremonySessionTTL),
		kind:      kind,
		rpID:      rpID,
	}
	return key, nil
}

// GetCeremony retrieves and removes the ceremony session data for the given key.
// Returns false if not found or expired.
func (sm *SessionManager) GetCeremony(key string) (webauthn.SessionData, bool) {
	c, err := sm.takeCeremony(key, func(*ceremony) error { return nil })
	if err != nil {
		return webauthn.SessionData{}, false
	}
	return c.data, true
}

var (
	errCeremonyNotFound     = errors.New("ceremony session not found or expired")
	errCeremonyKindMismatch = errors.New("ceremony is not of the expected kind")
)

// TakeCeremony retrieves and removes the ceremony for key when it is of the given
// kind and began on rpID. A ceremony of another kind or RP ID is left in place, so
// a misdirected request cannot burn the legitimate client's ceremony.
func (sm *SessionManager) TakeCeremony(key string, kind ceremonyKind, rpID string) (webauthn.SessionData, error) {
	c, err := sm.takeCeremony(key, func(c *ceremony) error {
		if c.kind != kind {
			return errCeremonyKindMismatch
		}
		if c.rpID != rpID {
			return errCeremonyRPMismatch
		}
		return nil
	})
	if err != nil {
		return webauthn.SessionData{}, err
	}
	return c.data, nil
}

// takeCeremony removes and returns the live ceremony for key if accept allows it;
// a refused ceremony stays stored.
func (sm *SessionManager) takeCeremony(key string, accept func(*ceremony) error) (*ceremony, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	c, found := sm.ceremonies[key]
	if !found || sm.now().After(c.expiresAt) {
		delete(sm.ceremonies, key)
		return nil, errCeremonyNotFound
	}
	if err := accept(c); err != nil {
		return nil, err
	}
	delete(sm.ceremonies, key)
	return c, nil
}

// CreateAuthSession issues a new authenticated session token with the default TTL.
func (sm *SessionManager) CreateAuthSession(method SessionMethod) (string, error) {
	return sm.CreateAuthSessionTTL(authTokenTTL, method)
}

// CreateAuthSessionTTL issues a session token that expires after ttl and records
// how it was created. method is a SessionMethod, not an AuthMethod, so the
// derived-only values (token, unknown) cannot be stored without an explicit conversion.
func (sm *SessionManager) CreateAuthSessionTTL(ttl time.Duration, method SessionMethod) (string, error) {
	return sm.CreateAuthSessionRP(ttl, method, "")
}

// CreateAuthSessionRP is CreateAuthSessionTTL for a session confined to the
// proxy origin rpID; "" is the LAN class.
func (sm *SessionManager) CreateAuthSessionRP(ttl time.Duration, method SessionMethod, rpID string) (string, error) {
	token, err := randomHex(sessionTokenLength)
	if err != nil {
		return "", err
	}

	now := sm.now()
	sm.mu.Lock()
	defer sm.mu.Unlock()

	key := sessionRef(token)
	s := &authSession{
		Method:    method,
		RPID:      rpID,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}
	if sm.hashTokens {
		s.TokenHash = key
	} else {
		s.Token = token
	}
	sm.authSessions[key] = s
	sm.saveToDisk()
	return token, nil
}

// ValidateAuthSession returns true if the token is valid and not expired.
func (sm *SessionManager) ValidateAuthSession(token string) bool {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	key := sessionRef(token)
	s, ok := sm.authSessions[key]
	if !ok {
		return false
	}
	if sm.now().After(s.ExpiresAt) {
		sm.expireLocked(key, s)
		return false
	}
	return true
}

// SessionInfo returns the method and lifetime of a live session. Expired or
// revoked tokens return false.
func (sm *SessionManager) SessionInfo(token string) (SessionInfo, bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	key := sessionRef(token)
	s, ok := sm.authSessions[key]
	if !ok {
		return SessionInfo{}, false
	}
	if sm.now().After(s.ExpiresAt) {
		sm.expireLocked(key, s)
		return SessionInfo{}, false
	}
	return SessionInfo{RPID: s.RPID, Method: s.Method, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}, true
}

// expireLocked removes an expired session and counts it; the caller holds sm.mu. It is the only
// expiry removal point, so each session is counted once however it is found.
func (sm *SessionManager) expireLocked(key string, s *authSession) {
	delete(sm.authSessions, key)
	sm.metrics.recordExpired(s.Method)
	log.Info("auth_session_expired", "method", methodLabel(s.Method))
}

// RevokeAuthSession invalidates a specific session token (logout).
func (sm *SessionManager) RevokeAuthSession(token string) {
	// Reported even when already expired: a logout still ends what that sign-in registered.
	want := sessionRef(token)
	defer sm.notifyRevoked(func(ref, _ string) bool { return ref == want })
	sm.mu.Lock()
	defer sm.mu.Unlock()
	delete(sm.authSessions, want)
	sm.saveToDisk()
}

// RevokeAllSessions invalidates all authenticated sessions (force re-auth).
func (sm *SessionManager) RevokeAllSessions() {
	defer sm.notifyRevoked(func(_, _ string) bool { return true })
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.authSessions = make(map[string]*authSession)
	sm.saveToDisk()
}

// RevokeSessionsForRP invalidates every session confined to the proxy origin
// rpID, leaving every other origin's sessions alone. An empty rpID does nothing:
// the LAN class has its own, explicit RevokeLANSessions.
func (sm *SessionManager) RevokeSessionsForRP(rpID string) {
	if rpID == "" {
		return
	}
	sm.revokeWhere(func(s *authSession) bool { return s.RPID == rpID })
	sm.notifyRevoked(func(_, id string) bool { return id == rpID })
}

// RevokeLANSessions invalidates every LAN-class session (no RP ID, including
// legacy ones), leaving the sessions confined to a proxy origin alone.
func (sm *SessionManager) RevokeLANSessions() {
	sm.revokeWhere(func(s *authSession) bool { return s.RPID == "" })
	sm.notifyRevoked(func(_, id string) bool { return id == "" })
}

func (sm *SessionManager) revokeWhere(match func(*authSession) bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for tok, s := range sm.authSessions {
		if match(s) {
			delete(sm.authSessions, tok)
		}
	}
	sm.saveToDisk()
}

// AuthTokenTTL returns the authentication token TTL for use in cookie Max-Age.
func AuthTokenTTL() time.Duration {
	return authTokenTTL
}

// cleanup periodically removes expired entries.
func (sm *SessionManager) cleanup() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-sm.stopCleanup:
			return
		case <-ticker.C:
			sm.removeExpired()
		}
	}
}

// removeExpired deletes expired ceremonies/auth sessions and persists the result.
func (sm *SessionManager) removeExpired() {
	now := sm.now()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for k, c := range sm.ceremonies {
		if now.After(c.expiresAt) {
			delete(sm.ceremonies, k)
		}
	}
	for k, s := range sm.authSessions {
		if now.After(s.ExpiresAt) {
			sm.expireLocked(k, s)
		}
	}
	sm.saveToDisk()
}

// Close stops the background cleanup goroutine. Safe to call more than once
// or concurrently -- guarded by closeOnce so a second call is a no-op instead
// of a double-close panic. Production callers hold a SessionManager for the
// process lifetime and never call this, but tests that construct many
// short-lived SessionManagers in the same binary need it to avoid leaking one
// ticker-driven goroutine per instance (caught by goleak in a sibling
// package's tests).
func (sm *SessionManager) Close() {
	sm.closeOnce.Do(func() { close(sm.stopCleanup) })
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
