package auth

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

const (
	loginCodeTTL = 60 * time.Second
	// localLoginSessionTTL is deliberately short: this cookie is host-scoped, so
	// other localhost:<port> servers receive it, and a stolen copy should age out.
	localLoginSessionTTL = 12 * time.Hour
	// maxPendingLoginCodes bounds memory if something spams the code endpoint.
	maxPendingLoginCodes = 64
)

// LocalValidator accepts passkey sessions and, for non-browser clients, the
// local API token. It implements middleware.AuthValidator.
type LocalValidator struct {
	Sessions *SessionManager
	token    []byte
}

// NewLocalValidator builds a validator for token (non-empty) and sessions (may be nil).
func NewLocalValidator(sessions *SessionManager, token string) *LocalValidator {
	return &LocalValidator{Sessions: sessions, token: []byte(token)}
}

// Authenticate resolves t to the raw local token (method token, no expiry) or a live session.
func (v *LocalValidator) Authenticate(t string) (AuthInfo, bool) {
	if v.isLocalToken(t) {
		return AuthInfo{Method: AuthMethodToken}, true
	}
	if v.Sessions == nil {
		return AuthInfo{}, false
	}
	return v.Sessions.Authenticate(t)
}

// ValidateAuthSession reports whether t is the local API token or a live session.
func (v *LocalValidator) ValidateAuthSession(t string) bool {
	if len(v.token) > 0 && subtle.ConstantTimeCompare([]byte(t), v.token) == 1 {
		return true
	}
	return v.Sessions != nil && v.Sessions.ValidateAuthSession(t)
}

// LocalLogin lets a process holding the local API token open the web UI in a
// browser without ever putting the token (or a long-lived credential) in a URL:
// the token mints a single-use, short-lived code, and the browser exchanges that
// code for a normal session cookie.
type LocalLogin struct {
	validator *LocalValidator
	sessions  *SessionManager

	mu    sync.Mutex
	codes map[string]time.Time
	now   func() time.Time

	listener   ListenerResolver
	headerHint string

	isTrustedProxyHost func(string) bool
	isAllowedOrigin    func(string) bool
	// sessionRPID names the proxy origin a session minted for r is confined to
	// ("" = LAN class); nil means every session is LAN class.
	sessionRPID func(*http.Request) string

	metrics *authMetrics
	// refuseRemote turns both routes away from requests stamped remote.
	refuseRemote bool
}

// WithLoginRefusedOnRemote keeps the local-token sign-in off the remote listener.
func WithLoginRefusedOnRemote() LocalLoginOption {
	return func(l *LocalLogin) { l.refuseRemote = true }
}

// NewLocalLogin builds the code-exchange handlers. sessions must be non-nil.
func NewLocalLogin(sessions *SessionManager, validator *LocalValidator, opts ...LocalLoginOption) *LocalLogin {
	l := &LocalLogin{validator: validator, sessions: sessions, codes: map[string]time.Time{}, now: time.Now, listener: DefaultListenerResolver}
	for _, o := range opts {
		o(l)
	}
	return l
}

// RegisterLocalLoginRoutes registers the code mint and exchange endpoints. With
// withStatus it also registers a minimal /auth/status and /auth/logout for the
// UI; leave it false when RegisterRoutes (remote access) already owns those paths.
func RegisterLocalLoginRoutes(mux *http.ServeMux, l *LocalLogin, withStatus bool) {
	mux.HandleFunc("POST /auth/local-login/code", l.mintCode)
	mux.HandleFunc("GET /auth/local-login", l.exchange)
	if withStatus {
		mux.HandleFunc("GET /auth/status", l.status)
		mux.HandleFunc("POST /auth/logout", l.logout)
	}
}

// RegisterAuthDisabledStatusRoute registers GET /auth/status for a server with no auth at all
// (no remote access, passkeys or local auth), so the UI gets JSON instead of the SPA fallback page.
// owner_signed_in still reports a sign-in session, which owner-only actions need.
func RegisterAuthDisabledStatusRoute(mux *http.ServeMux, sessions *SessionManager, headerHint string) {
	mux.HandleFunc("GET /auth/status", func(w http.ResponseWriter, r *http.Request) {
		st := SessionStatus{Authenticated: true}
		st.setLoginMethods(nil, "")
		st.setOwnerSignIn(r, sessions, headerHint)
		writeStatus(w, st)
	})
}

