package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stampHeader = "X-Test-Listener"

// gateRig is the shared mux of a proxy-origin passkey stack: one Handler with a
// proxy RP ID and a LAN RP ID, a live setup token, and a resolver that reads the
// listener from a test header (absent means unknown, like an unstamped request).
type gateRig struct {
	mux      *http.ServeMux
	h        *Handler
	sessions *SessionManager
	setup    *SetupManager
	setupTok string
}

func newGateRig(t *testing.T, opts ...RouteOption) *gateRig {
	t.Helper()
	return newGateRigWith(t, nil, "", opts...)
}

// newGateRigWith also lets a test mount the invite endpoint (invites and caPath set).
func newGateRigWith(t *testing.T, invites *InviteManager, caPath string, opts ...RouteOption) *gateRig {
	t.Helper()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	setup := NewSetupManager()
	tok, err := setup.Init()
	require.NoError(t, err)
	resolver := func(r *http.Request) string {
		if v := r.Header.Get(stampHeader); v != "" {
			return v
		}
		return ListenerUnknown
	}
	base := make([]RouteOption, 0, 3+len(opts))
	base = append(base,
		WithListener(resolver),
		WithTrustedProxyHost(func(host string) bool { return strings.HasPrefix(host, proxyTestHost) }),
		WithRouteAllowedOrigin(func(o string) bool { return o == "https://"+proxyTestHost || o == "http://localhost:8543" }),
	)
	mux := http.NewServeMux()
	RegisterRoutes(mux, h, h.session, h.store, setup, invites, caPath, "", 0, append(base, opts...)...)
	return &gateRig{mux: mux, h: h, sessions: h.session, setup: setup, setupTok: tok}
}

type gateReq struct {
	method   string
	path     string
	host     string
	stamp    string
	origin   string
	cookies  []string
	query    string
	body     *bytes.Reader
	forwards bool
	// noOrigin sends no Origin on a registration request; by default those carry
	// the proxy origin, as the browser's fetch does.
	noOrigin bool
}

func (g *gateRig) do(r gateReq) *httptest.ResponseRecorder {
	target := r.path
	if r.query != "" {
		target += "?" + r.query
	}
	method := r.method
	if method == "" {
		method = http.MethodPost
	}
	var req *http.Request
	if r.body != nil {
		req = httptest.NewRequest(method, target, r.body)
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	req.Host = r.host
	if r.stamp != "" {
		req.Header.Set(stampHeader, r.stamp)
	}
	switch {
	case r.origin != "":
		req.Header.Set("Origin", r.origin)
	case strings.HasPrefix(r.path, "/auth/register/") && !r.noOrigin:
		req.Header.Set("Origin", "https://"+proxyTestHost)
	}
	if r.forwards {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	for _, c := range r.cookies {
		req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: c})
	}
	rec := httptest.NewRecorder()
	g.mux.ServeHTTP(rec, req)
	return rec
}

func (g *gateRig) session(t *testing.T) string {
	t.Helper()
	tok, err := g.sessions.CreateAuthSessionTTL(proxySessionTTL, SessionMethodLocalCode)
	require.NoError(t, err)
	return tok
}

func TestRegistrationGate_ShouldRefuseSetupTokenOnLocalAndAllowSession_When_RemoteAccessOffTopology(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	// Remote off: the SetupManager is inert, so no setup token can exist at all.
	g.setup = NewSetupManager()
	g.mux = http.NewServeMux()
	RegisterRoutes(g.mux, g.h, g.sessions, g.h.store, g.setup, nil, "", "", 0, SessionOnlyOnProxy(),
		WithListener(func(*http.Request) string { return ListenerLocal }),
		WithRouteAllowedOrigin(func(o string) bool { return o == "https://"+proxyTestHost }))
	t1 := g.session(t)

	assert.Equal(t, http.StatusUnauthorized, g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, query: "setup_token=s1"}).Code)
	rec := g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, query: "setup_token=s1", cookies: []string{t1}})
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "ceremony_key")
}

