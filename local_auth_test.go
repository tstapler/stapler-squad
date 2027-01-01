package main

import (
	"encoding/json"
	"github.com/tstapler/stapler-squad/server/push"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/pkg/localtoken"
	"github.com/tstapler/stapler-squad/server"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/services/access"
)

func TestRequireLoopbackListenAddr(t *testing.T) {
	for _, ok := range []string{"localhost:8543", "127.0.0.1:8543", "[::1]:8543", "localhost:0"} {
		assert.NoError(t, requireLoopbackListenAddr(ok), ok)
	}
	for _, bad := range []string{"0.0.0.0:8543", ":8543", "192.168.1.5:8543", "example.com:8543", "8543", ""} {
		assert.Error(t, requireLoopbackListenAddr(bad), bad)
	}
}

func TestLocalTokenHeaderHint_ShouldFollowConfigDir_WhenDefaultInstanceAndWorkspace(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	for _, rel := range []string{".stapler-squad", ".stapler-squad/instances/dev", ".stapler-squad/workspaces/ab12cd"} {
		assert.Equal(t, rel+"/auth/local-api-token.header", localTokenHeaderHint(filepath.Join(home, rel)), rel)
	}
	assert.Empty(t, localTokenHeaderHint("/not/under/home"))
}

func TestRemoteRouteOptions_ShouldReturnWithListenerOption_WhenBuildingSharedMux(t *testing.T) {
	t.Parallel()
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	mux := http.NewServeMux()
	serverauth.RegisterRoutes(mux, nil, sessions, &serverauth.CredentialStore{}, serverauth.NewSetupManager(), serverauth.NewInviteManager(), "", "", 0,
		remoteRouteOptions(&server.Server{}, true)...)

	logoutCookie := func(listener string) *http.Cookie {
		tok, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		req.AddCookie(&http.Cookie{Name: serverauth.AuthCookieName, Value: tok})
		rec := httptest.NewRecorder()
		handler := http.Handler(mux)
		if listener != "" {
			handler = access.WithRequestRecord(listener, true)(mux)
		}
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		_, live := sessions.SessionInfo(tok)
		assert.False(t, live, "revoke happens whatever the cookie attributes")
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		return cookies[0]
	}

	remote := logoutCookie(access.ListenerRemote)
	assert.True(t, remote.Secure)
	assert.Equal(t, http.SameSiteStrictMode, remote.SameSite, "a missed WithListener would downgrade :8444 to Lax")
	for _, unstamped := range []string{"", access.ListenerLocal} {
		c := logoutCookie(unstamped)
		assert.False(t, c.Secure, "plain loopback follows the request-derived rule: %q", unstamped)
		assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	}
}

func TestRemoteRouteOptions_ShouldDowngradeRemoteLogoutToLax_When_ListenerOptionOmitted(t *testing.T) {
	t.Parallel()
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	mux := http.NewServeMux()
	opts := remoteRouteOptions(&server.Server{}, true)
	serverauth.RegisterRoutes(mux, nil, sessions, &serverauth.CredentialStore{}, serverauth.NewSetupManager(), serverauth.NewInviteManager(), "", "", 0,
		opts[:1]...) // RequireLocalAuth only: no WithListener
	tok, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: serverauth.AuthCookieName, Value: tok})
	rec := httptest.NewRecorder()
	access.WithRequestRecord(access.ListenerRemote, true)(mux).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, http.SameSiteLaxMode, cookies[0].SameSite, "without the listener option the stamp is ignored")
}

