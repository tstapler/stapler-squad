package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
)

// RegisterRoutes registers all /auth/* endpoints on mux.
// primaryDomain is the hostname used in the CA download filename so clients
// know which server issued the cert (e.g. "myhost.local").
// remotePort is the HTTPS port used when building invite URLs.
//
// With RequireLocalAuth, /auth/status reports auth as required to every caller
// (see openToCaller).
func RegisterRoutes(mux *http.ServeMux, waHandler *Handler, sessions *SessionManager, store *CredentialStore, setup *SetupManager, invites *InviteManager, tlsCAPath, primaryDomain string, remotePort int, opts ...RouteOption) {
	h := &httpHandlers{
		wa:            waHandler,
		sessions:      sessions,
		store:         store,
		setup:         setup,
		invites:       invites,
		caPath:        tlsCAPath,
		primaryDomain: primaryDomain,
		remotePort:    remotePort,
		listener:      DefaultListenerResolver,
	}
	for _, o := range opts {
		o(h)
	}

	mux.HandleFunc("/auth/status", h.status)
	mux.HandleFunc("/auth/register/begin", h.beginRegistration)
	mux.HandleFunc("/auth/register/finish", h.finishRegistration)
	mux.HandleFunc("/auth/login/begin", h.beginLogin)
	mux.HandleFunc("/auth/login/finish", h.finishLogin)
	mux.HandleFunc("/auth/logout", h.logout)
	mux.HandleFunc("/auth/ca.pem", h.serveCACert)
	mux.HandleFunc("POST /auth/invite/generate", h.generateInvite)
	mux.HandleFunc("GET /auth/credentials", h.listCredentials)
	mux.HandleFunc("POST /auth/credentials/{id}/revoke", h.revokeCredential)

	log.Info("auth: registered /auth/* routes")
}

type httpHandlers struct {
	wa            *Handler
	sessions      *SessionManager
	store         *CredentialStore
	setup         *SetupManager
	invites       *InviteManager
	caPath        string
	primaryDomain string
	remotePort    int
	// requireLocalAuth makes status report the real auth state on every listener, local included.
	requireLocalAuth bool
	listener         ListenerResolver
	headerHint       string
	ownerSignInHint  string
	// isTrustedProxyHost feeds the Secure decision for cookies set or cleared
	// on requests that are not stamped remote.
	isTrustedProxyHost func(string) bool
	metrics            *authMetrics
	// sessionOnlyOnProxy makes passkey registration require a live session on
	// every request not stamped remote; see SessionOnlyOnProxy.
	sessionOnlyOnProxy bool
	// isAllowedOrigin is the server's allowed-origin set (HostGuard's), used by
	// the session-only registration gate's Origin check.
	isAllowedOrigin func(string) bool
}

// RouteOption customizes RegisterRoutes.
type RouteOption func(*httpHandlers)

// RequireLocalAuth makes /auth/status report the real auth state on the local
// listener too, instead of treating every caller it admits as authenticated.
func RequireLocalAuth(on bool) RouteOption {
	return func(h *httpHandlers) { h.requireLocalAuth = on }
}

// WithOwnerSignInHint is the token header path an open server reports, for signing in to do
// owner-only actions.
func WithOwnerSignInHint(hint string) RouteOption {
	return func(h *httpHandlers) { h.ownerSignInHint = hint }
}

// SessionOnlyOnProxy makes passkey registration session-only on every request
// that is not stamped remote: setup and invite tokens are refused and never
// consumed there, and a request whose Origin is outside the allowed set gets a
// 403. The decision is per request from the ListenerResolver (WithListener); an
// unstamped request counts as not remote, so it fails closed. Requests stamped
// remote (:8444) keep the setup-token bootstrap.
func SessionOnlyOnProxy() RouteOption {
	return func(h *httpHandlers) { h.sessionOnlyOnProxy = true }
}

// WithRouteAllowedOrigin injects the server's allowed-origin predicate (the set
// HostGuard uses) for the session-only registration gate's Origin check.
func WithRouteAllowedOrigin(isAllowed func(string) bool) RouteOption {
	return func(h *httpHandlers) { h.isAllowedOrigin = isAllowed }
}