func TestRegistrationGate_ShouldBeKeyedOnListener_When_RemoteAccessOnSharedMux(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	q := "setup_token=" + g.setupTok
	begin := func(host, stamp string) int {
		return g.do(gateReq{path: "/auth/register/begin", host: host, stamp: stamp, query: q}).Code
	}
	assert.Equal(t, http.StatusUnauthorized, begin(proxyTestHost, ListenerLocal), "local listener refuses the setup token")
	assert.Equal(t, http.StatusUnauthorized, begin(proxyTestHost, ""), "an unstamped request fails closed")
	assert.Equal(t, http.StatusUnauthorized, begin(proxyTestHost, ListenerUnknown))
	assert.Equal(t, http.StatusOK, begin(lanTestHost, ListenerRemote), "the :8444 bootstrap is unchanged")
	assert.Equal(t, http.StatusForbidden, begin(proxyTestHost, ListenerRemote), "a proxy host is not served on :8444")
}

func TestRegistrationGate_ShouldFailClosed_When_ResolverMissingOrNil(t *testing.T) {
	t.Parallel()
	g := newGateRig(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, g.h, g.sessions, g.h.store, g.setup, nil, "", "", 0, SessionOnlyOnProxy()) // default resolver: unknown
	req := httptest.NewRequest(http.MethodPost, "/auth/register/begin?setup_token="+g.setupTok, nil)
	req.Host = proxyTestHost
	req.Header.Set("Origin", "https://"+proxyTestHost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code, "no origin predicate injected either: refused before any token is read")
	assert.True(t, g.setup.IsValid(g.setupTok))
}

func TestRegistrationGate_ShouldNotConsumeSetupToken_When_RefusedOrSessionAuthorised(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	t1 := g.session(t)
	q := "setup_token=" + g.setupTok + "&ceremony_key=k"

	rec := g.do(gateReq{path: "/auth/register/finish", host: proxyTestHost, stamp: ListenerLocal, query: q})
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.True(t, g.setup.IsValid(g.setupTok), "a refused request must not burn the token")

	rec = g.do(gateReq{path: "/auth/register/finish", host: proxyTestHost, stamp: ListenerLocal, query: q, cookies: []string{t1}})
	assert.Contains(t, rec.Body.String(), "ceremony session not found", "past the gate, into the ceremony")
	assert.True(t, g.setup.IsValid(g.setupTok), "setup_token is ignored before Consume when a session authorises the request")

	g.do(gateReq{path: "/auth/register/finish", host: lanTestHost, stamp: ListenerRemote, query: q, cookies: []string{t1}})
	assert.False(t, g.setup.IsValid(g.setupTok), "contrast: on the remote listener the token is consumed as before")
}

func TestRegistrationGate_ShouldReadEveryCsAuthCookie_When_StaleThenLive(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	live := g.session(t)
	for _, order := range [][]string{{"stale", live}, {live, "stale"}} {
		rec := g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, stamp: ListenerLocal, cookies: order})
		assert.Equal(t, http.StatusOK, rec.Code)
	}
}

func TestRegistrationGate_ShouldBehaveAsBefore_When_OptionOff(t *testing.T) {
	t.Parallel()
	g := newGateRig(t)
	q := "setup_token=" + g.setupTok
	for _, stamp := range []string{ListenerLocal, ""} {
		assert.Equal(t, http.StatusOK, g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, stamp: stamp, query: q}).Code, stamp)
	}
	assert.Equal(t, http.StatusOK, g.do(gateReq{path: "/auth/register/begin", host: lanTestHost, stamp: ListenerRemote, query: q}).Code)
}

