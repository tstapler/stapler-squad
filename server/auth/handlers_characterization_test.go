package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCharacterizationHandlers(t *testing.T, requireLocalAuth bool) *httpHandlers {
	t.Helper()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)
	return &httpHandlers{
		sessions:         sm,
		store:            &CredentialStore{},
		setup:            NewSetupManager(),
		requireLocalAuth: requireLocalAuth,
	}
}

func TestHttpHandlersLogout_ShouldKeepSecureStrictClear_WhenBeforeAndAfterExtraction(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)
	h.listener = stampedAs(ListenerRemote)
	token, err := h.sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.TLS = &tls.ConnectionState{}
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: token})
	rec := httptest.NewRecorder()
	h.logout(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	c := cookies[0]
	assert.Equal(t, AuthCookieName, c.Name)
	assert.Less(t, c.MaxAge, 0)
	assert.Equal(t, "/", c.Path)
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteStrictMode, c.SameSite)
	assert.False(t, h.sessions.ValidateAuthSession(token), "session must be revoked")
}

func TestHttpHandlersLogout_ShouldRevokeEveryPresentedCookie_WhenTwoCsAuthCookiesSent(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)
	first, err := h.sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	second, err := h.sessions.CreateAuthSession(SessionMethodPasskey)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: first})
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: second})
	rec := httptest.NewRecorder()
	h.logout(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, h.sessions.ValidateAuthSession(first))
	assert.False(t, h.sessions.ValidateAuthSession(second))
}

func TestHttpHandlersLogout_ShouldRevokeCookieAndBearer_WhenBothPresented(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)
	cookie, err := h.sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	bearer, err := h.sessions.CreateAuthSession(SessionMethodPasskey)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: cookie})
	req.Header.Set("Authorization", "Bearer "+bearer)
	rec := httptest.NewRecorder()
	h.logout(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, h.sessions.ValidateAuthSession(cookie))
	assert.False(t, h.sessions.ValidateAuthSession(bearer), "the remote handler revokes a Bearer even when cookies are present")
}

func TestHttpHandlersStatus_ShouldKeepFourBaseKeysExactly_WhenWaNilAndRequireLocalAuth(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, true)

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.status(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"auth_enabled":true,"has_credentials":false,"authenticated":false,"setup_active":false,"login_methods":["local_code"]}`, rec.Body.String())
}

func TestHttpHandlersStatus_ShouldKeepLoopbackShortcut_WhenNoAuth(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.status(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"auth_enabled":false,"has_credentials":false,"authenticated":true,"setup_active":false,"login_methods":[]}`, rec.Body.String())
}

func TestHttpHandlersLogout_ShouldNotSetSecure_When_UnstampedPlainLoopbackAndStillRevoke(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)
	h.listener = stampedAs(ListenerLocal)
	token, err := h.sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: token})
	rec := httptest.NewRecorder()
	h.logout(rec, req)

	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.False(t, cookies[0].Secure)
	assert.Less(t, cookies[0].MaxAge, 0)
	assert.False(t, h.sessions.ValidateAuthSession(token), "session must be revoked")
}

// A browser holding a Strict+Secure cookie sends only name and value; the clear
// must still target the same name and path and revoke, whatever the request's
// own attributes.
func TestHttpHandlersLogout_ShouldClearAndRevoke_When_StrictSecureCookieSentFromUnstampedRequest(t *testing.T) {
	t.Parallel()
	h := newCharacterizationHandlers(t, false)
	h.listener = stampedAs(ListenerUnknown)
	token, err := h.sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "localhost:8543"
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: token})
	rec := httptest.NewRecorder()
	h.logout(rec, req)

	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, AuthCookieName, cookies[0].Name)
	assert.Equal(t, "/", cookies[0].Path)
	assert.Empty(t, cookies[0].Value)
	assert.Less(t, cookies[0].MaxAge, 0)
	assert.False(t, h.sessions.ValidateAuthSession(token), "session must be revoked")
}
