package auth

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// Handler wraps the go-webauthn/webauthn library and provides dynamic RPID
// selection to support multiple hostnames.
type Handler struct {
	mu sync.RWMutex
	// A map of WebAuthn instances, keyed by RPID.
	webauthn map[string]*webauthn.WebAuthn
	// The list of allowed hostnames (RPIDs).
	rpIDs []string
	// The origins passed to every WebAuthn instance, including ones
	// registered later via hostnameValidator.
	origins []string
	// Optional: called with a hostname webauthnForHost couldn't match
	// against any known rpID. If it returns true, that hostname is
	// registered as a new rpID on the fly instead of being rejected. Left
	// nil to disable dynamic registration (e.g. in tests).
	hostnameValidator func(hostname string) bool
	// Guard rails around hostnameValidator: negativeCache avoids re-resolving
	// a hostname that already failed validation recently, and ipLimiter caps
	// how often a single source IP may trigger a validation attempt at all --
	// see hostname_guard.go.
	negativeCache *negativeHostnameCache
	ipLimiter     *sourceIPLimiter
	// RP IDs added by RegisterOrigin. webauthnForHost matches them with == only,
	// never hostnameMatchesRPID, so a subdomain cannot pick a proxy instance.
	proxyRPIDs map[string]struct{}
	// isTrustedProxyHost, when set, makes webauthnForHost refuse a trusted proxy
	// host that has no proxy RP ID. Nil (flag off) keeps the LAN-only behaviour.
	isTrustedProxyHost func(string) bool
	// The credential and session stores.
	store   *CredentialStore
	session *SessionManager
}

// NewHandler creates a new WebAuthn handler supporting multiple domains.
// hostnameValidator, if non-nil, is consulted by webauthnForHost to decide
// whether a hostname not present in rpIDs at construction time may still be
// registered as a new rpID at request time -- see webauthnForHost for why
// this exists.
func NewHandler(rpIDs []string, origins []string, store *CredentialStore, session *SessionManager, hostnameValidator func(string) bool) (*Handler, error) {
	if len(rpIDs) == 0 {
		return nil, fmt.Errorf("at least one RPID is required")
	}

	w := make(map[string]*webauthn.WebAuthn, len(rpIDs))
	for _, rpID := range rpIDs {
		wa, err := webauthn.New(&webauthn.Config{
			RPDisplayName: "Stapler Squad",
			RPID:          rpID,
			RPOrigins:     origins,
			Debug:         false,
		})
		if err != nil {
			return nil, fmt.Errorf("configure webauthn for rpID %s: %w", rpID, err)
		}
		w[rpID] = wa
	}

	log.Info("auth: WebAuthn configured", "rpIDs", rpIDs, "origins", origins)

	return &Handler{
		webauthn:          w,
		rpIDs:             rpIDs,
		origins:           origins,
		proxyRPIDs:        map[string]struct{}{},
		hostnameValidator: hostnameValidator,
		negativeCache:     newNegativeHostnameCache(),
		ipLimiter:         newSourceIPLimiter(),
		store:             store,
		session:           session,
	}, nil
}

