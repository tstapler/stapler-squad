package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requestWithCsAuth(method, target string, values ...string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	for _, v := range values {
		r.AddCookie(&http.Cookie{Name: AuthCookieName, Value: v})
	}
	return r
}

func TestGetAuthToken_ShouldAuthoriseCredentialsAndRegistration_When_StaleThenLiveCookie(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	live, err := sm.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	h := newStatusHandlers(sm, nil, true, false, "")

	for name, values := range map[string][]string{
		"stale then live": {"stale", live},
		"live then stale": {live, "stale"},
	} {
		token, err := getAuthToken(requestWithCsAuth(http.MethodGet, "/", values...), sm.ValidateAuthSession)
		require.NoError(t, err, name)
		assert.Equal(t, live, token, name)
		assert.True(t, h.isAuthorised(requestWithCsAuth(http.MethodPost, "/auth/register/begin", values...)), name)
		assert.True(t, h.isAuthorisedBySession(requestWithCsAuth(http.MethodGet, "/auth/credentials", values...)), name)

		mux := http.NewServeMux()
		mux.HandleFunc("POST /auth/credentials/{id}/revoke", h.revokeCredential)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, requestWithCsAuth(http.MethodPost, "/auth/credentials/zz/revoke", values...))
		assert.NotEqual(t, http.StatusUnauthorized, rec.Code, name+": revoke must pass the session gate")
	}
}

func TestGetAuthToken_ShouldReturnFirstCookieOrBearer_When_NoValidatorOrNoCookie(t *testing.T) {
	t.Parallel()
	token, err := getAuthToken(requestWithCsAuth(http.MethodGet, "/", "a", "b"), nil)
	require.NoError(t, err)
	assert.Equal(t, "a", token)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer tok")
	token, err = getAuthToken(r, func(string) bool { return false })
	require.NoError(t, err)
	assert.Equal(t, "tok", token)

	_, err = getAuthToken(requestWithCsAuth(http.MethodGet, "/", ""), nil)
	assert.Error(t, err, "empty cookie values are not credentials")
}

func TestGetAuthToken_ShouldNotAuthorise_When_OnlyStaleOrWrongCaseCookies(t *testing.T) {
	t.Parallel()
	sm, _ := newStatusSessions(t)
	live, err := sm.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	h := newStatusHandlers(sm, nil, true, false, "")

	assert.False(t, h.isAuthorisedBySession(requestWithCsAuth(http.MethodGet, "/", "stale", "")))
	assert.False(t, h.isAuthorisedBySession(requestWithCsAuth(http.MethodGet, "/", " ")))
	wrong := httptest.NewRequest(http.MethodGet, "/", nil)
	wrong.AddCookie(&http.Cookie{Name: "CS_AUTH", Value: live})
	assert.False(t, h.isAuthorisedBySession(wrong))
}

func TestAuthPackage_ShouldNotReadSingleCookie_When_SourcesScanned(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	needle := "r.Cookie" + "("
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		assert.NotContains(t, string(src), needle, "%s reads only the first cookie; use presentedSessionTokens", f)
	}
}
