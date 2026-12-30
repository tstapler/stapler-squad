package auth

import (
	"encoding/json"
	"github.com/tstapler/stapler-squad/server/middleware"
	"net/http"
	"strings"
	"time"
)

// Login method names reported in /auth/status login_methods.
const (
	loginMethodLocalCode = "local_code"
	loginMethodPasskey   = "passkey"
)

// AuthInfo describes an authenticated credential for status reporting.
// HasExpiry is false for credentials that never expire (the raw local token).
type AuthInfo struct {
	Method    AuthMethod
	ExpiresAt time.Time
	HasExpiry bool
}

// Authenticator resolves a presented token to its AuthInfo. It is the narrow
// seam the status decorator needs; SessionManager and LocalValidator implement it.
type Authenticator interface {
	Authenticate(token string) (AuthInfo, bool)
}

// Authenticate reports the derived method and expiry of a live stored session.
func (sm *SessionManager) Authenticate(token string) (AuthInfo, bool) {
	info, ok := sm.SessionInfo(token)
	if !ok {
		return AuthInfo{}, false
	}
	return AuthInfo{Method: info.Method.AuthMethod(), ExpiresAt: info.ExpiresAt, HasExpiry: true}, true
}

// SessionStatus is the /auth/status body: the four base keys every handler
// fills, plus keys added by the shared decorator.
type SessionStatus struct {
	// OwnerSignedIn is set on an open server only: whether owner-only actions will be accepted.
	OwnerSignedIn  bool `json:"owner_signed_in,omitempty"`
	AuthEnabled    bool `json:"auth_enabled"`
	HasCredentials bool `json:"has_credentials"`
	Authenticated  bool `json:"authenticated"`
	SetupActive    bool `json:"setup_active"`

	Method           AuthMethod `json:"method,omitempty"`
	ExpiresAt        string     `json:"expires_at,omitempty"`
	ExpiresInSeconds *int64     `json:"expires_in_seconds,omitempty"`

	// PasskeyRPID is the proxy RP ID the authenticated caller is on; omitted for
	// anonymous callers, LAN addresses and servers without the proxy gate.
	PasskeyRPID string `json:"passkey_rp_id,omitempty"`

	LoginMethods         []string `json:"login_methods"`
	LocalTokenHeaderHint string   `json:"local_token_header_hint,omitempty"`
}

// decorateWithCookieSession adds method and expiry when a cs_auth cookie
// authenticates (cookie-only: a Bearer token never gets them). With several
// cs_auth cookies the first one that validates wins; that is intentional and
// matches A3's all-cookies middleware change (Story 1.1.7a).
func (s *SessionStatus) decorateWithCookieSession(r *http.Request, a Authenticator, now time.Time) {
	for _, token := range presentedSessionTokens(r) {
		info, ok := a.Authenticate(token)
		if !ok {
			continue
		}
		s.Authenticated = true
		s.Method = info.Method
		if info.HasExpiry {
			s.ExpiresAt = info.ExpiresAt.UTC().Format(time.RFC3339)
			secs := secondsUntil(info.ExpiresAt, now)
			s.ExpiresInSeconds = &secs
		}
		return
	}
}

// secondsUntil is ceil(end-now) in whole seconds, never negative.
func secondsUntil(end, now time.Time) int64 {
	d := end.Sub(now)
	if d <= 0 {
		return 0
	}
	secs := int64(d / time.Second)
	if d%time.Second != 0 {
		secs++
	}
	return secs
}

// setOwnerSignIn reports, on a server that lets anyone in, whether this browser may do
// owner-only actions and where to read the token that signs it in.
func (s *SessionStatus) setOwnerSignIn(r *http.Request, sessions *SessionManager, headerHint string) {
	s.OwnerSignedIn = sessions != nil && middleware.HasOwnerSession(r, sessions.ValidateAuthSession)
	s.LocalTokenHeaderHint = headerHint
}

// setLoginMethods records which methods work on this server. The header hint is
// only ever emitted when token login is one of them.
func (s *SessionStatus) setLoginMethods(methods []string, headerHint string) {
	if methods == nil {
		methods = []string{}
	}
	s.LoginMethods = methods
	for _, m := range methods {
		if m == loginMethodLocalCode {
			s.LocalTokenHeaderHint = headerHint
			return
		}
	}
}

// writeStatus sends s as uncacheable JSON that varies by cookie and Authorization.
func writeStatus(w http.ResponseWriter, s SessionStatus) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Cookie")
	w.Header().Add("Vary", "Authorization")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s) //nolint:errcheck
}

// HeaderHint turns the absolute path of the local token header file into the
// home-relative hint shown on the login page. It returns "" unless the path is
// under home, has no "..", and uses only [A-Za-z0-9._/-].
func HeaderHint(headerPath, home string) string {
	home = strings.TrimRight(home, "/")
	if home == "" { // empty, or "/" which would make every absolute path look home-relative
		return ""
	}
	rel, ok := strings.CutPrefix(headerPath, home+"/")
	if !ok || rel == "" || strings.Contains(rel, "..") {
		return ""
	}
	for _, c := range rel {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '/', c == '-':
		default:
			return ""
		}
	}
	return rel
}

// WithHeaderHint sets the local_token_header_hint value for RegisterRoutes.
func WithHeaderHint(hint string) RouteOption {
	return func(h *httpHandlers) { h.headerHint = hint }
}

// WithLoginHeaderHint is the LocalLogin counterpart of WithHeaderHint.
func WithLoginHeaderHint(hint string) LocalLoginOption {
	return func(l *LocalLogin) { l.headerHint = hint }
}