// IsLocalhostRequest reports whether the caller is on this machine: a loopback socket
// peer whose forwarding headers, if any, name this machine. Exported for main.go's
// manual redetect-hostnames endpoint.
func IsLocalhostRequest(r *http.Request) bool {
	return middleware.PeerIsLoopback(r.RemoteAddr) && middleware.ForwardedClientIsThisHost(r.Header)
}

// openToCaller reports whether status may say no login is needed, which follows what the
// serving listener enforces. Without require_local_auth the local listener serves every
// caller it admits, proxied ones included; the remote listener serves none of them.
func (h *httpHandlers) openToCaller(r *http.Request) bool {
	if h.requireLocalAuth {
		return false
	}
	listener := ListenerUnknown
	if h.listener != nil {
		listener = h.listener(r)
	}
	switch listener {
	case ListenerLocal:
		return middleware.PeerIsLoopback(r.RemoteAddr)
	case ListenerRemote:
		return false
	default:
		return IsLocalhostRequest(r)
	}
}

// status returns the current auth configuration state.
// Used by the frontend to decide what to show (setup page, login, or nothing).
// Callers of an open listener get auth_enabled=false, so the local UI never
// requires a passkey (see openToCaller).
func (h *httpHandlers) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	st := SessionStatus{HasCredentials: h.hasCredentials(r), SetupActive: h.setup.IsActive()}

	if h.openToCaller(r) {
		st.Authenticated = true
		st.setLoginMethods(nil, "")
		st.setOwnerSignIn(r, h.sessions, h.ownerSignInHint)
		writeStatus(w, st)
		return
	}

	st.AuthEnabled = h.wa != nil || h.requireLocalAuth
	if token, err := getAuthToken(r, h.sessions.ValidateAuthSession); err == nil {
		st.Authenticated = h.sessions.ValidateAuthSession(token)
	}
	st.decorateWithCookieSession(r, h.sessions, h.sessions.now())
	if st.Authenticated && h.proxyGateApplies(r) && h.wa != nil {
		st.PasskeyRPID = h.wa.servingRPID(r)
	}
	st.setLoginMethods(h.loginMethods(), h.headerHint)
	writeStatus(w, st)
}

// hasCredentials reports whether passkeys exist for the address r was served
// on. With the proxy gate configured that is the serving RP ID's credentials
// only: a proxy host does not advertise (or hide) passkeys registered elsewhere,
// and :8444 sees just the LAN ones, so a server holding only proxy passkeys still
// bootstraps there. Without the gate the store is read as a whole, as before.
func (h *httpHandlers) hasCredentials(r *http.Request) bool {
	if !h.rpScoped() {
		return h.store.HasCredentials()
	}
	if h.isRemote(r) {
		return h.store.HasCredentialsForRP("")
	}
	return h.store.HasCredentialsForRP(h.wa.servingRPID(r))
}

// loginMethods lists what is mounted on the shared mux, not per listener.
func (h *httpHandlers) loginMethods() []string {
	var m []string
	if h.requireLocalAuth {
		m = append(m, loginMethodLocalCode)
	}
	if h.wa != nil {
		m = append(m, loginMethodPasskey)
	}
	return m
}

// beginRegistration starts a WebAuthn registration ceremony.
// Requires either an active setup token (first passkey) or an existing auth session.
func (h *httpHandlers) beginRegistration(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.wa == nil {
		http.Error(w, "passkey auth not configured", http.StatusServiceUnavailable)
		return
	}
	if h.refuseProxyCeremonyOnRemote(w, r) {
		return
	}

	// Gate: either authenticated, or a valid setup/invite token is provided.
	// This must be checked even when no passkeys exist yet (bootstrap) --
	// otherwise the first unauthenticated request wins the account with no
	// proof of possessing the printed/QR setup token.
	if !h.allowRegistration(w, r) {
		return
	}

	_, creation, ceremonyKey, err := h.wa.BeginRegistration(r)
	if err != nil {
		log.Error("auth: begin registration failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]interface{}{
		"ceremony_key": ceremonyKey,
		"options":      creation,
	})
}