func TestRegistrationGate_ShouldCheckOriginAgainstAllowedSet_When_SessionOnly(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	t1 := g.session(t)
	begin := func(origin string) int {
		return g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, stamp: ListenerLocal, origin: origin, noOrigin: origin == "", cookies: []string{t1}}).Code
	}
	assert.Equal(t, http.StatusOK, begin("https://"+proxyTestHost))
	assert.Equal(t, http.StatusForbidden, begin(""), "session-only registration requires an allowed Origin; absent is refused")
	assert.Equal(t, http.StatusForbidden, begin("https://evil.example.test"))
	assert.Equal(t, http.StatusForbidden, begin("https://primary.example.test"), "only the allowed set counts, never a primaryDomain")

	noPredicate := http.NewServeMux()
	RegisterRoutes(noPredicate, g.h, g.sessions, g.h.store, g.setup, nil, "", "", 0, SessionOnlyOnProxy(), WithListener(stampedAs(ListenerLocal)))
	req := httptest.NewRequest(http.MethodPost, "/auth/register/begin", nil)
	req.Host = proxyTestHost
	req.Header.Set("Origin", "https://"+proxyTestHost)
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: t1})
	rec := httptest.NewRecorder()
	noPredicate.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code, "no predicate injected: fail closed")
}

type beginResp struct {
	CeremonyKey string `json:"ceremony_key"`
	Options     struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	} `json:"options"`
}

func (g *gateRig) begin(t *testing.T, path string, r gateReq) beginResp {
	t.Helper()
	r.path = path
	rec := g.do(r)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out beginResp
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func TestFinishRegistration_ShouldSetNoCookieAndKeepSession_When_SessionRegistersOnProxy(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	t1 := g.session(t)
	before, ok := g.sessions.SessionInfo(t1)
	require.True(t, ok)

	b := g.begin(t, "/auth/register/begin", gateReq{host: proxyTestHost, stamp: ListenerLocal, cookies: []string{t1}})
	body := newSoftAuthenticatorID(t, 0x51).registrationBody(t, proxyTestHost, b.Options.PublicKey.Challenge, "https://"+proxyTestHost)
	rec := g.do(gateReq{path: "/auth/register/finish", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{t1}, query: "ceremony_key=" + b.CeremonyKey, body: body})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, rec.Result().Cookies(), "no replacement session is minted")
	after, ok := g.sessions.SessionInfo(t1)
	require.True(t, ok)
	assert.Equal(t, before, after)
	require.Len(t, g.h.store.data.Credentials, 1)
	assert.Equal(t, proxyTestHost, g.h.store.data.Credentials[0].RPID)
}

func TestFinishRegistration_ShouldMintStrictSession_When_SetupTokenBootstrapsOnRemoteListener(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	b := g.begin(t, "/auth/register/begin", gateReq{host: lanTestHost, stamp: ListenerRemote, query: "setup_token=" + g.setupTok})
	body := newSoftAuthenticatorID(t, 0x52).registrationBody(t, lanTestHost, b.Options.PublicKey.Challenge, "https://"+lanTestHost)
	rec := g.do(gateReq{path: "/auth/register/finish", host: lanTestHost, stamp: ListenerRemote, query: "ceremony_key=" + b.CeremonyKey + "&setup_token=" + g.setupTok, body: body})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, http.SameSiteStrictMode, cookies[0].SameSite)
	assert.Equal(t, int((30 * 24 * time.Hour).Seconds()), cookies[0].MaxAge)
	assert.False(t, g.setup.IsValid(g.setupTok), "the bootstrap consumed the token")
}

