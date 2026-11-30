package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/services/access"
)

// Serves POST /auth/logout through the real local and remote handler chains and
// checks the cookie attributes follow the listener stamp, not a hand-injected one.
func TestServerAuthChain_ShouldClearLogoutPerListener_WhenRealLocalAndRemoteChains(t *testing.T) {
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