// finishRegistration completes a WebAuthn registration ceremony.
func (h *httpHandlers) finishRegistration(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.wa == nil {
		http.Error(w, "passkey auth not configured", http.StatusServiceUnavailable)
		return
	}
	if h.refuseProxyCeremonyOnRemote(w, r) {
		return
	}

	// Gate: same as begin
	if !h.allowRegistration(w, r) {
		return
	}

	ceremonyKey := r.URL.Query().Get("ceremony_key")
	if ceremonyKey == "" {
		http.Error(w, "missing ceremony_key", http.StatusBadRequest)
		return
	}

	// Consume the setup/invite token BEFORE FinishRegistration to prevent two
	// concurrent callers with the same token from both registering a credential.
	// Consume is mutex-protected: only the first caller wins.
	//
	// Trade-off: if FinishRegistration subsequently fails (e.g., attestation
	// error, network interruption), the invite token is permanently burned and
	// the user must generate a new one. This is acceptable for the expected
	// LAN/Tailscale environment where WebAuthn ceremony failures are rare.
	displayName, ok := h.consumeSetupToken(w, r)
	if !ok {
		return
	}

	// A proxy-origin or session-only registration is made by a signed-in user,
	// whose session must survive; every other flow mints a fresh one as before.
	keepSession := h.wa.isProxyRequest(r) || h.registrationSessionOnly(r)
	token, minted, err := h.wa.FinishRegistration(ceremonyKey, r, displayName, keepSession)
	if err != nil {
		log.Error("auth: finish registration failed", "err", err)
		http.Error(w, fmt.Sprintf("registration failed: %v", err), http.StatusBadRequest)
		return
	}

	if minted {
		h.setPasskeyCookie(w, r, token)
	}
	jsonResponse(w, map[string]interface{}{"ok": true})
}

// refuseProxyCeremonyOnRemote writes a 403 and returns true when r is stamped
// remote but names a proxy RP ID in its Host: a proxy-origin ceremony is only
// valid through the proxy, never on :8444 (where a setup token could otherwise
// mint a proxy credential and session without the session-only rule).
func (h *httpHandlers) refuseProxyCeremonyOnRemote(w http.ResponseWriter, r *http.Request) bool {
	if h.wa == nil || !h.isRemote(r) || !h.wa.isProxyRequest(r) {
		return false
	}
	http.Error(w, "forbidden: this address is not available on the remote listener", http.StatusForbidden)
	return true
}

// proxyGateApplies reports whether the proxy-origin hardening covers r: the
// gate is on and the listener is not (known to be) remote. It is false on every
// flag-off server and for requests stamped remote (:8444).
func (h *httpHandlers) proxyGateApplies(r *http.Request) bool {
	if !h.sessionOnlyOnProxy {
		return false
	}
	return h.listener == nil || h.listener(r) != ListenerRemote
}

// registrationSessionOnly reports whether r may register only with a live
// session; see proxyGateApplies.
func (h *httpHandlers) registrationSessionOnly(r *http.Request) bool {
	return h.proxyGateApplies(r)
}

