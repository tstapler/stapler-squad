package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testHeaderHint = ".stapler-squad/auth/local-api-token.header"

var statusEpoch = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

func newStatusSessions(t *testing.T) (*SessionManager, *fakeClock) {
	t.Helper()
	clock := &fakeClock{t: statusEpoch}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)
	return sm, clock
}

func newStatusLocalLogin(t *testing.T, opts ...LocalLoginOption) (*LocalLogin, *SessionManager, *fakeClock) {
	t.Helper()
	sm, clock := newStatusSessions(t)
	return NewLocalLogin(sm, NewLocalValidator(sm, "rawtok"), opts...), sm, clock
}

func newStatusHandlers(sm *SessionManager, wa *Handler, requireLocalAuth, withCreds bool, hint string) *httpHandlers {
	store := &CredentialStore{}
	if withCreds {
		store.data.Credentials = []storedCredential{{}}
	}
	return &httpHandlers{
		wa: wa, sessions: sm, store: store, setup: NewSetupManager(),
		requireLocalAuth: requireLocalAuth, listener: DefaultListenerResolver, headerHint: hint,
	}
}

type statusReq struct {
	cookie string
	bearer string
	addr   string
}

func getStatus(t *testing.T, h http.HandlerFunc, sr statusReq) (map[string]interface{}, http.Header) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	r.RemoteAddr = "203.0.113.9:4000"
	if sr.addr != "" {
		r.RemoteAddr = sr.addr
	}
	if sr.cookie != "" {
		r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: sr.cookie})
	}
	if sr.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+sr.bearer)
	}
	w := httptest.NewRecorder()
	h(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out, w.Header()
}

func keysOf(m map[string]interface{}) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func TestLocalLoginStatus_ShouldIncludeMethodExpiresAtAndSeconds_WhenCookieSessionLive(t *testing.T) {
	t.Parallel()
	l, sm, clock := newStatusLocalLogin(t)
	tok, err := sm.CreateAuthSessionTTL(12*time.Hour, SessionMethodLocalCode)
	require.NoError(t, err)
	// 12h session with 41m30s left.
	clock.Advance(12*time.Hour - 41*time.Minute - 30*time.Second)

	got, _ := getStatus(t, l.status, statusReq{cookie: tok})

	assert.Equal(t, true, got["authenticated"])
	assert.Equal(t, "local_code", got["method"])
	assert.EqualValues(t, 2490, got["expires_in_seconds"])
	assert.Equal(t, "2026-11-25T22:00:00Z", got["expires_at"])
	assert.Equal(t, []interface{}{"local_code"}, got["login_methods"])
}

func TestLocalLoginStatus_ShouldOmitMethodAndExpiry_WhenAnonymous(t *testing.T) {
	t.Parallel()
	l, _, _ := newStatusLocalLogin(t)
	got, _ := getStatus(t, l.status, statusReq{})
	assert.Equal(t, []string{"auth_enabled", "authenticated", "has_credentials", "login_methods", "setup_active"}, keysOf(got))
	assert.Equal(t, false, got["authenticated"])
	assert.Equal(t, false, got["has_credentials"], "has_credentials is always false on LocalLogin")
}

func TestLocalLoginStatus_ShouldReportTokenWithoutExpiry_WhenCookieHoldsRawLocalToken(t *testing.T) {
	t.Parallel()
	l, _, _ := newStatusLocalLogin(t)
	got, _ := getStatus(t, l.status, statusReq{cookie: "rawtok"})
	assert.Equal(t, true, got["authenticated"])
	assert.Equal(t, "token", got["method"])
	assert.NotContains(t, got, "expires_at")
	assert.NotContains(t, got, "expires_in_seconds")
}

func TestLocalLoginStatus_ShouldOmitMethod_WhenBearerOnly(t *testing.T) {
	t.Parallel()
	l, sm, _ := newStatusLocalLogin(t)
	tok, err := sm.CreateAuthSessionTTL(time.Hour, SessionMethodLocalCode)
	require.NoError(t, err)
	got, _ := getStatus(t, l.status, statusReq{bearer: tok})
	assert.Equal(t, true, got["authenticated"])
	assert.NotContains(t, got, "method")
	assert.NotContains(t, got, "expires_at")
	assert.NotContains(t, got, "expires_in_seconds")
}

