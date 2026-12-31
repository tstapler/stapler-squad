package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func trustedHostOnly(host string) bool {
	return host == "app.example.test" || host == "app.example.test:443"
}

func cookieReq(host, forwardedProto string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/auth/local-login", nil)
	r.Host = host
	if forwardedProto != "" {
		r.Header.Set("X-Forwarded-Proto", forwardedProto)
	}
	return r
}

func stampedAs(listener string) ListenerResolver {
	return func(*http.Request) string { return listener }
}

func TestSessionCookieAttrs_ShouldBeSecureLax_When_TrustedHostWithForwardedHttpsAndNoTls(t *testing.T) {
	t.Parallel()
	got := sessionCookieAttrs(cookieReq("app.example.test", "https"), CookiePolicyLocalCode, trustedHostOnly, DefaultListenerResolver)
	assert.Equal(t, cookieAttrs{Secure: true, SameSite: http.SameSiteLaxMode}, got)
}

func TestSessionCookieAttrs_ShouldNotBeSecure_When_LoopbackHostWithForwardedProto(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"localhost:8543", "evil.example.test"} {
		got := sessionCookieAttrs(cookieReq(host, "https"), CookiePolicyLocalCode, trustedHostOnly, DefaultListenerResolver)
		assert.False(t, got.Secure, host)
		assert.Equal(t, http.SameSiteLaxMode, got.SameSite, host)
	}
	got := sessionCookieAttrs(cookieReq("app.example.test", "http"), CookiePolicyLocalCode, trustedHostOnly, DefaultListenerResolver)
	assert.False(t, got.Secure, "trusted host without forwarded https")
	got = sessionCookieAttrs(cookieReq("app.example.test", "https"), CookiePolicyLocalCode, nil, nil)
	assert.False(t, got.Secure, "nil predicates never grant Secure")
}

func TestSessionCookieAttrs_ShouldBeSecure_When_RequestHasTls(t *testing.T) {
	t.Parallel()
	r := cookieReq("localhost:8543", "")
	r.TLS = &tls.ConnectionState{}
	got := sessionCookieAttrs(r, CookiePolicyLocalCode, trustedHostOnly, DefaultListenerResolver)
	assert.Equal(t, cookieAttrs{Secure: true, SameSite: http.SameSiteLaxMode}, got)
}

func TestSessionCookieAttrs_ShouldKeepSecureStrict_When_ListenerStampedRemote(t *testing.T) {
	t.Parallel()
	got := sessionCookieAttrs(cookieReq("localhost:8444", ""), CookiePolicyPasskeyRemote, trustedHostOnly, stampedAs(ListenerRemote))
	assert.Equal(t, cookieAttrs{Secure: true, SameSite: http.SameSiteStrictMode}, got)
}

func TestSessionCookieAttrs_ShouldFollowRequestDerivedRule_When_UnstampedLoopbackLogout(t *testing.T) {
	t.Parallel()
	for _, l := range []string{ListenerLocal, ListenerUnknown} {
		got := sessionCookieAttrs(cookieReq("localhost:8543", ""), CookiePolicyPasskeyRemote, trustedHostOnly, stampedAs(l))
		assert.Equal(t, cookieAttrs{Secure: false, SameSite: http.SameSiteLaxMode}, got, l)
	}
}

func TestSessionCookieAttrs_ShouldUseDerivedRule_When_PasskeyProxyPolicy(t *testing.T) {
	t.Parallel()
	got := sessionCookieAttrs(cookieReq("app.example.test", "https"), CookiePolicyPasskeyProxy, trustedHostOnly, DefaultListenerResolver)
	assert.Equal(t, cookieAttrs{Secure: true, SameSite: http.SameSiteLaxMode}, got)
}

func TestSessionCookieAttrs_ShouldUseDerivedRule_When_PolicyUnknown(t *testing.T) {
	t.Parallel()
	got := sessionCookieAttrs(cookieReq("app.example.test", "https"), CookiePolicy(99), trustedHostOnly, stampedAs(ListenerRemote))
	assert.Equal(t, cookieAttrs{Secure: true, SameSite: http.SameSiteLaxMode}, got)
	got = sessionCookieAttrs(cookieReq("localhost:8543", ""), CookiePolicy(99), trustedHostOnly, stampedAs(ListenerRemote))
	assert.Equal(t, cookieAttrs{Secure: false, SameSite: http.SameSiteLaxMode}, got)
}
