package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
)

// Serves POST /auth/logout through the real local and remote handler chains and
// checks the cookie attributes follow the listener stamp, not a hand-injected one.
func TestServerAuthChain_ShouldClearLogoutPerListener_WhenRealLocalAndRemoteChains(t *testing.T) {
	t.Parallel()
	srv, _ := newChainTestServer(t, "localhost:8543")
	sessions := auth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	listenerOf := func(r *http.Request) string {
		if rec, ok := access.RequestRecordFrom(r.Context()); ok {
			return rec.Listener
		}
		return auth.ListenerUnknown
	}
	auth.RegisterRoutes(srv.Mux(), nil, sessions, &auth.CredentialStore{}, auth.NewSetupManager(), auth.NewInviteManager(), "", "", 0,
		auth.WithListener(listenerOf), auth.WithTrustedProxyHost(srv.IsTrustedProxyHost))

	logout := func(chain http.Handler) *http.Cookie {
		tok, err := sessions.CreateAuthSession(auth.SessionMethodLocalCode)
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		r.Host = "localhost:8543"
		r.AddCookie(&http.Cookie{Name: auth.AuthCookieName, Value: tok})
		w := httptest.NewRecorder()
		chain.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		_, live := sessions.SessionInfo(tok)
		assert.False(t, live)
		cookies := w.Result().Cookies()
		require.Len(t, cookies, 1)
		return cookies[0]
	}

	remote := logout(srv.remoteChain(nil, false))
	assert.True(t, remote.Secure)
	assert.Equal(t, http.SameSiteStrictMode, remote.SameSite)

	local := logout(srv.localChain())
	assert.False(t, local.Secure)
	assert.Equal(t, http.SameSiteLaxMode, local.SameSite)
}

const (
	chainProxyHost   = "ui.example.test"
	chainProxyOrigin = "https://ui.example.test"
	chainLocalToken  = "chain-local-token"
)

// newLocalAuthChain wires the token-mode login routes and auth middleware the
// way setupLocalAuth does, behind a trusted proxy host and one allowed origin.
func newLocalAuthChain(t *testing.T) (chain http.Handler, sessions *auth.SessionManager) {
	t.Helper()
	srv, _ := newChainTestServer(t, "localhost:8543")
	srv.SetTrustedProxyHosts([]string{chainProxyHost})
	srv.SetOrigins([]string{chainProxyOrigin})
	sessions = auth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	validator := auth.NewLocalValidator(sessions, chainLocalToken)
	listenerOf := func(r *http.Request) string {
		if rec, ok := access.RequestRecordFrom(r.Context()); ok {
			return rec.Listener
		}
		return auth.ListenerUnknown
	}
	login := auth.NewLocalLogin(sessions, validator,
		auth.WithLoginListener(listenerOf),
		auth.WithLoginTrustedProxyHost(srv.IsTrustedProxyHost),
		auth.WithLoginAllowedOrigin(srv.IsAllowedOrigin),
	)
	auth.RegisterLocalLoginRoutes(srv.Mux(), login, true)
	srv.SetupAuth(middleware.Auth(validator), middleware.AuthRequires(validator))
	return srv.localChain(), sessions
}

func chainDo(chain http.Handler, method, target, host string, hdr map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader("{}"))
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	chain.ServeHTTP(w, r)
	return w
}

// exchangeSignInCode mints a code with the local token and exchanges it on the
// trusted proxy host, returning the 302 recorder.
func exchangeSignInCode(t *testing.T, chain http.Handler, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	mint := chainDo(chain, http.MethodPost, "/auth/local-login/code", "localhost:8543", map[string]string{"Authorization": "Bearer " + chainLocalToken}, nil)
	require.Equal(t, http.StatusOK, mint.Code)
	var minted struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(mint.Body.Bytes(), &minted), "mint body: %s", mint.Body.String())
	require.NotEmpty(t, minted.Code)
	code := minted.Code
	return chainDo(chain, http.MethodGet, "/auth/local-login?code="+code+"&next=/sessions/abc", chainProxyHost, hdr, nil)
}