func TestStatus_ShouldSetNoStoreAndVaryCookie_WhenAnyResponse(t *testing.T) {
	t.Parallel()
	l, sm, _ := newStatusLocalLogin(t)
	h := newStatusHandlers(sm, nil, true, false, "")
	loopback := newStatusHandlers(sm, nil, false, false, "")
	for name, fn := range map[string]http.HandlerFunc{"local": l.status, "handlers": h.status, "shortcut": loopback.status} {
		_, hdr := getStatus(t, fn, statusReq{addr: "127.0.0.1:1"})
		assert.Equal(t, "no-store", hdr.Get("Cache-Control"), name)
		assert.Contains(t, hdr.Values("Vary"), "Cookie", name)
		assert.Contains(t, hdr.Values("Vary"), "Authorization", name)
	}
}

func TestStatus_ShouldNeverReturnNegativeSeconds_WhenSessionPastExpiry(t *testing.T) {
	t.Parallel()
	assert.EqualValues(t, 0, secondsUntil(statusEpoch, statusEpoch.Add(time.Hour)))
	assert.EqualValues(t, 0, secondsUntil(statusEpoch, statusEpoch))
	assert.EqualValues(t, 1, secondsUntil(statusEpoch.Add(time.Millisecond), statusEpoch), "ceil")
	assert.EqualValues(t, 2490, secondsUntil(statusEpoch.Add(2490*time.Second), statusEpoch))
}

func TestHandlersStatus_ShouldMatchLocalLoginStatus_WhenSameSessionCookie(t *testing.T) {
	t.Parallel()
	l, sm, clock := newStatusLocalLogin(t)
	tok, err := sm.CreateAuthSessionTTL(12*time.Hour, SessionMethodLocalCode)
	require.NoError(t, err)
	clock.Advance(time.Hour)
	h := newStatusHandlers(sm, nil, true, false, "")

	fromLocal, _ := getStatus(t, l.status, statusReq{cookie: tok})
	fromHandlers, _ := getStatus(t, h.status, statusReq{cookie: tok})

	for _, k := range []string{"authenticated", "method", "expires_at", "expires_in_seconds", "login_methods"} {
		assert.Equal(t, fromLocal[k], fromHandlers[k], k)
	}
}

func TestStatus_ShouldListLocalCodeAndPasskey_WhenPasskeyPlusTokenCombination(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	h := newStatusHandlers(sm, &Handler{}, true, true, "")

	got, _ := getStatus(t, h.status, statusReq{})
	assert.Equal(t, []interface{}{"local_code", "passkey"}, got["login_methods"])
	assert.Equal(t, true, got["has_credentials"])
	assert.Equal(t, true, got["auth_enabled"])
	assert.Equal(t, false, got["authenticated"])
	assert.Equal(t, false, got["setup_active"])

	// Pinned limitation: httpHandlers has no LocalValidator, so a raw-token cookie is not authenticated.
	raw, _ := getStatus(t, h.status, statusReq{cookie: "rawtok"})
	assert.Equal(t, false, raw["authenticated"])
	assert.NotContains(t, raw, "method")
}

func TestStatus_ShouldKeepFourBaseKeysAndListPasskey_WhenPasskeyOnlyMode(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	h := newStatusHandlers(sm, &Handler{}, false, true, "")
	got, _ := getStatus(t, h.status, statusReq{})
	assert.Equal(t, []interface{}{"passkey"}, got["login_methods"])
	assert.Equal(t, true, got["auth_enabled"])
	assert.Equal(t, true, got["has_credentials"])
	assert.Equal(t, false, got["authenticated"])
	assert.Equal(t, false, got["setup_active"])
}

func TestStatus_ShouldKeepHasCredentialsAndSetupActivePerHandler_WhenLocalLoginVsHttpHandlers(t *testing.T) {
	t.Parallel()
	l, sm, _ := newStatusLocalLogin(t)
	h := newStatusHandlers(sm, nil, true, true, "")
	h.setup.mu.Lock()
	h.setup.token = "setup"
	h.setup.expiresAt = time.Now().Add(time.Hour)
	h.setup.mu.Unlock()

	fromLocal, _ := getStatus(t, l.status, statusReq{})
	fromHandlers, _ := getStatus(t, h.status, statusReq{})
	assert.Equal(t, false, fromLocal["has_credentials"])
	assert.Equal(t, false, fromLocal["setup_active"])
	assert.Equal(t, true, fromHandlers["has_credentials"])
	assert.Equal(t, true, fromHandlers["setup_active"])
}

func TestStatus_ShouldListEmptyLoginMethods_WhenLoopbackNoAuthShortcut(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	h := newStatusHandlers(sm, nil, false, false, testHeaderHint)
	got, _ := getStatus(t, h.status, statusReq{addr: "127.0.0.1:5000"})
	assert.Equal(t, []interface{}{}, got["login_methods"])
	assert.Equal(t, true, got["authenticated"])
	assert.NotContains(t, got, "method")
	assert.NotContains(t, got, "expires_at")
	assert.NotContains(t, got, "expires_in_seconds")
	assert.NotContains(t, got, "local_token_header_hint")
}