// NewProxyHandler builds a Handler whose only RP IDs are the given trusted
// proxy hosts, each registered through RegisterOrigin (https://<host>, exact
// match). It has no LAN RP IDs and no hostname validator, so every other host
// fails closed.
func NewProxyHandler(hosts []string, store *CredentialStore, session *SessionManager) (*Handler, error) {
	if len(hosts) == 0 {
		return nil, fmt.Errorf("at least one proxy host is required")
	}
	h := &Handler{
		webauthn:      map[string]*webauthn.WebAuthn{},
		proxyRPIDs:    map[string]struct{}{},
		negativeCache: newNegativeHostnameCache(),
		ipLimiter:     newSourceIPLimiter(),
		store:         store,
		session:       session,
	}
	for _, host := range hosts {
		if err := h.RegisterOrigin(host, "https://"+host); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// webauthnForHost selects the correct WebAuthn instance based on the request Host.
// It iterates through the configured RPIDs and returns the first one that is a
// suffix of the request's hostname. This allows a single server to handle
// requests for e.g. onyx.local and onyx.staplerhome.internal.
//
// rpIDs is otherwise fixed at NewHandler time, which goes stale if a LAN
// hostname wasn't resolvable yet when the server started (e.g. the service
// launched before DHCP/Wi-Fi association finished) -- the discovery logic
// itself can be correct and still miss a hostname because of *when* it ran.
// Rather than rejecting a request from a legitimate, now-resolvable LAN
// hostname for the rest of the process's life, fall back to hostnameValidator
// and register the hostname as a new rpID on demand.
func (h *Handler) webauthnForHost(r *http.Request) (*webauthn.WebAuthn, error) {
	hostname := requestHostname(r)

	h.mu.RLock()
	key := proxyLookupKey(r)
	if _, ok := h.proxyRPIDs[key]; ok {
		wa := h.webauthn[key]
		h.mu.RUnlock()
		return wa, nil
	}
	if h.isTrustedProxyHost != nil && h.isTrustedProxyHost(hostname) {
		h.mu.RUnlock()
		return nil, fmt.Errorf("no proxy rpID registered for trusted host %s", hostname)
	}
	for _, rpID := range h.rpIDs {
		if hostnameMatchesRPID(hostname, rpID) {
			wa := h.webauthn[rpID]
			h.mu.RUnlock()
			return wa, nil
		}
	}
	h.mu.RUnlock()

	if h.hostnameValidator == nil {
		return nil, fmt.Errorf("no valid rpID found for host %s", hostname)
	}

	if h.negativeCache.IsNegative(hostname) {
		return nil, fmt.Errorf("no valid rpID found for host %s", hostname)
	}

	if !h.ipLimiter.Allow(sourceIP(r)) {
		return nil, fmt.Errorf("too many rpID validation attempts from this source, try again later")
	}

	if !h.hostnameValidator(hostname) {
		h.negativeCache.MarkNegative(hostname)
		return nil, fmt.Errorf("no valid rpID found for host %s", hostname)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if wa, ok := h.webauthn[hostname]; ok {
		return wa, nil
	}
	return h.registerRPIDLocked(hostname)
}

// RefuseUnregisteredProxyHosts makes webauthnForHost fail closed for any host
// isTrusted accepts but RegisterOrigin has not (yet, or ever) registered, so such
// a host can never be adopted as a LAN RP ID through the hostname validator or a
// LAN suffix match. Call it before the routes are mounted.
func (h *Handler) RefuseUnregisteredProxyHosts(isTrusted func(string) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.isTrustedProxyHost = isTrusted
}

// RegisterOrigin adds a WebAuthn instance for a trusted proxy host. rpID must
// be a lower-case DNS name, origin exactly https://<rpID> (no port, path or
// userinfo). It refuses a duplicate or an rpID that collides with a LAN rpID,
// so a proxy instance can never be replaced or shadow an existing one. Unknown
// hosts still fail closed in webauthnForHost.
func (h *Handler) RegisterOrigin(rpID, origin string) error {
	if err := validateProxyOrigin(rpID, origin); err != nil {
		return err
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "Stapler Squad",
		RPID:          rpID,
		RPOrigins:     []string{origin},
		// A proxy origin is reachable beyond the LAN, so a bare tap is not enough.
		AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired},
	})
	if err != nil {
		return fmt.Errorf("configure webauthn for proxy rpID %s: %w", rpID, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, dup := h.proxyRPIDs[rpID]; dup {
		return fmt.Errorf("proxy rpID %s is already registered", rpID)
	}
	if _, taken := h.webauthn[rpID]; taken {
		return fmt.Errorf("proxy rpID %s collides with an existing rpID", rpID)
	}
	for _, lan := range h.rpIDs {
		if hostnameMatchesRPID(rpID, lan) {
			return fmt.Errorf("proxy rpID %s collides with LAN rpID %s", rpID, lan)
		}
	}
	h.webauthn[rpID] = wa
	h.proxyRPIDs[rpID] = struct{}{}
	return nil
}

// validateProxyOrigin checks the shape RegisterOrigin accepts.
func validateProxyOrigin(rpID, origin string) error {
	if rpID == "" || origin == "" {
		return fmt.Errorf("rpID and origin are required")
	}
	if rpID != strings.ToLower(rpID) || strings.ContainsAny(rpID, ":/@ ") || net.ParseIP(rpID) != nil {
		return fmt.Errorf("proxy rpID %q must be a lower-case host name", rpID)
	}
	u, err := url.Parse(origin)
	if err != nil {
		return fmt.Errorf("parse proxy origin %q: %w", origin, err)
	}
	if u.Scheme != "https" || u.Hostname() != rpID || u.Port() != "" || u.Host != rpID ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return fmt.Errorf("proxy origin %q must be exactly https://%s", origin, rpID)
	}
	return nil
}

// isProxyRequest reports whether r is served by a proxy RP ID, which is an
// exact (case-insensitive) host match and never a suffix match.
func (h *Handler) isProxyRequest(r *http.Request) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.proxyRPIDs[proxyLookupKey(r)]
	return ok
}

// requestHostname is r.Host without its port.
func requestHostname(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host
	}
	return r.Host
}

