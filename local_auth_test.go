package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
