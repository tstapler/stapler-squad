package auth

import (
	"net/http"
	"strings"
)

// CookiePolicy names which cookie attributes a session cookie gets (ADR-002).
type CookiePolicy int

const (
	// CookiePolicyLocalCode is the token-mode exchange and logout cookie: Lax,
	// and Secure when the request is TLS or arrived through a trusted proxy host.
	CookiePolicyLocalCode CookiePolicy = iota
	// CookiePolicyPasskeyRemote is the :8444 passkey cookie: always Secure and
	// Strict, but only for requests stamped remote; others fall back to the
	// request-derived rule so a clear is not dropped on plain-HTTP loopback.
	CookiePolicyPasskeyRemote
	// CookiePolicyPasskeyProxy is passkey login on a proxy origin (Phase 2):
	// the same rule as CookiePolicyLocalCode.
	CookiePolicyPasskeyProxy
)

// cookieAttrs are the security attributes of the session cookie.
type cookieAttrs struct {
	Secure   bool
	SameSite http.SameSite
}

var passkeyRemoteAttrs = cookieAttrs{Secure: true, SameSite: http.SameSiteStrictMode}

// sessionCookieAttrs picks the cookie attributes for r under policy. The
// predicates are injected (server/auth cannot import the server package) and
// may be nil, which never grants Secure or the remote listener.
func sessionCookieAttrs(r *http.Request, policy CookiePolicy, isTrustedProxyHost func(string) bool, listener ListenerResolver) cookieAttrs {
	switch policy {
	case CookiePolicyPasskeyRemote:
		if listener != nil && listener(r) == ListenerRemote {
			return passkeyRemoteAttrs
		}
	case CookiePolicyLocalCode, CookiePolicyPasskeyProxy:
	default:
		// An unknown policy gets the request-derived rule, never a stricter or
		// looser one by accident.
	}
	return cookieAttrs{Secure: requestIsSecure(r, isTrustedProxyHost), SameSite: http.SameSiteLaxMode}
}

// requestIsSecure is true for direct TLS, or for X-Forwarded-Proto: https on a
// trusted proxy Host. The header alone is not trusted: any client can send it.
func requestIsSecure(r *http.Request, isTrustedProxyHost func(string) bool) bool {
	if r.TLS != nil {
		return true
	}
	if isTrustedProxyHost == nil || !isTrustedProxyHost(r.Host) {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}
