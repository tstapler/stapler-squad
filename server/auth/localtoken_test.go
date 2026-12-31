package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
)

func TestLocalValidator_should_AcceptTokenOrSession_And_RejectOthers(t *testing.T) {
	sessions := NewSessionManager("")
	t.Cleanup(sessions.Close)
	v := NewLocalValidator(sessions, "tok")
	sess, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	assert.True(t, v.ValidateAuthSession("tok"))
	assert.True(t, v.ValidateAuthSession(sess))
	assert.False(t, v.ValidateAuthSession("nope"))
	assert.False(t, v.ValidateAuthSession(""))
	assert.False(t, NewLocalValidator(nil, "").ValidateAuthSession(""), "empty token must not match empty input")
}

func newLoginHarness(t *testing.T, opts ...LocalLoginOption) (*LocalLogin, *SessionManager) {
	t.Helper()
	sessions := NewSessionManager("")
	t.Cleanup(sessions.Close)
	return NewLocalLogin(sessions, NewLocalValidator(sessions, "tok"), opts...), sessions
}

func mint(l *LocalLogin, bearer string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/auth/local-login/code", nil)
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	l.mintCode(w, r)
	return w
}

func TestLocalLogin_should_Reject_MintWithoutLocalToken(t *testing.T) {
	l, sessions := newLoginHarness(t)
	sess, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, mint(l, "").Code)
	assert.Equal(t, http.StatusUnauthorized, mint(l, "wrong").Code)
	assert.Equal(t, http.StatusUnauthorized, mint(l, sess).Code, "a browser session must not mint codes")
}

func TestLocalLogin_should_ExchangeCodeOnce_ForSessionCookie(t *testing.T) {
	l, sessions := newLoginHarness(t)
	w := mint(l, "tok")
	require.Equal(t, http.StatusOK, w.Code)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))

	exchange := func(code, next string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+code+"&next="+next, nil)
		rec := httptest.NewRecorder()
		l.exchange(rec, r)
		return rec
	}
	rec := exchange(body.Code, "/backlog?item=1")
	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/backlog?item=1", rec.Header().Get("Location"))
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].HttpOnly)
	assert.True(t, sessions.ValidateAuthSession(cookies[0].Value))

	assert.Equal(t, "/login?error=invalid_code", exchange(body.Code, "/").Header().Get("Location"), "code is single use")
}

func TestLocalLogin_should_Reject_ExpiredCode(t *testing.T) {
	l, _ := newLoginHarness(t)
	now := time.Now()
	l.now = func() time.Time { return now }
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
	l.now = func() time.Time { return now.Add(loginCodeTTL + time.Second) }
	rec := httptest.NewRecorder()
	l.exchange(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+body.Code, nil))
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/login?error=invalid_code", rec.Header().Get("Location"))
}

func TestLocalLogin_should_FallBackToRoot_When_NextIsOffOrigin(t *testing.T) {
	l, _ := newLoginHarness(t)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
	rec := httptest.NewRecorder()
	l.exchange(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+body.Code+"&next=//evil.example", nil))
	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/", rec.Header().Get("Location"))
}

func TestLocalLogin_should_NotConsumeCode_When_MethodIsHEAD(t *testing.T) {
	l, _ := newLoginHarness(t)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
	rec := httptest.NewRecorder()
	l.exchange(rec, httptest.NewRequest(http.MethodHead, "/auth/local-login?code="+body.Code, nil))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	rec = httptest.NewRecorder()
	l.exchange(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+body.Code, nil))
	assert.Equal(t, http.StatusFound, rec.Code)
}