// originRefused writes a 403 and returns true when the proxy gate covers r and r
// carries an Origin outside the allowed set. An absent Origin passes (non-browser
// callers); registration is stricter, see allowRegistration.
func (h *httpHandlers) originRefused(w http.ResponseWriter, r *http.Request) bool {
	if !h.proxyGateApplies(r) {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && !h.originAllowedFor(r, origin) {
		http.Error(w, "forbidden: origin mismatch", http.StatusForbidden)
		return true
	}
	return false
}

// originAllowedFor is the Origin decision of the proxy gate for r. On a trusted
// proxy host it is exactly https://<lower-case host> (never another allowed
// origin, which would not be bound to Host); elsewhere the server's allowed set
// plus the loopback spellings of the port r was served on, so a browser at
// http://127.0.0.1:8543 or [::1] is not locked out. Without an injected
// allowed-origin predicate it refuses everything.
func (h *httpHandlers) originAllowedFor(r *http.Request, origin string) bool {
	if h.isAllowedOrigin == nil {
		return false
	}
	if host, ok := h.proxyHostOf(r); ok {
		return origin == "https://"+host && h.isAllowedOrigin(origin)
	}
	return h.isAllowedOrigin(origin) || loopbackOriginOfHost(r, origin)
}

// proxyHostOf is r's lower-case host name when it is a trusted proxy host, whether
// or not a proxy RP ID is registered for it.
func (h *httpHandlers) proxyHostOf(r *http.Request) (string, bool) {
	if h.wa != nil && h.wa.isProxyRequest(r) {
		return proxyLookupKey(r), true
	}
	if h.isTrustedProxyHost != nil && h.isTrustedProxyHost(r.Host) {
		return proxyLookupKey(r), true
	}
	return "", false
}

// loopbackOriginOfHost reports whether origin is http://<loopback name>:<port>
// for the port in r.Host, with r.Host itself a loopback name. Any other port
// would let a different localhost server's page pass as same-site.
func loopbackOriginOfHost(r *http.Request, origin string) bool {
	if !isLoopbackName(requestHostname(r)) {
		return false
	}
	_, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		port = ""
	}
	for _, name := range []string{"localhost", "127.0.0.1", "::1"} {
		want := "http://" + name
		if port != "" {
			want = "http://" + net.JoinHostPort(name, port)
		} else if name == "::1" {
			want = "http://[::1]"
		}
		if strings.EqualFold(origin, want) {
			return true
		}
	}
	return false
}