func proxyLookupKey(r *http.Request) string { return strings.ToLower(requestHostname(r)) }

// registerRPIDLocked adds hostname to h.webauthn/h.rpIDs/h.origins. Callers
// must already hold h.mu.Lock().
func (h *Handler) registerRPIDLocked(hostname string) (*webauthn.WebAuthn, error) {
	// go-webauthn requires an exact origin match (no suffix/wildcard support --
	// see IsOriginInHaystack in go-webauthn/protocol/client.go), so a hostname
	// accepted as a new rpID also needs its own origin added here, or every
	// real ceremony from it will fail verification despite webauthnForHost
	// having selected an instance for it.
	newOrigin := originForHost(h.origins, hostname)
	if newOrigin == "" {
		return nil, fmt.Errorf("determine origin for dynamically registered rpID %s: no existing origin to derive scheme/port from", hostname)
	}
	origins := append(append([]string{}, h.origins...), newOrigin)
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "Stapler Squad",
		RPID:          hostname,
		RPOrigins:     origins,
		Debug:         false,
	})
	if err != nil {
		return nil, fmt.Errorf("configure webauthn for rpID %s: %w", hostname, err)
	}
	h.webauthn[hostname] = wa
	h.rpIDs = append(h.rpIDs, hostname)
	h.origins = origins
	log.Info("auth: dynamically registered new rpID", "rpID", hostname, "origin", newOrigin)
	return wa, nil
}

// RegisterHostname proactively registers hostname as a trusted rpID, using
// the same add-only logic webauthnForHost applies reactively at request
// time. Callers MUST have already validated hostname (e.g. via
// verifyHostnameOwnership) -- unlike webauthnForHost's request path,
// RegisterHostname performs no DNS validation and is not rate-limited,
// since it has no untrusted caller (only HostnameDetector calls this).
func (h *Handler) RegisterHostname(hostname string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, proxy := h.proxyRPIDs[strings.ToLower(hostname)]; proxy {
		return fmt.Errorf("hostname %s is a proxy rpID and cannot be re-registered as a LAN rpID", hostname)
	}
	if h.isTrustedProxyHost != nil && h.isTrustedProxyHost(hostname) {
		return fmt.Errorf("hostname %s is a trusted proxy host and cannot be registered as a LAN rpID", hostname)
	}
	for _, rpID := range h.rpIDs {
		if hostnameMatchesRPID(hostname, rpID) {
			return nil // already registered
		}
	}
	_, err := h.registerRPIDLocked(hostname)
	return err
}