func TestListenerOf_ShouldMapStampedListenerAndNeverGuess_When_RequestUnstamped(t *testing.T) {
	t.Parallel()
	got := func(listener string) string {
		var out string
		h := access.WithRequestRecord(listener, false)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { out = listenerOf(r) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		return out
	}
	assert.Equal(t, serverauth.ListenerRemote, got(access.ListenerRemote))
	assert.Equal(t, serverauth.ListenerLocal, got(access.ListenerLocal))
	assert.Equal(t, serverauth.ListenerUnknown, listenerOf(httptest.NewRequest(http.MethodGet, "/", nil)))
}

// fakeAuthHost stands in for *server.Server: a real mux plus fixed predicates.
type fakeAuthHost struct {
	mux     *http.ServeMux
	trusted map[string]bool
	authSet bool

	ownerValid func(string) bool
}

func newFakeAuthHost(trusted ...string) *fakeAuthHost {
	f := &fakeAuthHost{mux: http.NewServeMux(), trusted: map[string]bool{}}
	for _, h := range trusted {
		f.trusted[h] = true
	}
	return f
}

func (f *fakeAuthHost) Mux() *http.ServeMux { return f.mux }
func (f *fakeAuthHost) SetupAuth(func(http.Handler) http.Handler, bool) {
	f.authSet = true
}
func (f *fakeAuthHost) SetOwnerSessionValidator(v func(string) bool) { f.ownerValid = v }
func (f *fakeAuthHost) SetPushSessionRegistry(push.SessionRegistry)  {}

func (f *fakeAuthHost) IsTrustedProxyHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return f.trusted[strings.TrimSuffix(strings.ToLower(h), ".")]
}
func (f *fakeAuthHost) IsAllowedOrigin(origin string) bool {
	return origin == "http://localhost:8543" || (strings.HasPrefix(origin, "https://") && f.trusted[strings.TrimPrefix(origin, "https://")])
}

const proxyHost = "app.example.test"

// setPasskeyProxy sets the cached flag for one non-parallel test and restores it.
func setPasskeyProxy(t *testing.T, on bool) {
	t.Helper()
	prev := passkeyProxyOn.Load()
	passkeyProxyOn.Store(on)
	t.Cleanup(func() { passkeyProxyOn.Store(prev) })
}

type muxReq struct {
	method, path, host, stamp, origin, bearer string
	cookies                                   []string
}

func (r muxReq) serve(mux http.Handler) *httptest.ResponseRecorder {
	method := r.method
	if method == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, r.path, nil)
	req.Host = r.host
	if r.origin != "" {
		req.Header.Set("Origin", r.origin)
	}
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	for _, c := range r.cookies {
		req.AddCookie(&http.Cookie{Name: serverauth.AuthCookieName, Value: c})
	}
	rec := httptest.NewRecorder()
	if r.stamp != "" {
		mux = access.WithRequestRecord(r.stamp, true)(mux)
	}
	mux.ServeHTTP(rec, req)
	return rec
}

func statusBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func newTokenOnlyStack(t *testing.T, host *fakeAuthHost, hosts ...string) (*serverauth.SessionManager, *serverauth.CredentialStore) {
	t.Helper()
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	store, err := serverauth.NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	login := serverauth.NewLocalLogin(sessions, serverauth.NewLocalValidator(sessions, "tok"))
	serverauth.RegisterLocalLoginRoutes(host.mux, login, false)
	require.NoError(t, setupProxyPasskeys(host, sessions, store, hosts))
	return sessions, store
}