func TestStatus_ShouldEmitHeaderHint_WhenRequireLocalAuthOn(t *testing.T) {
	t.Parallel()
	home := "/home/dev"
	cases := map[string]string{
		"/home/dev/.stapler-squad/auth/local-api-token.header":                   ".stapler-squad/auth/local-api-token.header",
		"/home/dev/.stapler-squad/instances/dev/auth/local-api-token.header":     ".stapler-squad/instances/dev/auth/local-api-token.header",
		"/home/dev/.stapler-squad/workspaces/ab12cd/auth/local-api-token.header": ".stapler-squad/workspaces/ab12cd/auth/local-api-token.header",
		"/elsewhere/.stapler-squad/auth/local-api-token.header":                  "",
		"/home/dev/../root/auth/local-api-token.header":                          "",
		"/home/dev/.stapler squad/auth/local-api-token.header":                   "",
		"/home/dev/.stapler-squad/$(touch x)/auth/local-api-token.header":        "",
		"/home/devious/.stapler-squad/auth/local-api-token.header":               "",
	}
	for path, want := range cases {
		hint := HeaderHint(path, home)
		assert.Equal(t, want, hint, path)

		l, sm, _ := newStatusLocalLogin(t, WithLoginHeaderHint(hint))
		got, _ := getStatus(t, l.status, statusReq{})
		if want == "" {
			assert.NotContains(t, got, "local_token_header_hint", path)
			continue
		}
		assert.Equal(t, want, got["local_token_header_hint"], path)
		assert.Equal(t, []string{"auth_enabled", "authenticated", "has_credentials", "local_token_header_hint", "login_methods", "setup_active"}, keysOf(got))

		h := newStatusHandlers(sm, nil, true, false, hint)
		gotH, _ := getStatus(t, h.status, statusReq{})
		assert.Equal(t, want, gotH["local_token_header_hint"], path)
	}
}

func TestStatus_ShouldOmitHeaderHint_WhenPasskeyOnlyMode(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	h := newStatusHandlers(sm, &Handler{}, false, true, testHeaderHint)
	got, _ := getStatus(t, h.status, statusReq{})
	assert.Equal(t, []string{"auth_enabled", "authenticated", "has_credentials", "login_methods", "setup_active"}, keysOf(got))
}

func TestHeaderHint_ShouldReturnEmpty_WhenHomeIsRootOrEmpty(t *testing.T) {
	t.Parallel()
	path := "/.stapler-squad/auth/local-api-token.header"
	assert.Equal(t, "", HeaderHint(path, "/"))
	assert.Equal(t, "", HeaderHint(path, ""))
	assert.Equal(t, "", HeaderHint(path, "//"))
}

func TestSetLoginMethods_ShouldOmitHeaderHint_WhenLocalCodeNotListed(t *testing.T) {
	t.Parallel()
	var s SessionStatus
	s.setLoginMethods([]string{"passkey"}, testHeaderHint)
	assert.Empty(t, s.LocalTokenHeaderHint)
}

func TestStatus_ShouldAuthenticate_When_StaleThenLiveOrLiveThenStaleCookie(t *testing.T) {
	t.Parallel()
	l, sm, _ := newStatusLocalLogin(t)
	live, err := sm.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	h := newStatusHandlers(sm, nil, true, false, "")

	for name, fn := range map[string]http.HandlerFunc{"local": l.status, "handlers": h.status} {
		for order, values := range map[string][]string{"stale first": {"stale", live}, "live first": {live, "stale"}} {
			r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
			r.RemoteAddr = "203.0.113.9:4000"
			for _, v := range values {
				r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: v})
			}
			w := httptest.NewRecorder()
			fn(w, r)
			var out map[string]interface{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
			assert.Equal(t, true, out["authenticated"], name+" "+order)
			assert.Equal(t, string(SessionMethodLocalCode), out["method"], name+" "+order)
		}
	}
}

func TestStatus_ShouldReportUnauthenticated_When_OnlyStaleEmptyOrWrongCaseCookies(t *testing.T) {
	t.Parallel()
	l, sm, _ := newStatusLocalLogin(t)
	live, err := sm.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	r.RemoteAddr = "203.0.113.9:4000"
	r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: "stale"})
	r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: ""})
	r.AddCookie(&http.Cookie{Name: "CS_AUTH", Value: live})
	w := httptest.NewRecorder()
	l.status(w, r)
	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, false, out["authenticated"])
}