func TestFinishLogin_ShouldSetTwelveHourLaxCookie_When_LoginOnProxyOriginAndThirtyDayStrictOnLAN(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	proxyAuth, lanAuth := newSoftAuthenticatorID(t, 0x61), newSoftAuthenticatorID(t, 0x62)
	registerCredential(t, g.h, proxyTestHost, proxyAuth)
	registerCredential(t, g.h, lanTestHost, lanAuth)

	login := func(host string, a *softAuthenticator, stamp string) *http.Cookie {
		b := g.begin(t, "/auth/login/begin", gateReq{host: host, stamp: stamp})
		body := a.loginBody(t, host, b.Options.PublicKey.Challenge, "https://"+host)
		rec := g.do(gateReq{path: "/auth/login/finish", host: host, stamp: stamp, query: "ceremony_key=" + b.CeremonyKey, body: body, forwards: true})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		return cookies[0]
	}

	c := login(proxyTestHost, proxyAuth, ListenerLocal)
	assert.Equal(t, 12*3600, c.MaxAge)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.True(t, c.Secure, "trusted host with X-Forwarded-Proto https")
	info, ok := g.sessions.SessionInfo(c.Value)
	require.True(t, ok)
	assert.Equal(t, SessionMethodPasskey, info.Method)

	c = login(lanTestHost, lanAuth, ListenerRemote)
	assert.Equal(t, 30*24*3600, c.MaxAge)
	assert.Equal(t, http.SameSiteStrictMode, c.SameSite)
	assert.True(t, c.Secure)
}

func TestFinishRegistration_ShouldMintFreshStrictSession_When_FlagOffAndLiveSessionOnLAN(t *testing.T) {
	t.Parallel()
	g := newGateRig(t) // no SessionOnlyOnProxy: flag off
	t1 := g.session(t)
	b := g.begin(t, "/auth/register/begin", gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{t1}})
	body := newSoftAuthenticatorID(t, 0x53).registrationBody(t, lanTestHost, b.Options.PublicKey.Challenge, "https://"+lanTestHost)
	rec := g.do(gateReq{path: "/auth/register/finish", host: lanTestHost, stamp: ListenerRemote, cookies: []string{t1}, query: "ceremony_key=" + b.CeremonyKey, body: body})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1, "origin/main always set a cookie here")
	assert.NotEqual(t, t1, cookies[0].Value)
	assert.Equal(t, http.SameSiteStrictMode, cookies[0].SameSite)
	assert.Equal(t, int((30 * 24 * time.Hour).Seconds()), cookies[0].MaxAge)
	assert.True(t, cookies[0].Secure)
	assert.Contains(t, rec.Header().Get("Set-Cookie"), AuthCookieName+"="+cookies[0].Value)
}

func TestProxyCookie_ShouldBeSecure_When_HostIsProxyRPIDWithOrWithoutForwardedProto(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	a := newSoftAuthenticatorID(t, 0x81)
	registerCredential(t, g.h, proxyTestHost, a)
	for _, forwards := range []bool{false, true} {
		b := g.begin(t, "/auth/login/begin", gateReq{host: proxyTestHost, stamp: ListenerLocal})
		body := a.loginBody(t, proxyTestHost, b.Options.PublicKey.Challenge, "https://"+proxyTestHost)
		rec := g.do(gateReq{path: "/auth/login/finish", host: proxyTestHost, stamp: ListenerLocal, query: "ceremony_key=" + b.CeremonyKey, body: body, forwards: forwards})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.True(t, cookies[0].Secure, "forwards=%v", forwards)
		info, ok := g.sessions.SessionInfo(cookies[0].Value)
		require.True(t, ok)
		assert.True(t, cookies[0].Expires.Sub(info.ExpiresAt).Abs() < time.Second, "cookie Expires follows the session's ExpiresAt")

		out := g.do(gateReq{path: "/auth/logout", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{cookies[0].Value}, forwards: forwards})
		require.Equal(t, http.StatusOK, out.Code)
		cleared := out.Result().Cookies()
		require.Len(t, cleared, 1)
		assert.True(t, cleared[0].Secure, "a clear must be Secure too or browsers ignore it; forwards=%v", forwards)
	}
}

func TestProxyCookie_ShouldStayRequestDerived_When_HostIsNotProxyRPID(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	out := g.do(gateReq{path: "/auth/logout", host: "localhost:8543", stamp: ListenerLocal})
	cleared := out.Result().Cookies()
	require.Len(t, cleared, 1)
	assert.False(t, cleared[0].Secure, "plain-HTTP loopback keeps working")
}