// status reports auth state to the UI when no passkey subsystem is running.
func (l *LocalLogin) status(w http.ResponseWriter, r *http.Request) {
	st := SessionStatus{AuthEnabled: true}
	if token, err := getAuthToken(r, l.validator.ValidateAuthSession); err == nil {
		st.Authenticated = l.validator.ValidateAuthSession(token)
	}
	st.decorateWithCookieSession(r, l.validator, l.sessions.now())
	st.setLoginMethods([]string{loginMethodLocalCode}, l.headerHint)
	writeStatus(w, st)
}

func (l *LocalLogin) mintCode(w http.ResponseWriter, r *http.Request) {
	if l.refuseRemote && l.listener(r) == ListenerRemote {
		http.NotFound(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || !l.validator.isLocalToken(auth[7:]) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	code, err := randomHex(16)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := l.now()
	l.mu.Lock()
	for c, exp := range l.codes {
		if now.After(exp) {
			delete(l.codes, c)
		}
	}
	if len(l.codes) >= maxPendingLoginCodes {
		l.mu.Unlock()
		http.Error(w, "too many pending codes", http.StatusTooManyRequests)
		return
	}
	l.codes[code] = now.Add(loginCodeTTL)
	l.mu.Unlock()
	log.Info("auth_code_mint", "listener", listenerLabel(l.listener(r)))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code}) //nolint:errcheck
}

func (l *LocalLogin) exchange(w http.ResponseWriter, r *http.Request) {
	// The "GET" mux pattern also routes HEAD; a prefetch must not burn the code.
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if l.refuseRemote && l.listener(r) == ListenerRemote {
		http.NotFound(w, r)
		return
	}
	// The URL carries a one-time code: never leak it through Referer.
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	code := r.URL.Query().Get("code")
	next := safeNextPath(r.URL.Query().Get("next"))
	l.mu.Lock()
	exp, ok := l.codes[code]
	delete(l.codes, code) // single use, valid or not
	l.mu.Unlock()
	if !ok || l.now().After(exp) {
		// One generic outcome for expired, used and unknown codes (no oracle).
		l.metrics.recordLogin(SessionMethodLocalCode, false)
		log.Info("auth_code_exchange", "result", loginResultFail, "listener", listenerLabel(l.listener(r)))
		http.Redirect(w, r, loginErrorLocation(next), http.StatusFound)
		return
	}
	rpID := ""
	if l.sessionRPID != nil {
		rpID = l.sessionRPID(r)
	}
	tok, err := l.sessions.CreateAuthSessionRP(localLoginSessionTTL, SessionMethodLocalCode, rpID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// A fresh sign-in must not leave an older 12h session alive.
	for _, t := range presentedSessionTokens(r) {
		l.sessions.RevokeAuthSession(t)
	}
	attrs := sessionCookieAttrs(r, CookiePolicyLocalCode, l.isTrustedProxyHost, l.listener)
	log.Debug("local login cookie policy", "secure", attrs.Secure, "tls", r.TLS != nil,
		"forwarded_proto", r.Header.Get("X-Forwarded-Proto"), "trusted_host", l.isTrustedProxyHost != nil && l.isTrustedProxyHost(r.Host))
	l.metrics.recordLogin(SessionMethodLocalCode, true)
	log.Info("auth_code_exchange", "result", loginResultOK, "listener", listenerLabel(l.listener(r)))
	c := newSessionCookie(tok, attrs)
	c.MaxAge = int(localLoginSessionTTL.Seconds())
	c.Expires = l.now().Add(localLoginSessionTTL)
	http.SetCookie(w, c)
	http.Redirect(w, r, next, http.StatusFound)
}

// loginErrorLocation is the login page URL for a failed code exchange, keeping
// the validated target so the user lands there after signing in again.
func loginErrorLocation(next string) string {
	q := url.Values{"error": {"invalid_code"}}
	if next != "/" {
		q.Set("next", next)
	}
	return "/login?" + q.Encode()
}

// logout revokes every cs_auth session the request presents and clears the
// cookie. It never revokes a Bearer token, and a raw local-token cookie is only
// cleared. A request that carries an Origin must come from an allowed one.
func (l *LocalLogin) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && (l.isAllowedOrigin == nil || !l.isAllowedOrigin(origin)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	recordLogoutAudit(r, l.sessions, l.listener, l.metrics)
	revokeAndClearCookie(w, r, l.sessions, sessionCookieAttrs(r, CookiePolicyLocalCode, l.isTrustedProxyHost, l.listener), false)
	w.Header().Set("Cache-Control", "no-store")
	jsonResponse(w, map[string]interface{}{"ok": true})
}

func (v *LocalValidator) isLocalToken(t string) bool {
	return len(v.token) > 0 && subtle.ConstantTimeCompare([]byte(t), v.token) == 1
}