// hostnameMatchesRPID reports whether hostname is rpID itself or a subdomain
// of it. A plain strings.HasSuffix check has no label boundary, so a
// registered rpID like "onyx.local" would also match an attacker-chosen Host
// header like "evil-onyx.local" -- requiring only a spoofed Host header, not
// any DNS control.
func hostnameMatchesRPID(hostname, rpID string) bool {
	return hostname == rpID || strings.HasSuffix(hostname, "."+rpID)
}

// originForHost builds the origin (scheme + hostname + port) that a
// dynamically-registered rpID should be allowed to authenticate from, reusing
// the scheme and port of an existing configured origin -- every origin in
// this handler is served by the same listener, so they share both. Returns
// "" if origins is empty or unparseable.
func originForHost(origins []string, hostname string) string {
	if len(origins) == 0 {
		return ""
	}
	u, err := url.Parse(origins[0])
	if err != nil || u.Scheme == "" {
		return ""
	}
	if port := u.Port(); port != "" {
		return fmt.Sprintf("%s://%s:%s", u.Scheme, hostname, port)
	}
	return fmt.Sprintf("%s://%s", u.Scheme, hostname)
}

// servingRPID is the RP ID credentials are recorded and filtered under for r:
// the exact proxy host, or "" for the LAN instances.
func (h *Handler) servingRPID(r *http.Request) string {
	if h.isProxyRequest(r) {
		return proxyLookupKey(r)
	}
	return ""
}

// SessionPolicy is the cookie policy and lifetime of a session minted for r:
// 12 hours with the Lax proxy policy on a proxy RP ID, 30 days with the Strict
// remote policy elsewhere.
func (h *Handler) SessionPolicy(r *http.Request) (CookiePolicy, time.Duration) {
	if h.isProxyRequest(r) {
		return CookiePolicyPasskeyProxy, proxySessionTTL
	}
	return CookiePolicyPasskeyRemote, authTokenTTL
}

// mintSession issues a passkey session sized by r's RP ID.
func (h *Handler) mintSession(r *http.Request) (string, error) {
	_, ttl := h.SessionPolicy(r)
	token, err := h.session.CreateAuthSessionRP(ttl, SessionMethodPasskey, h.servingRPID(r))
	if err != nil {
		return "", fmt.Errorf("create auth session: %w", err)
	}
	return token, nil
}

// hasLiveSession reports whether r already carries a valid auth session.
func (h *Handler) hasLiveSession(r *http.Request) bool {
	token, err := getAuthToken(r, h.session.ValidateAuthSession)
	return err == nil && h.session.ValidateAuthSession(token)
}

var (
	// errCeremonyRPMismatch: go-webauthn takes shouldVerifyUser from the begin-time
	// data, so a ceremony begun on a UV-optional RP must not finish on a proxy RP.
	errCeremonyRPMismatch = errors.New("ceremony was begun on a different address")
	// errUserVerificationRequired backs up the library's own UV check on a proxy RP.
	errUserVerificationRequired = errors.New("user verification required on this address")
)

// BeginRegistration starts a passkey registration ceremony.
func (h *Handler) BeginRegistration(r *http.Request) (*webauthn.SessionData, interface{}, string, error) {
	wa, err := h.webauthnForHost(r)
	if err != nil {
		return nil, nil, "", err
	}
	user := newLocalUserForRP(h.store, h.servingRPID(r))

	creation, sessionData, err := wa.BeginRegistration(user)
	if err != nil {
		return nil, nil, "", fmt.Errorf("begin registration: %w", err)
	}

	key, err := h.session.StoreCeremonyForRP(ceremonyRegister, *sessionData, h.servingRPID(r))
	if err != nil {
		return nil, nil, "", fmt.Errorf("store ceremony: %w", err)
	}

	return sessionData, creation, key, nil
}