func TestSetupProxyPasskeys_ShouldOwnStatusAndLogout_When_TokenOnlyTopology(t *testing.T) {
	setPasskeyProxy(t, true)
	host := newFakeAuthHost(proxyHost)
	sessions, _ := newTokenOnlyStack(t, host, proxyHost)
	t1, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)
	other, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)

	anon := statusBody(t, muxReq{path: "/auth/status", host: proxyHost, stamp: access.ListenerLocal}.serve(host.mux))
	assert.Equal(t, []any{"local_code", "passkey"}, anon["login_methods"])
	assert.Equal(t, false, anon["setup_active"], "the SetupManager is inert: no setup token can exist")
	assert.NotContains(t, anon, "method")

	authed := statusBody(t, muxReq{path: "/auth/status", host: proxyHost, stamp: access.ListenerLocal, cookies: []string{t1}}.serve(host.mux))
	assert.Equal(t, "local_code", authed["method"])
	assert.Contains(t, authed, "expires_in_seconds")

	// httpHandlers' logout also revokes the Bearer token; LocalLogin's never does,
	// so this proves which handler served the request.
	rec := muxReq{method: http.MethodPost, path: "/auth/logout", host: proxyHost, stamp: access.ListenerLocal, cookies: []string{t1}, bearer: other}.serve(host.mux)
	require.Equal(t, http.StatusOK, rec.Code)
	_, live := sessions.SessionInfo(t1)
	assert.False(t, live)
	_, live = sessions.SessionInfo(other)
	assert.False(t, live, "served by httpHandlers.logout (revokes the Bearer)")
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Less(t, cookies[0].MaxAge, 0)
	assert.Equal(t, http.SameSiteLaxMode, cookies[0].SameSite)
}