func TestServerAuthChain_ShouldExchangeStatusLogoutAndRejectAfter_WhenTrustedHostAndSignInCode(t *testing.T) {
	t.Parallel()
	chain, _ := newLocalAuthChain(t)
	fwd := map[string]string{"X-Forwarded-Proto": "https"}

	assert.Equal(t, http.StatusUnauthorized, chainDo(chain, http.MethodPost, probeProcedurePath, chainProxyHost, nil, nil).Code, "protected before sign-in")

	ex := exchangeSignInCode(t, chain, fwd)
	require.Equal(t, http.StatusFound, ex.Code)
	assert.Equal(t, "/sessions/abc", ex.Header().Get("Location"))
	cookies := ex.Result().Cookies()
	require.Len(t, cookies, 1)
	sess := &http.Cookie{Name: auth.AuthCookieName, Value: cookies[0].Value}

	status := chainDo(chain, http.MethodGet, "/auth/status", chainProxyHost, fwd, sess)
	require.Equal(t, http.StatusOK, status.Code)
	assert.Contains(t, status.Body.String(), `"authenticated":true`)
	assert.Equal(t, http.StatusOK, chainDo(chain, http.MethodPost, probeProcedurePath, chainProxyHost, fwd, sess).Code)

	out := chainDo(chain, http.MethodPost, "/auth/logout", chainProxyHost, map[string]string{"X-Forwarded-Proto": "https", "Origin": chainProxyOrigin}, sess)
	require.Equal(t, http.StatusOK, out.Code)
	assert.Equal(t, http.StatusUnauthorized, chainDo(chain, http.MethodPost, probeProcedurePath, chainProxyHost, fwd, sess).Code, "revoked session is rejected")
}

// The :8543 listener sees a rewritten Host (loopback) with the proxy's Origin.
func TestServerAuthChain_ShouldLogoutOnLocalListener_WhenAllowedOriginAndRewrittenHost(t *testing.T) {
	t.Parallel()
	chain, sessions := newLocalAuthChain(t)
	tok, err := sessions.CreateAuthSession(auth.SessionMethodLocalCode)
	require.NoError(t, err)
	sess := &http.Cookie{Name: auth.AuthCookieName, Value: tok}

	bad := chainDo(chain, http.MethodPost, "/auth/logout", "localhost:8543", map[string]string{"Origin": "https://evil.example.test"}, sess)
	assert.Equal(t, http.StatusForbidden, bad.Code)
	_, live := sessions.SessionInfo(tok)
	assert.True(t, live, "a disallowed origin must not revoke")

	out := chainDo(chain, http.MethodPost, "/auth/logout", "localhost:8543", map[string]string{"Origin": chainProxyOrigin}, sess)
	require.Equal(t, http.StatusOK, out.Code)
	_, live = sessions.SessionInfo(tok)
	assert.False(t, live)
	assert.Equal(t, http.StatusUnauthorized, chainDo(chain, http.MethodPost, probeProcedurePath, "localhost:8543", nil, sess).Code)
}

func TestServerAuthChain_ShouldSetSecureCookie_When_ForwardedHttpsOnTrustedHost(t *testing.T) {
	t.Parallel()
	chain, _ := newLocalAuthChain(t)

	https := exchangeSignInCode(t, chain, map[string]string{"X-Forwarded-Proto": "https"})
	require.Equal(t, http.StatusFound, https.Code)
	require.Len(t, https.Result().Cookies(), 1)
	assert.True(t, https.Result().Cookies()[0].Secure)
	assert.Equal(t, http.SameSiteLaxMode, https.Result().Cookies()[0].SameSite)

	plain := exchangeSignInCode(t, chain, nil)
	require.Equal(t, http.StatusFound, plain.Code)
	require.Len(t, plain.Result().Cookies(), 1)
	assert.False(t, plain.Result().Cookies()[0].Secure, "no forwarded https, no Secure")
}

func liveCookie(t *testing.T, sessions *auth.SessionManager) *http.Cookie {
	t.Helper()
	tok, err := sessions.CreateAuthSession(auth.SessionMethodLocalCode)
	require.NoError(t, err)
	return &http.Cookie{Name: auth.AuthCookieName, Value: tok}
}

// chainDoCookies is chainDo with several cookies, sent in order.
func chainDoCookies(chain http.Handler, method, target, host string, hdr map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader("{}"))
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	chain.ServeHTTP(w, r)
	return w
}