// FinishRegistration completes the registration ceremony and records the
// credential under the serving RP ID. displayName is the label provided during
// invite generation; empty string is accepted. It always mints a session, as the
// LAN flow always has, except when keepSession is set and r already carries a
// live one: then it returns ("", false, nil) and leaves that session untouched.
func (h *Handler) FinishRegistration(ceremonyKey string, r *http.Request, displayName string, keepSession bool) (token string, minted bool, err error) {
	wa, err := h.webauthnForHost(r)
	if err != nil {
		return "", false, err
	}

	sessionData, beganOn, ok := h.session.GetCeremonyForRP(ceremonyKey)
	if !ok {
		return "", false, fmt.Errorf("ceremony session not found or expired")
	}

	rpID := h.servingRPID(r)
	if beganOn != rpID {
		return "", false, errCeremonyRPMismatch
	}
	cred, err := wa.FinishRegistration(newLocalUserForRP(h.store, rpID), sessionData, r)
	if err != nil {
		return "", false, fmt.Errorf("finish registration: %w", err)
	}
	if rpID != "" && !cred.Flags.UserVerified {
		return "", false, errUserVerificationRequired
	}

	if err := h.store.AddCredential(*cred, displayName, rpID); err != nil {
		return "", false, fmt.Errorf("persist credential: %w", err)
	}
	log.Info("auth: new passkey registered", "credential_id", fmt.Sprintf("%x", cred.ID), "rp_id", rpID)

	if keepSession && h.hasLiveSession(r) {
		return "", false, nil
	}
	token, err = h.mintSession(r)
	if err != nil {
		return "", false, err
	}
	return token, true, nil
}

// BeginLogin starts a passkey login ceremony offering only the serving RP ID's
// credentials.
func (h *Handler) BeginLogin(r *http.Request) (interface{}, string, error) {
	wa, err := h.webauthnForHost(r)
	if err != nil {
		return nil, "", err
	}
	user := newLocalUserForRP(h.store, h.servingRPID(r))

	assertion, sessionData, err := wa.BeginLogin(user, h.loginOptions(r)...)
	if err != nil {
		return nil, "", fmt.Errorf("begin login: %w", err)
	}

	key, err := h.session.StoreCeremonyForRP(ceremonyLogin, *sessionData, h.servingRPID(r))
	if err != nil {
		return nil, "", fmt.Errorf("store ceremony: %w", err)
	}

	return assertion, key, nil
}

// loginOptions requires user verification on a proxy RP ID and leaves the LAN
// RP IDs at the library default.
func (h *Handler) loginOptions(r *http.Request) []webauthn.LoginOption {
	if h.isProxyRequest(r) {
		return []webauthn.LoginOption{webauthn.WithUserVerification(protocol.VerificationRequired)}
	}
	return nil
}

// FinishLogin completes the login ceremony. It looks the credential up among
// all stored ones on purpose: hiding other origins' credentials in BeginLogin is
// not the defence; the ceremony's RP binding and go-webauthn's rpIdHash check are.
func (h *Handler) FinishLogin(ceremonyKey string, r *http.Request) (string, error) {
	wa, err := h.webauthnForHost(r)
	if err != nil {
		return "", err
	}
	sessionData, beganOn, ok := h.session.GetCeremonyForRP(ceremonyKey)
	if !ok {
		return "", fmt.Errorf("ceremony session not found or expired")
	}
	if beganOn != h.servingRPID(r) {
		return "", errCeremonyRPMismatch
	}

	user := newLocalUser(h.store)
	cred, err := wa.FinishLogin(user, sessionData, r)
	if err != nil {
		return "", fmt.Errorf("finish login: %w", err)
	}
	if h.isProxyRequest(r) && !cred.Flags.UserVerified {
		return "", errUserVerificationRequired
	}

	// Update sign count to detect cloned authenticators.
	if updateErr := h.store.UpdateCredential(*cred); updateErr != nil {
		log.Warn("auth: failed to update credential sign count", "err", updateErr)
	}

	token, err := h.mintSession(r)
	if err != nil {
		return "", err
	}

	log.Info("auth: login successful", "credential_id", fmt.Sprintf("%x", cred.ID))
	return token, nil
}