func isLoopbackName(host string) bool {
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// allowRegistration is the begin/finish registration gate; it writes the
// refusal itself. Session-only requests need an allowed Origin (present) and a live
// session, never a setup or invite token.
func (h *httpHandlers) allowRegistration(w http.ResponseWriter, r *http.Request) bool {
	if !h.registrationSessionOnly(r) {
		if !h.isAuthorised(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}
	// Unlike the other POSTs, a missing Origin is refused too: the browser always
	// sends one on these fetches, so a request without it is not from the UI.
	if origin := r.Header.Get("Origin"); origin == "" || !h.originAllowedFor(r, origin) {
		http.Error(w, "forbidden: origin mismatch", http.StatusForbidden)
		return false
	}
	if !h.isAuthorisedBySession(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// consumeSetupToken burns the request's setup or invite token, if it has one
// and the gate lets tokens count. Session-only requests skip it entirely, so
// a token presented next to a live session is neither used nor burned.
// ok=false means the response was already written.
func (h *httpHandlers) consumeSetupToken(w http.ResponseWriter, r *http.Request) (displayName string, ok bool) {
	setupToken := r.URL.Query().Get("setup_token")
	if setupToken == "" || h.registrationSessionOnly(r) {
		return "", true
	}
	consumed := h.setup.Consume(setupToken)
	if !consumed && h.invites != nil {
		var label string
		label, consumed = h.invites.Consume(setupToken)
		if consumed {
			displayName = label
		}
	}
	if !consumed {
		http.Error(w, "setup token invalid or already used", http.StatusUnauthorized)
		return "", false
	}
	return displayName, true
}

// setPasskeyCookie sets the session cookie a passkey ceremony minted, with the
// lifetime and attributes of the serving RP ID's policy.
func (h *httpHandlers) setPasskeyCookie(w http.ResponseWriter, r *http.Request, token string) {
	policy, ttl := h.wa.SessionPolicy(r)
	if policy == CookiePolicyPasskeyRemote {
		setAuthCookie(w, token)
		return
	}
	c := newSessionCookie(token, h.cookieAttrs(r, policy))
	c.MaxAge = int(ttl.Seconds())
	c.Expires = time.Now().Add(ttl)
	if info, ok := h.sessions.SessionInfo(token); ok {
		c.Expires = info.ExpiresAt
	}
	http.SetCookie(w, c)
}

// cookieAttrs is sessionCookieAttrs plus the one rule it cannot know: a proxy RP
// ID is https by construction, so its cookie is always Secure whatever the
// forwarded headers say (a missing X-Forwarded-Proto must not downgrade it, and
// a browser ignores a non-Secure clear of a Secure cookie).
func (h *httpHandlers) cookieAttrs(r *http.Request, policy CookiePolicy) cookieAttrs {
	attrs := sessionCookieAttrs(r, policy, h.isTrustedProxyHost, h.listener)
	if h.wa != nil && h.wa.isProxyRequest(r) {
		attrs.Secure = true
	}
	return attrs
}

// beginLogin starts a WebAuthn login ceremony.
func (h *httpHandlers) beginLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.wa == nil {
		http.Error(w, "passkey auth not configured", http.StatusServiceUnavailable)
		return
	}
	if h.refuseProxyCeremonyOnRemote(w, r) {
		return
	}
	if !h.hasCredentials(r) {
		http.Error(w, "no passkeys registered", http.StatusPreconditionFailed)
		return
	}

	assertion, ceremonyKey, err := h.wa.BeginLogin(r)
	if err != nil {
		log.Error("auth: begin login failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]interface{}{
		"ceremony_key": ceremonyKey,
		"options":      assertion,
	})
}

// finishLogin completes a WebAuthn login ceremony.
func (h *httpHandlers) finishLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.wa == nil {
		http.Error(w, "passkey auth not configured", http.StatusServiceUnavailable)
		return
	}
	if h.refuseProxyCeremonyOnRemote(w, r) {
		return
	}

	ceremonyKey := r.URL.Query().Get("ceremony_key")
	if ceremonyKey == "" {
		http.Error(w, "missing ceremony_key", http.StatusBadRequest)
		return
	}

	token, err := h.wa.FinishLogin(ceremonyKey, r)
	if err != nil {
		h.metrics.recordLogin(SessionMethodPasskey, false)
		log.Error("auth: finish login failed", "err", err)
		http.Error(w, fmt.Sprintf("login failed: %v", err), http.StatusUnauthorized)
		return
	}

	h.metrics.recordLogin(SessionMethodPasskey, true)
	h.setPasskeyCookie(w, r, token)
	jsonResponse(w, map[string]interface{}{"ok": true})
}

// logout revokes the current session.
func (h *httpHandlers) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if h.originRefused(w, r) {
		return
	}

	recordLogoutAudit(r, h.sessions, h.listener, h.metrics)
	policy := CookiePolicyPasskeyRemote
	if h.wa != nil {
		policy, _ = h.wa.SessionPolicy(r)
	}
	revokeAndClearCookie(w, r, h.sessions, h.cookieAttrs(r, policy), true)

	jsonResponse(w, map[string]interface{}{"ok": true})
}

// serveCACert serves the CA certificate PEM so users can import it into their
// browser/OS trust store. The download filename encodes the issuing domain,
// the issue date, and a short content hash so clients can identify which
// server produced the cert and whether it has changed.
//
// Format: stapler-squad-ca-<domain>-<YYYY-MM-DD>-<hash8>.pem
func (h *httpHandlers) serveCACert(w http.ResponseWriter, r *http.Request) {
	if h.caPath == "" {
		http.Error(w, "CA cert not available (HTTP mode)", http.StatusNotFound)
		return
	}

	data, err := os.ReadFile(h.caPath)
	if err != nil {
		log.Error("auth: read CA cert", "err", err)
		http.Error(w, "could not read CA cert", http.StatusInternalServerError)
		return
	}

	sum := sha256.Sum256(data)
	hash8 := hex.EncodeToString(sum[:])[:8]
	date := time.Now().UTC().Format("2006-01-02")
	domain := h.primaryDomain
	if domain == "" {
		domain = "localhost"
	}
	filename := fmt.Sprintf("stapler-squad-ca-%s-%s-%s.pem", domain, date, hash8)

	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// isAuthorised returns true if the request carries a valid auth session token,
// a valid setup token, or a valid invite token in the query string.
// Tokens are NOT consumed here — consume them explicitly after the ceremony.
func (h *httpHandlers) isAuthorised(r *http.Request) bool {
	if h.isAuthorisedBySession(r) {
		return true
	}
	if setupToken := r.URL.Query().Get("setup_token"); setupToken != "" {
		if h.setup.IsValid(setupToken) {
			return true
		}
		if h.invites != nil && h.invites.IsValid(setupToken) {
			return true
		}
	}
	return false
}

// isAuthorisedBySession returns true only when the request has a valid
// long-lived auth session cookie or Bearer token (not a setup/invite token).
// Used for endpoints that require an already-authenticated user.
func (h *httpHandlers) isAuthorisedBySession(r *http.Request) bool {
	_, ok := h.liveSession(r)
	return ok
}

// isRemote reports whether r is stamped as served by the remote (:8444) listener.
func (h *httpHandlers) isRemote(r *http.Request) bool {
	return h.listener != nil && h.listener(r) == ListenerRemote
}

// liveSession returns the first presented session token that is live and may be
// used on r. A session confined to a proxy origin (RPID set) is not usable on the
// remote listener, and under the proxy gate only at the address it was minted for.
// LAN-class sessions (no RPID) stay usable everywhere.
func (h *httpHandlers) liveSession(r *http.Request) (string, bool) {
	usable := func(t string) bool {
		info, live := h.sessions.SessionInfo(t)
		return live && h.sessionMayServe(info.RPID, r)
	}
	token, err := getAuthToken(r, usable)
	if err != nil || !usable(token) {
		return "", false
	}
	return token, true
}

// sessionMayServe reports whether a session stamped sessionRP may act on r.
func (h *httpHandlers) sessionMayServe(sessionRP string, r *http.Request) bool {
	switch {
	case sessionRP == "":
		return true
	case h.isRemote(r):
		return false
	case h.rpScoped() && h.proxyGateApplies(r):
		return sessionRP == h.wa.servingRPID(r)
	}
	return true
}

// maxPresentedSessionTokens caps the distinct cs_auth values tried per request; the rest are
// ignored. A sibling origin can flood the cookie jar, so a low cap could lock out a user whose live
// value sorts after it; a lookup is only a mutex-guarded map hit, so 32 is cheap.
const maxPresentedSessionTokens = 32

// presentedSessionTokens returns up to maxPresentedSessionTokens distinct non-empty cs_auth values
// the request carries, in order. A planted or stale duplicate cookie must not hide a live one, so
// readers take all of them.
func presentedSessionTokens(r *http.Request) []string {
	var tokens []string
	seen := map[string]bool{}
	for _, c := range r.Cookies() {
		if c.Name == AuthCookieName && c.Value != "" && !seen[c.Value] {
			seen[c.Value] = true
			tokens = append(tokens, c.Value)
			if len(tokens) == maxPresentedSessionTokens {
				break
			}
		}
	}
	return tokens
}

// getAuthToken extracts the auth token from the cookies or Authorization header. With several
// cs_auth cookies it returns the first that valid accepts; when none does and a Bearer token
// validates it returns that, matching middleware.Auth. valid may be nil, then the first cookie
// (or the Bearer) is returned unchecked.
func getAuthToken(r *http.Request, valid func(string) bool) (string, error) {
	bearer := ""
	if authHeader := r.Header.Get("Authorization"); len(authHeader) > 7 && authHeader[:7] == "Bearer " {
		bearer = authHeader[7:]
	}
	tokens := presentedSessionTokens(r)
	if valid != nil {
		for _, t := range tokens {
			if valid(t) {
				return t, nil
			}
		}
		if bearer != "" && valid(bearer) {
			return bearer, nil
		}
	}
	if len(tokens) > 0 {
		return tokens[0], nil
	}
	if bearer != "" {
		return bearer, nil
	}
	return "", fmt.Errorf("no auth token")
}

// newSessionCookie builds the cs_auth cookie carrying token for AuthTokenTTL.
func newSessionCookie(token string, attrs cookieAttrs) *http.Cookie {
	return &http.Cookie{
		Name:     AuthCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(AuthTokenTTL().Seconds()),
		Expires:  time.Now().Add(AuthTokenTTL()),
		HttpOnly: true,
		Secure:   attrs.Secure,
		SameSite: attrs.SameSite,
	}
}

// revokeAndClearCookie revokes every distinct presented cs_auth value (a stale
// duplicate cookie must not survive logout), the Bearer token too when
// revokeBearer is set, and expires the cookie.
func revokeAndClearCookie(w http.ResponseWriter, r *http.Request, sm *SessionManager, attrs cookieAttrs, revokeBearer bool) {
	revoked := map[string]bool{}
	for _, t := range presentedSessionTokens(r) {
		revoked[t] = true
		sm.RevokeAuthSession(t)
	}
	if revokeBearer {
		if authHeader := r.Header.Get("Authorization"); len(authHeader) > 7 && authHeader[:7] == "Bearer " && !revoked[authHeader[7:]] {
			sm.RevokeAuthSession(authHeader[7:])
		}
	}
	c := newSessionCookie("", attrs)
	c.MaxAge = -1
	c.Expires = time.Time{}
	http.SetCookie(w, c)
}

func setAuthCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, newSessionCookie(token, passkeyRemoteAttrs))
}