func TestServerAuthChain_ShouldRecoverStatusAndPing_When_StaleCookieBeforeLive(t *testing.T) {
	t.Parallel()
	chain, sessions := newLocalAuthChain(t)
	live := liveCookie(t, sessions)
	stale := &http.Cookie{Name: auth.AuthCookieName, Value: "stale"}
	hdr := map[string]string{"Origin": chainProxyOrigin, "X-Forwarded-Proto": "https"}

	status := chainDoCookies(chain, http.MethodGet, "/auth/status", chainProxyHost, hdr, stale, live)
	require.Equal(t, http.StatusOK, status.Code)
	assert.Contains(t, status.Body.String(), `"authenticated":true`)
	assert.Equal(t, http.StatusOK, chainDoCookies(chain, http.MethodPost, probeProcedurePath, chainProxyHost, hdr, stale, live).Code)
}

func TestServerAuthChain_ShouldRecover_When_StaleCookieSentBeforeLive(t *testing.T) {
	t.Parallel()
	chain, sessions := newLocalAuthChain(t)
	live := liveCookie(t, sessions)
	stale := &http.Cookie{Name: auth.AuthCookieName, Value: "stale"}

	for name, cookies := range map[string][]*http.Cookie{"stale only": {stale}, "two stale": {stale, {Name: auth.AuthCookieName, Value: "stale2"}}} {
		nav := chainDoCookies(chain, http.MethodGet, "/sessions/abc", chainProxyHost, nil, cookies...)
		assert.Equal(t, http.StatusFound, nav.Code, name)
		assert.Equal(t, "/login?next=%2Fsessions%2Fabc", nav.Header().Get("Location"), name)
	}
	assert.Equal(t, http.StatusOK, chainDoCookies(chain, http.MethodPost, probeProcedurePath, chainProxyHost, nil, stale, live).Code)
}

func TestServerAuthChain_ShouldReturn403_When_ForeignOriginPostsLogout(t *testing.T) {
	t.Parallel()
	chain, sessions := newLocalAuthChain(t)
	live := liveCookie(t, sessions)

	bad := chainDoCookies(chain, http.MethodPost, "/auth/logout", chainProxyHost, map[string]string{"Origin": "https://evil.example.test"}, live)
	assert.Equal(t, http.StatusForbidden, bad.Code)
	_, stillLive := sessions.SessionInfo(live.Value)
	assert.True(t, stillLive, "a foreign origin must not revoke the session")
}

func TestServerAuthChain_ShouldKeepBearerWorking_When_AnotherSessionLogsOut(t *testing.T) {
	t.Parallel()
	chain, sessions := newLocalAuthChain(t)
	bearer := map[string]string{"Authorization": "Bearer " + chainLocalToken}
	ping := func() int {
		return chainDo(chain, http.MethodPost, probeProcedurePath, "localhost:8543", bearer, nil).Code
	}
	assert.Equal(t, http.StatusOK, ping())

	other := liveCookie(t, sessions)
	out := chainDo(chain, http.MethodPost, "/auth/logout", "localhost:8543", map[string]string{"Origin": chainProxyOrigin}, other)
	require.Equal(t, http.StatusOK, out.Code)
	assert.Equal(t, http.StatusOK, ping())
}

func TestServerAuthChain_ShouldLabelLogoutLocalAndRemoteAndNeverUnknown_When_RealStartAndStartRemoteChains(t *testing.T) {
	t.Parallel()
	reader := sdkmetric.NewManualReader()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("chain-test")
	srv, _ := newChainTestServer(t, "localhost:8543")
	sessions := auth.NewSessionManager("", auth.WithMetrics(meter))
	t.Cleanup(sessions.Close)
	listenerOf := func(r *http.Request) string {
		if rec, ok := access.RequestRecordFrom(r.Context()); ok {
			return rec.Listener
		}
		return auth.ListenerUnknown
	}
	auth.RegisterRoutes(srv.Mux(), nil, sessions, &auth.CredentialStore{}, auth.NewSetupManager(), auth.NewInviteManager(), "", "", 0,
		auth.WithListener(listenerOf), auth.WithTrustedProxyHost(srv.IsTrustedProxyHost), auth.WithRouteMetrics(meter))

	for _, chain := range []http.Handler{srv.localChain(), srv.remoteChain(nil, false)} {
		r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		r.Host = "localhost:8543"
		r.AddCookie(liveCookie(t, sessions))
		w := httptest.NewRecorder()
		chain.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
	}

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	got := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "auth_logout_total" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				v, _ := dp.Attributes.Value("listener")
				got[v.AsString()] += dp.Value
			}
		}
	}
	assert.Equal(t, map[string]int64{"local": 1, "remote": 1}, got, "one point per real listener and none unknown")
}