func TestSetupProxyPasskeys_ShouldRegisterRoutesOnce_And_UseOnlyTrustedHosts(t *testing.T) {
	setPasskeyProxy(t, true)
	host := newFakeAuthHost(proxyHost)
	sessions, _ := newTokenOnlyStack(t, host, proxyHost)
	t1, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)

	begin := func(h string) *httptest.ResponseRecorder {
		return muxReq{method: http.MethodPost, path: "/auth/register/begin", host: h, stamp: access.ListenerLocal, origin: "https://" + h, cookies: []string{t1}}.serve(host.mux)
	}
	rec := begin(proxyHost)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"id":"`+proxyHost+`"`)
	assert.NotEqual(t, http.StatusOK, begin("other.example.test").Code, "only trusted hosts are RP IDs")
	assert.NotEqual(t, http.StatusOK, begin("x."+proxyHost).Code, "no suffix matching for a proxy RP ID")

	_, pattern := host.mux.Handler(httptest.NewRequest(http.MethodPost, "/auth/register/begin", nil))
	assert.Equal(t, "/auth/register/begin", pattern)
	assert.Panics(t, func() {
		_ = setupProxyPasskeys(host, sessions, &serverauth.CredentialStore{}, []string{proxyHost})
	}, "a second RegisterRoutes on one mux must not happen")
}

func TestSetupProxyPasskeys_ShouldMountNothing_When_NoTrustedHost(t *testing.T) {
	setPasskeyProxy(t, true)
	host := newFakeAuthHost()
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	require.NoError(t, setupProxyPasskeys(host, sessions, &serverauth.CredentialStore{}, nil))
	rec := muxReq{method: http.MethodPost, path: "/auth/register/begin", host: "localhost:8543"}.serve(host.mux)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestRemoteOnTopology_ShouldKeepSetupTokenBootstrapOnRemoteOnly_When_FlagOn(t *testing.T) {
	setPasskeyProxy(t, true)
	host := newFakeAuthHost(proxyHost)
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	store, err := serverauth.NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	wa, err := serverauth.NewHandler([]string{"onyx.local"}, []string{"https://onyx.local"}, store, sessions, nil)
	require.NoError(t, err)
	setup := serverauth.NewSetupManager()
	tok, err := setup.Init()
	require.NoError(t, err)
	serverauth.RegisterRoutes(host.mux, wa, sessions, store, setup, serverauth.NewInviteManager(), "", "", 0, remoteRouteOptions(host, true)...)
	registerProxyOrigins(wa, []string{proxyHost})

	begin := func(h, stamp string) int {
		return muxReq{method: http.MethodPost, path: "/auth/register/begin?setup_token=" + tok, host: h, stamp: stamp, origin: "https://" + h}.serve(host.mux).Code
	}
	assert.Equal(t, http.StatusUnauthorized, begin(proxyHost, access.ListenerLocal))
	assert.Equal(t, http.StatusUnauthorized, begin(proxyHost, ""), "an unstamped request is treated as local")
	assert.Equal(t, http.StatusForbidden, muxReq{method: http.MethodPost, path: "/auth/register/begin?setup_token=" + tok, host: proxyHost, stamp: access.ListenerLocal}.serve(host.mux).Code, "no Origin is refused off the remote listener")
	assert.Equal(t, http.StatusOK, begin("onyx.local", access.ListenerRemote), "the :8444 bootstrap is unchanged")
	assert.True(t, setup.IsValid(tok), "begin does not consume")

	t1, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)
	rec := muxReq{method: http.MethodPost, path: "/auth/register/begin", host: proxyHost, stamp: access.ListenerLocal, origin: "https://" + proxyHost, cookies: []string{t1}}.serve(host.mux)
	assert.Equal(t, http.StatusOK, rec.Code, "a signed-in session registers on the proxy host")
	assert.Equal(t, http.StatusForbidden, muxReq{method: http.MethodPost, path: "/auth/register/begin", host: proxyHost, stamp: access.ListenerLocal, origin: "https://evil.example.test", cookies: []string{t1}}.serve(host.mux).Code)
}

func TestRemoteOnTopology_ShouldBehaveAsMain_When_FlagOff(t *testing.T) {
	setPasskeyProxy(t, false)
	host := newFakeAuthHost(proxyHost)
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	store, err := serverauth.NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	wa, err := serverauth.NewHandler([]string{"onyx.local"}, []string{"https://onyx.local"}, store, sessions, nil)
	require.NoError(t, err)
	setup := serverauth.NewSetupManager()
	tok, err := setup.Init()
	require.NoError(t, err)
	serverauth.RegisterRoutes(host.mux, wa, sessions, store, setup, nil, "", "", 0, remoteRouteOptions(host, true)...)

	local := muxReq{method: http.MethodPost, path: "/auth/register/begin?setup_token=" + tok, host: "onyx.local", stamp: access.ListenerLocal}.serve(host.mux)
	assert.Equal(t, http.StatusOK, local.Code, "setup-token flow still works on both listeners")

	installProxyPasskeyOrigins(wa, host)
	proxy := muxReq{method: http.MethodPost, path: "/auth/register/begin?setup_token=" + tok, host: proxyHost, stamp: access.ListenerRemote}.serve(host.mux)
	assert.GreaterOrEqual(t, proxy.Code, 400, "the proxy host is not a seeded RP ID")
}

func TestInstallProxyPasskeyOrigins_ShouldRegisterOncePerHost_When_CachedFlagOnAndSkipWhenOff(t *testing.T) {
	t.Setenv(server.TrustedProxyHostsEnv, proxyHost+", "+proxyHost+",second.example.test")
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	newHandler := func() *serverauth.Handler {
		wa, err := serverauth.NewHandler([]string{"onyx.local"}, []string{"https://onyx.local"}, &serverauth.CredentialStore{}, sessions, nil)
		require.NoError(t, err)
		return wa
	}

	setPasskeyProxy(t, true)
	wa := newHandler()
	installProxyPasskeyOrigins(wa, newFakeAuthHost(proxyHost, "second.example.test"))
	assert.ErrorContains(t, wa.RegisterOrigin(proxyHost, "https://"+proxyHost), "already registered")
	assert.ErrorContains(t, wa.RegisterOrigin("second.example.test", "https://second.example.test"), "already registered")
	assert.NoError(t, wa.RegisterOrigin("third.example.test", "https://third.example.test"), "only the trusted hosts were registered")

	setPasskeyProxy(t, false)
	off := newHandler()
	installProxyPasskeyOrigins(off, newFakeAuthHost(proxyHost))
	assert.NoError(t, off.RegisterOrigin(proxyHost, "https://"+proxyHost), "cached flag off registers nothing")
}

// The flag is read once, at setupLocalAuth: flipping the live config afterwards
// must not register proxy RP IDs behind a gate that was built without them.
func TestInstallProxyPasskeyOrigins_ShouldRegisterNothing_When_LiveFlagFlipsOnAfterSetup(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	t.Setenv(server.TrustedProxyHostsEnv, proxyHost)
	setPasskeyProxy(t, false)
	cfg := &config.Config{RequireLocalAuth: true}
	require.NoError(t, setupLocalAuth(newFakeAuthHost(proxyHost), cfg, false))

	cfg.ApplyFeatureFlag(config.FeaturePasskeyProxy, true)
	require.True(t, passkeyProxyEnabled(cfg), "the live flag is now on")

	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	wa, err := serverauth.NewHandler([]string{"onyx.local"}, []string{"https://onyx.local"}, &serverauth.CredentialStore{}, sessions, nil)
	require.NoError(t, err)
	installProxyPasskeyOrigins(wa, newFakeAuthHost(proxyHost))
	assert.NoError(t, wa.RegisterOrigin(proxyHost, "https://"+proxyHost), "no proxy origin was registered by the cached-off decision")
}

// setupLocalAuth with the real wiring: the flag decides who owns /auth/status.
func TestSetupLocalAuth_ShouldHandStatusToPasskeyStack_When_FlagOnAndTokenOnly(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	t.Setenv(server.TrustedProxyHostsEnv, proxyHost)
	setPasskeyProxy(t, false)
	cfgOn := &config.Config{RequireLocalAuth: true, FeatureFlags: map[string]bool{config.FeaturePasskeyProxy: true}}
	cfgOff := &config.Config{RequireLocalAuth: true}

	methods := func(cfg *config.Config) any {
		host := newFakeAuthHost(proxyHost)
		require.NoError(t, setupLocalAuth(host, cfg, true))
		assert.True(t, host.authSet)
		return statusBody(t, muxReq{path: "/auth/status", host: proxyHost, stamp: access.ListenerLocal}.serve(host.mux))["login_methods"]
	}
	assert.Equal(t, []any{"local_code"}, methods(cfgOff), "flag off: LocalLogin still owns status")
	assert.Equal(t, []any{"local_code", "passkey"}, methods(cfgOn))
}

func TestSetupLocalAuth_ShouldMountNoPasskeyRoutes_When_FlagOnWithoutRequireLocalAuthOrWithRemoteAccess(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	t.Setenv(server.TrustedProxyHostsEnv, proxyHost)
	setPasskeyProxy(t, false)
	flag := map[string]bool{config.FeaturePasskeyProxy: true}

	noAuth := newFakeAuthHost(proxyHost)
	require.NoError(t, setupLocalAuth(noAuth, &config.Config{FeatureFlags: flag}, true))
	assert.Equal(t, []any{}, statusBody(t, muxReq{path: "/auth/status", host: proxyHost}.serve(noAuth.mux))["login_methods"])
	assert.Equal(t, http.StatusNotFound, muxReq{method: http.MethodPost, path: "/auth/register/begin", host: proxyHost}.serve(noAuth.mux).Code)

	// Remote access on: main passes withStatusRoute=false and mounts RegisterRoutes itself.
	remoteOn := newFakeAuthHost(proxyHost)
	require.NoError(t, setupLocalAuth(remoteOn, &config.Config{RequireLocalAuth: true, FeatureFlags: flag}, false))
	assert.Equal(t, http.StatusNotFound, muxReq{method: http.MethodPost, path: "/auth/register/begin", host: proxyHost}.serve(remoteOn.mux).Code)
}

// AC 2.2.3: with the flag off the proxy passkey stack is never built, so no
// passkeys.json appears in the config dir.
func TestSetupLocalAuth_ShouldNotCreatePasskeysFile_When_FlagOff(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	t.Setenv(server.TrustedProxyHostsEnv, proxyHost)
	setPasskeyProxy(t, false)
	for _, withStatus := range []bool{true, false} {
		require.NoError(t, setupLocalAuth(newFakeAuthHost(proxyHost), &config.Config{RequireLocalAuth: true}, withStatus))
	}
	require.NoError(t, setupLocalAuth(newFakeAuthHost(proxyHost), &config.Config{}, true))

	configDir, err := config.GetConfigDir()
	require.NoError(t, err)
	_, statErr := os.Stat(filepath.Join(configDir, "passkeys.json"))
	assert.True(t, os.IsNotExist(statErr), "passkeys.json must not exist with the flag off (state dir %s)", dir)
}

func TestProxyRPIDOf_ShouldReturnLowerCasedHost_When_HostIsTrustedProxyHost(t *testing.T) {
	t.Parallel()
	of := proxyRPIDOf(newFakeAuthHost(proxyHost))
	req := func(host string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Host = host
		return r
	}
	assert.Equal(t, proxyHost, of(req(proxyHost)))
	assert.Equal(t, proxyHost, of(req(proxyHost+":8543")))
	assert.Equal(t, proxyHost, of(req(proxyHost+".:8543")), "a trailing dot must stamp the same RP ID the serving RP lookup uses")
	assert.Empty(t, of(req("localhost:8543")), "a LAN host is LAN class")
}

func TestNeedsRemoteBootstrap_ShouldIgnoreProxyPasskeys_OnlyWhenProxyPasskeysOn(t *testing.T) {
	t.Parallel()
	store, err := serverauth.NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	assert.True(t, needsRemoteBootstrap(store, false))
	assert.True(t, needsRemoteBootstrap(store, true))

	require.NoError(t, store.AddCredential(webauthn.Credential{ID: []byte("proxy-cred-0001")}, "p", "proxy.example.test"))
	assert.False(t, needsRemoteBootstrap(store, false), "flag off: any passkey, as before")
	assert.True(t, needsRemoteBootstrap(store, true), "flag on: a proxy passkey cannot sign in on :8444")

	require.NoError(t, store.AddCredential(webauthn.Credential{ID: []byte("lan-cred-000001")}, "l", ""))
	assert.False(t, needsRemoteBootstrap(store, true))
}

// With require_local_auth off, owner-only actions still need a browser to sign in: the code
// routes are mounted, status reports the sign-in, and the raw local token is not a session.
func TestSetupLocalAuth_ShouldOfferOwnerSignIn_When_RequireLocalAuthOff(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	setPasskeyProxy(t, false)
	host := newFakeAuthHost()
	require.NoError(t, setupLocalAuth(host, &config.Config{}, true))
	require.False(t, host.authSet, "the listener stays open")
	require.NotNil(t, host.ownerValid)

	configDir, err := config.GetConfigDir()
	require.NoError(t, err)
	token := localtoken.FromConfigDir(configDir)
	assert.False(t, host.ownerValid(token), "the local token is not a sign-in session")

	ownerSignedIn := func(cookies ...string) any {
		return statusBody(t, muxReq{path: "/auth/status", host: "localhost:8543", cookies: cookies}.serve(host.mux))["owner_signed_in"]
	}
	assert.Nil(t, ownerSignedIn())
	assert.Nil(t, ownerSignedIn(token))

	remote := muxReq{method: http.MethodPost, path: "/auth/local-login/code", bearer: token, stamp: access.ListenerRemote}
	assert.Equal(t, http.StatusNotFound, remote.serve(host.mux).Code, "no token sign-in on the remote listener")

	mint := muxReq{method: http.MethodPost, path: "/auth/local-login/code", bearer: token, stamp: access.ListenerLocal}.serve(host.mux)
	require.Equal(t, http.StatusOK, mint.Code)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint.Body.Bytes(), &body))
	exchange := muxReq{path: "/auth/local-login?code=" + body.Code, host: "localhost:8543", stamp: access.ListenerLocal}.serve(host.mux)
	require.Equal(t, http.StatusFound, exchange.Code)
	cookies := exchange.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, host.ownerValid(cookies[0].Value))
	assert.Equal(t, true, ownerSignedIn(cookies[0].Value))
}