// generateInvite creates a new one-time invite token. Requires an authenticated
// session (not a setup/invite token). Includes CSRF protection via Origin header.
func (h *httpHandlers) generateInvite(w http.ResponseWriter, r *http.Request) {
	if h.caPath == "" {
		http.Error(w, "invite generation requires TLS (HTTP-only mode active)", http.StatusServiceUnavailable)
		return
	}
	if h.invites == nil {
		http.Error(w, "invite manager not configured", http.StatusServiceUnavailable)
		return
	}
	if !h.isAuthorisedBySession(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.originRefused(w, r) {
		return
	}
	// An invite bootstraps a passkey on :8444; a proxy-origin session must not mint one.
	if h.proxyGateApplies(r) && h.wa != nil && h.wa.isProxyRequest(r) {
		http.Error(w, "forbidden: invites cannot be generated from this address", http.StatusForbidden)
		return
	}

	// Defense-in-depth: verify Origin matches the expected HTTPS origin.
	// The primary CSRF defence is SameSite=Strict on the session cookie; this
	// Origin check is a secondary layer for non-browser clients.
	//
	// Browsers omit the port for the default HTTPS port (443), so both forms
	// are accepted. When primaryDomain is empty (e.g., localhost-only mode)
	// we skip the check entirely — SameSite=Strict remains in effect.
	if origin := r.Header.Get("Origin"); origin != "" && h.primaryDomain != "" {
		domain := h.primaryDomain
		withPort := fmt.Sprintf("https://%s:%d", domain, h.remotePort)
		withoutPort := fmt.Sprintf("https://%s", domain)
		if !strings.EqualFold(origin, withPort) && !strings.EqualFold(origin, withoutPort) {
			http.Error(w, "forbidden: origin mismatch", http.StatusForbidden)
			return
		}
	}

	var body struct {
		Label string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err.Error() != "EOF" {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	token, expiresAt, err := h.invites.Generate(body.Label)
	if err != nil {
		log.Error("auth: generate invite", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	domain := h.primaryDomain
	if domain == "" {
		domain = "localhost"
	}
	registrationURL := fmt.Sprintf("https://%s:%d/login?setup_token=%s", domain, h.remotePort, token)
	caURL := fmt.Sprintf("https://%s:%d/auth/ca.pem", domain, h.remotePort)
	ttlSeconds := int(time.Until(expiresAt).Seconds())

	// Render QR PNGs inline as base64 data URIs to avoid a second round-trip.
	regQRPNG, err := GenerateQRPNG(registrationURL)
	if err != nil {
		log.Error("auth: generate registration QR", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	caQRPNG, err := GenerateQRPNG(caURL)
	if err != nil {
		log.Error("auth: generate CA QR", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]interface{}{
		"token":            token,
		"registration_url": registrationURL,
		"ca_url":           caURL,
		"reg_qr_data_url":  "data:image/png;base64," + base64.StdEncoding.EncodeToString(regQRPNG),
		"ca_qr_data_url":   "data:image/png;base64," + base64.StdEncoding.EncodeToString(caQRPNG),
		"expires_at":       expiresAt.UTC().Format(time.RFC3339),
		"ttl_seconds":      ttlSeconds,
	})
}

// listCredentials returns all registered passkeys for the authenticated user.
func (h *httpHandlers) listCredentials(w http.ResponseWriter, r *http.Request) {
	if !h.isAuthorisedBySession(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	creds := h.store.ListCredentials()
	if h.wa != nil && h.proxyGateApplies(r) {
		creds = h.store.ListCredentialsForRP(h.wa.servingRPID(r))
	}
	jsonResponse(w, map[string]interface{}{"credentials": creds})
}

// revokeCredential removes a passkey by its hex-encoded ID.
// If the last credential is removed, all auth sessions are revoked.
func (h *httpHandlers) revokeCredential(w http.ResponseWriter, r *http.Request) {
	if !h.isAuthorisedBySession(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.originRefused(w, r) {
		return
	}

	idHex := r.PathValue("id")
	if idHex == "" {
		http.Error(w, "missing credential id", http.StatusBadRequest)
		return
	}
	credID, err := hex.DecodeString(idHex)
	if err != nil {
		http.Error(w, "invalid credential id: must be hex", http.StatusBadRequest)
		return
	}

	removedRP, err := h.removeCredential(r, credID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "credential not found", http.StatusNotFound)
			return
		}
		log.Error("auth: revoke credential", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Which device held the removed passkey is unknown, so every one of its address
	// re-registers for push; a still signed-in device does so when it next opens.
	h.sessions.notifyRevoked(func(_, rpID string) bool { return !h.rpScoped() || rpID == removedRP })
	lastCredential := h.revokeSessionsIfLastCredential(removedRP)

	jsonResponse(w, map[string]interface{}{
		"ok":              true,
		"last_credential": lastCredential,
	})
}

// rpScoped reports whether credentials and sessions are tracked per RP ID: the
// proxy gate is configured, on every listener. Flag off, the store is one pool.
func (h *httpHandlers) rpScoped() bool {
	return h.sessionOnlyOnProxy && h.wa != nil
}

// revokeSessionsIfLastCredential ends the sessions that depended on the
// credential just removed (registered under removedRP) and reports whether none
// remain for that RP ID. With the proxy gate configured the scope is that RP ID,
// whatever listener served the request, so removing the last LAN passkey on :8444
// still ends the LAN sessions and removing the last proxy passkey leaves them
// alone; without it the store-wide rule applies.
func (h *httpHandlers) revokeSessionsIfLastCredential(removedRP string) bool {
	if !h.rpScoped() {
		if h.store.HasCredentials() {
			return false
		}
		h.sessions.RevokeAllSessions()
		log.Info("auth: last credential revoked — all sessions invalidated")
		return true
	}
	if h.store.HasCredentialsForRP(removedRP) {
		return false
	}
	if removedRP == "" {
		h.sessions.RevokeLANSessions()
	} else {
		h.sessions.RevokeSessionsForRP(removedRP)
	}
	if !h.store.HasCredentials() {
		h.sessions.RevokeAllSessions()
	}
	log.Info("auth: last credential of an address revoked — its sessions invalidated", "rp_id", removedRP)
	return true
}

// removeCredential deletes credID and returns the RP ID it was registered under.
// Where the proxy gate applies it may only delete credentials of the RP ID
// serving r, so a session on one origin cannot remove another origin's passkeys
// (legacy and LAN ones have no RP ID).
func (h *httpHandlers) removeCredential(r *http.Request, credID []byte) (string, error) {
	if !h.proxyGateApplies(r) {
		return h.store.RemoveCredentialReportingRP(credID)
	}
	rpID := ""
	if h.wa != nil {
		rpID = h.wa.servingRPID(r)
	}
	return rpID, h.store.RemoveCredentialForRP(credID, rpID)
}

func jsonResponse(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Error("auth: failed to write JSON response", "err", err)
	}
}
