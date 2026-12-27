package middleware

import (
	"context"
	"net/http"
	"path"
	"reflect"
	"strings"
)

// AuthValidator is the minimal interface the auth middleware needs from the
// session manager.
type AuthValidator interface {
	ValidateAuthSession(token string) bool
}

// AuthOption customises Auth.
type AuthOption func(*authConfig)

type authConfig struct {
	selfAuthenticated func(path string) bool
}

// WithSelfAuthenticatedPaths lets paths that authenticate every request themselves (with a
// credential the passkey session manager knows nothing about) through without a passkey
// session. match is evaluated per request, so routes registered after the middleware is built
// are honoured, and it is only ever asked about a canonical path: one that is already clean and
// carries no special escaping, so "..", "//" and %-encoded tricks can never be made to look like
// an exempt route. Everything the handler behind such a path does is that handler's
// responsibility to authenticate; this option grants nothing beyond skipping the passkey check.
func WithSelfAuthenticatedPaths(match func(path string) bool) AuthOption {
	return func(c *authConfig) { c.selfAuthenticated = match }
}

// isCanonicalPath reports whether r's path is in canonical form and so safe to match
// literally against an exemption list.
func isCanonicalPath(r *http.Request) bool {
	return r.URL.RawPath == "" && path.Clean(r.URL.Path) == r.URL.Path
}

func (c authConfig) skipsPasskey(r *http.Request) bool {
	return c.selfAuthenticated != nil && isCanonicalPath(r) && c.selfAuthenticated(r.URL.Path)
}

// AuthRequires reports whether Auth(validator) enforces authentication: false
// for a nil interface and for a typed nil pointer, which Auth would wrap.
func AuthRequires(validator AuthValidator) bool {
	if validator == nil {
		return false
	}
	v := reflect.ValueOf(validator)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return !v.IsNil()
	}
	return true
}

// Auth returns middleware that enforces authentication on all non-exempt paths.
// When auth is nil (auth disabled), the middleware is a no-op pass-through.
func Auth(validator AuthValidator, opts ...AuthOption) func(http.Handler) http.Handler {
	var cfg authConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	return func(next http.Handler) http.Handler {
		if !AuthRequires(validator) {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Always allow auth endpoints and static assets needed before login.
			if isExempt(r) || cfg.skipsPasskey(r) {
				next.ServeHTTP(w, r)
				return
			}

			kind := authenticatedKind(r, validator)
			if kind == "" {
				// API call → 401 JSON
				if isAPIPath(r.URL.Path) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":"unauthorized"}`)) //nolint:errcheck
					return
				}
				// Browser navigations → redirect to login page
				http.Redirect(w, r, loginRedirectLocation(r), http.StatusFound)
				return
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), credentialKindKey{}, kind)))
		})
	}
}

// maxCookieLookups mirrors server/auth.maxPresentedSessionTokens (see its tradeoff note).
const maxCookieLookups = 32

type credentialKindKey struct{}

// Credential kinds recorded by Auth. They say which credential was presented, nothing more: a
// session cookie can be minted from the local API token, and a bearer token may be either.
const (
	CredentialCookie = "cookie"
	CredentialBearer = "bearer"
)

// AuthCredentialKind returns the credential Auth validated for this request (CredentialCookie or
// CredentialBearer), or "" when auth is disabled or the path was exempt. "" never means "agent".
func AuthCredentialKind(ctx context.Context) string {
	v, _ := ctx.Value(credentialKindKey{}).(string)
	return v
}

// isExempt returns true for paths that must be accessible before login.
var exemptPrefixes = []string{
	"/auth/",   // all auth endpoints
	"/login",   // login page and assets
	"/health",  // health check
	"/_next/",  // Next.js build assets
	"/favicon", // browser tab icon
}

// exemptPeerPaths are host-to-host gossip endpoints. Peers are other
// stapler-squad instances with no passkey session, so they can never pass
// isAuthenticated; each handler authenticates the payload itself. Matched
// exactly, not by prefix, so nothing else under /internal/ is opened up. Paths
// must equal session.AdvertisementEndpointPath,
// session.ClaimAdvertisementEndpointPath and session.ClaimLookupEndpointPath
// (asserted in auth_test.go).
//
//   - /internal/host-advertisement is how a peer enrols in HostRegistry
//     (Ed25519 signature, TOFU-pinned key). Without the exemption no peer can
//     ever enrol, the registry stays empty and claim gossip cannot work between
//     hosts. Enrolment is open to anyone who can reach the port (the accepted
//     same-LAN threat model of ADR-002); the handler bounds body size and the
//     registry bounds entry count.
//   - /internal/claim-advertisement accepts only signed claims from enrolled
//     hosts (ClaimIndex.RecordClaim).
//   - /internal/claim-lookup requires a signed request from an enrolled host
//     (ClaimIndex.AuthorizeClaimLookup).
var exemptPeerPaths = map[string]struct{}{
	"/internal/host-advertisement":  {},
	"/internal/claim-advertisement": {},
	"/internal/claim-lookup":        {},
	// /internal/session-federation/sessions requires a signed request from an
	// enrolled host (HostRegistry.AuthorizePeerRequest) and is read-only.
	"/internal/session-federation/sessions": {},
	"/internal/session-federation/terminal": {},
	// Pairing and move endpoints authenticate by v2 peer signature plus the operator trust
	// store, and answer 404 while the config-only peer_write_channel flag is off. Exact paths
	// only: the move prefix is not exempt as a whole, so a path added later stays walled.
	"/internal/peer-pair":             {},
	"/internal/session-move/prepare":  {},
	"/internal/session-move/upload":   {},
	"/internal/session-move/import":   {},
	"/internal/session-move/activate": {},
	"/internal/session-move/abort":    {},
	"/internal/session-move/status":   {},
}

func isExempt(r *http.Request) bool {
	if isGenericWebhookDelivery(r) {
		return true
	}
	if _, ok := exemptPeerPaths[r.URL.Path]; ok {
		return true
	}
	for _, prefix := range exemptPrefixes {
		if strings.HasPrefix(r.URL.Path, prefix) {
			return true
		}
	}
	return false
}

func isGenericWebhookDelivery(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	slug, ok := strings.CutPrefix(r.URL.Path, "/webhooks/")
	return ok && slug != "" && !strings.Contains(slug, "/") && slug != "github"
}

// isAPIPath reports paths whose clients are programs, so an unauthenticated
// request gets a 401 rather than a redirect to the login page. /actuator/* is
// read by curl and the soak scripts, which cannot follow a login redirect.
func isAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/actuator/")
}

// authenticatedKind returns the credential that validated, or "".
func authenticatedKind(r *http.Request, validator AuthValidator) string {
	// Any live cs_auth wins: a stale or planted duplicate must not hide the real session. At most
	// maxCookieLookups distinct values are tried (each takes the session lock); the rest are ignored.
	tried := map[string]bool{}
	for _, cookie := range r.Cookies() {
		if cookie.Name != "cs_auth" || cookie.Value == "" || tried[cookie.Value] {
			continue
		}
		tried[cookie.Value] = true
		if validator.ValidateAuthSession(cookie.Value) {
			return CredentialCookie
		}
		if len(tried) == maxCookieLookups {
			break
		}
	}
	// Bearer token (API/headless clients)
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && auth[:7] == "Bearer " {
		if validator.ValidateAuthSession(auth[7:]) {
			return CredentialBearer
		}
	}
	return ""
}