func TestLocalLogin_should_Reject_Mint_When_ValidatorHasNoToken(t *testing.T) {
	sessions := NewSessionManager("")
	t.Cleanup(sessions.Close)
	l := NewLocalLogin(sessions, NewLocalValidator(sessions, ""))
	assert.Equal(t, http.StatusUnauthorized, mint(l, "").Code)
	r := httptest.NewRequest(http.MethodPost, "/auth/local-login/code", nil)
	r.Header.Set("Authorization", "Bearer ")
	w := httptest.NewRecorder()
	l.mintCode(w, r)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestLocalLogin_should_CapPendingCodes(t *testing.T) {
	l, _ := newLoginHarness(t)
	for i := 0; i < maxPendingLoginCodes; i++ {
		require.Equal(t, http.StatusOK, mint(l, "tok").Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, mint(l, "tok").Code)
}

func TestStatus_should_NotTrustLoopbackRemoteAddr_When_RequireLocalAuth(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	store, err := NewCredentialStore()
	require.NoError(t, err)
	sessions := NewSessionManager("")
	t.Cleanup(sessions.Close)

	status := func(requireAuth bool) map[string]interface{} {
		h := &httpHandlers{store: store, setup: NewSetupManager(), sessions: sessions, requireLocalAuth: requireAuth}
		r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		w := httptest.NewRecorder()
		h.status(w, r)
		var out map[string]interface{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	off := status(false)
	assert.Equal(t, false, off["auth_enabled"])
	assert.Equal(t, true, off["authenticated"])
	on := status(true)
	assert.Equal(t, true, on["auth_enabled"])
	assert.Equal(t, false, on["authenticated"], "loopback RemoteAddr must not imply authenticated")
}

func TestLocalLogin_should_ServeMinimalStatus_When_RegisteredWithoutPasskeySubsystem(t *testing.T) {
	l, sessions := newLoginHarness(t)
	mux := http.NewServeMux()
	RegisterLocalLoginRoutes(mux, l, true)

	get := func(cookie string) map[string]interface{} {
		r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		r.RemoteAddr = "127.0.0.1:1"
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: cookie})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		var out map[string]interface{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	assert.Equal(t, false, get("")["authenticated"])
	assert.Equal(t, true, get("")["auth_enabled"])
	sess, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	assert.Equal(t, true, get(sess)["authenticated"])

	// Without the flag the route is left to RegisterRoutes.
	bare := http.NewServeMux()
	RegisterLocalLoginRoutes(bare, l, false)
	w := httptest.NewRecorder()
	bare.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/status", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestLocalLogin_should_IssueShortLivedSessionCookie(t *testing.T) {
	l, sessions := newLoginHarness(t)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
	rec := httptest.NewRecorder()
	l.exchange(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+body.Code, nil))
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, int(localLoginSessionTTL.Seconds()), cookies[0].MaxAge)
	assert.True(t, sessions.ValidateAuthSession(cookies[0].Value))
}

const (
	testProxyHost = "app.example.test"
	testOrigin    = "https://app.example.test"
)

func newLogoutHarness(t *testing.T) (*LocalLogin, *SessionManager, *http.ServeMux) {
	t.Helper()
	l, sessions := newLoginHarness(t,
		WithLoginTrustedProxyHost(func(h string) bool { return h == testProxyHost }),
		WithLoginAllowedOrigin(func(o string) bool { return o == testOrigin || o == "http://localhost:8543" }),
	)
	mux := http.NewServeMux()
	RegisterLocalLoginRoutes(mux, l, true)
	return l, sessions, mux
}

func postLogout(mux http.Handler, host, origin string, cookies ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for _, c := range cookies {
		r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: c})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestLocalLoginLogout_ShouldRevokeAndClearCookie_WhenPostWithSession(t *testing.T) {
	t.Parallel()
	_, sessions, mux := newLogoutHarness(t)
	tok, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	rec := postLogout(mux, "localhost:8543", "", tok)

	require.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, AuthCookieName, cookies[0].Name)
	assert.Equal(t, "/", cookies[0].Path)
	assert.Less(t, cookies[0].MaxAge, 0)
	_, live := sessions.SessionInfo(tok)
	assert.False(t, live)
}

func TestLocalLoginLogout_ShouldReturn405_WhenGet(t *testing.T) {
	t.Parallel()
	_, _, mux := newLogoutHarness(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/logout", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

func TestLocalLoginLogout_ShouldReturn200_WhenNoCookie(t *testing.T) {
	t.Parallel()
	_, _, mux := newLogoutHarness(t)
	assert.Equal(t, http.StatusOK, postLogout(mux, "localhost:8543", "").Code)
}

func TestLocalLoginLogout_ShouldReturn403AndKeepSession_WhenForeignOrigin(t *testing.T) {
	t.Parallel()
	_, sessions, mux := newLogoutHarness(t)
	tok, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	cases := []struct {
		host, origin string
		want         int
	}{
		{testProxyHost, testOrigin, http.StatusOK},
		{"localhost:8543", testOrigin, http.StatusOK}, // proxy rewrote Host
		{testProxyHost, "https://evil.example.test", http.StatusForbidden},
		{"localhost:8543", "https://evil.example.test", http.StatusForbidden},
		{"localhost:8543", "null", http.StatusForbidden},
	}
	for _, c := range cases {
		keep, err := sessions.CreateAuthSession(SessionMethodLocalCode)
		require.NoError(t, err)
		assert.Equal(t, c.want, postLogout(mux, c.host, c.origin, keep).Code, "%s %s", c.host, c.origin)
		_, live := sessions.SessionInfo(keep)
		assert.Equal(t, c.want == http.StatusForbidden, live, "%s %s: session survives only on 403", c.host, c.origin)
	}
	_, live := sessions.SessionInfo(tok)
	assert.True(t, live)
}

func TestLocalLoginLogout_ShouldClearRawTokenCookieWithoutRevokingBearer_WhenRawTokenCookie(t *testing.T) {
	t.Parallel()
	l, sessions, mux := newLogoutHarness(t)
	rec := postLogout(mux, "localhost:8543", "", "tok")
	require.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Less(t, cookies[0].MaxAge, 0)
	assert.Equal(t, http.StatusOK, mint(l, "tok").Code, "the local Bearer token still works")

	// A Bearer-presented session token with no cookie is not revoked by logout.
	sess, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	r.Header.Set("Authorization", "Bearer "+sess)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	_, live := sessions.SessionInfo(sess)
	assert.True(t, live)
}

func TestLocalLoginLogout_ShouldRevokeEveryDistinctPresentedCsAuth_WhenSeveralCookies(t *testing.T) {
	t.Parallel()
	_, sessions, mux := newLogoutHarness(t)
	t1, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	t2, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, postLogout(mux, "localhost:8543", "", t1, t2, t1).Code)
	for _, tok := range []string{t1, t2} {
		_, live := sessions.SessionInfo(tok)
		assert.False(t, live)
	}
}

func TestRegisterLocalLoginRoutes_ShouldNotPanicAndLetHttpHandlersOwnLogout_WhenWithStatusFalse(t *testing.T) {
	t.Parallel()
	l, sessions := newLoginHarness(t)
	mux := http.NewServeMux()
	require.NotPanics(t, func() {
		RegisterLocalLoginRoutes(mux, l, false)
		RegisterRoutes(mux, nil, sessions, &CredentialStore{}, NewSetupManager(), NewInviteManager(), "", "", 0)
	})
	tok, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	rec := postLogout(mux, "localhost:8543", "", tok)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"ok":true}`, rec.Body.String())
	assert.Equal(t, "application/json", strings.SplitN(rec.Header().Get("Content-Type"), ";", 2)[0])
}

func TestExchange_ShouldRedirectToLoginInvalidCodeWithNext_When_CodeExpiredUsedOrUnknown(t *testing.T) {
	t.Parallel()
	l, _ := newLoginHarness(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
	l.now = func() time.Time { return now.Add(61 * time.Second) }

	get := func(code string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		l.exchange(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+code+"&next=/sessions/abc", nil))
		return rec
	}
	expired, unknown := get(body.Code), get("nope")
	for _, rec := range []*httptest.ResponseRecorder{expired, unknown} {
		assert.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "/login?error=invalid_code&next=%2Fsessions%2Fabc", rec.Header().Get("Location"))
		assert.Empty(t, rec.Result().Cookies())
		assert.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
	}
	assert.Equal(t, expired.Body.String(), unknown.Body.String(), "no oracle between expired and unknown")
}

func TestExchange_ShouldSetNoReferrerAndRevokePresentedSessions_When_ValidExchange(t *testing.T) {
	t.Parallel()
	l, sessions := newLoginHarness(t)
	old, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	var body struct{ Code string }
	require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))

	r := httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+url.QueryEscape(body.Code), nil)
	r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: old})
	rec := httptest.NewRecorder()
	l.exchange(rec, r)

	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.NotEqual(t, old, cookies[0].Value)
	_, live := sessions.SessionInfo(old)
	assert.False(t, live)
	_, live = sessions.SessionInfo(cookies[0].Value)
	assert.True(t, live)
}

func TestExchange_ShouldSetSecureLaxCookie_When_TrustedHostWithForwardedHttps(t *testing.T) {
	t.Parallel()
	l, _ := newLoginHarness(t, WithLoginTrustedProxyHost(func(h string) bool { return h == testProxyHost }))
	exchangeCookie := func(host string) *http.Cookie {
		var body struct{ Code string }
		require.NoError(t, json.Unmarshal(mint(l, "tok").Body.Bytes(), &body))
		r := httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+body.Code, nil)
		r.Host = host
		r.Header.Set("X-Forwarded-Proto", "https")
		rec := httptest.NewRecorder()
		l.exchange(rec, r)
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		return cookies[0]
	}
	proxied := exchangeCookie(testProxyHost)
	assert.True(t, proxied.Secure)
	assert.Equal(t, http.SameSiteLaxMode, proxied.SameSite)
	assert.False(t, exchangeCookie("localhost:8543").Secure)
}

func TestLogout_ShouldRevokeEveryPresentedCsAuth_When_TwoLiveCookies(t *testing.T) {
	t.Parallel()
	_, sessions, mux := newLogoutHarness(t)
	t1, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	t2, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	rec := postLogout(mux, "localhost:8543", "", t1, t2)
	require.Equal(t, http.StatusOK, rec.Code)
	for _, tok := range []string{t1, t2} {
		_, live := sessions.SessionInfo(tok)
		assert.False(t, live)
	}
	require.Len(t, rec.Result().Cookies(), 1, "one host-only clearing cookie")
	assert.Equal(t, -1, rec.Result().Cookies()[0].MaxAge)
}

func TestRegisterAuthDisabledStatusRoute_should_ServeJSON_AuthOffAndSignedIn(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	RegisterAuthDisabledStatusRoute(mux, nil, "")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/status", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "json")
	var st SessionStatus
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
	assert.False(t, st.AuthEnabled)
	assert.True(t, st.Authenticated)
	assert.Empty(t, st.LoginMethods)
}
