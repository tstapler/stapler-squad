package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
)

// /auth/status must describe what the serving listener enforces, for a direct caller and for
// one a same-host proxy forwards. Both arrive from a loopback socket peer.
func TestAuthStatus_ShouldMatchWhatTheListenerEnforces_When_PeerIsLoopback(t *testing.T) {
	t.Parallel()
	srv, _ := newChainTestServer(t, "localhost:8543")
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	serverauth.RegisterRoutes(srv.mux, &serverauth.Handler{}, sessions, &serverauth.CredentialStore{}, serverauth.NewSetupManager(),
		serverauth.NewInviteManager(), "", "localhost", 8444,
		serverauth.WithListener(func(r *http.Request) string {
			rec, _ := access.RequestRecordFrom(r.Context())
			return rec.Listener // the record's names equal serverauth's
		}))
	srv.mux.HandleFunc("/api/probe", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	local := srv.localChain()
	remote := srv.remoteChain(middleware.Auth(sessions), true)
	get := func(chain http.Handler, path, forwardedFor string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host, r.RemoteAddr = "localhost:8543", "127.0.0.1:50000"
		if forwardedFor != "" {
			r.Header.Set("X-Forwarded-For", forwardedFor)
		}
		w := httptest.NewRecorder()
		chain.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	for _, forwardedFor := range []string{"", "203.0.113.9"} {
		code, _ := get(remote, "/api/probe", forwardedFor)
		assert.Equal(t, http.StatusUnauthorized, code, "remote API, forwarded %q", forwardedFor)
		_, body := get(remote, "/auth/status", forwardedFor)
		assert.Contains(t, body, `"auth_enabled":true`, "remote status, forwarded %q", forwardedFor)
		assert.Contains(t, body, `"authenticated":false`, "remote status, forwarded %q", forwardedFor)

		code, _ = get(local, "/api/probe", forwardedFor)
		assert.Equal(t, http.StatusOK, code, "local API, forwarded %q", forwardedFor)
		_, body = get(local, "/auth/status", forwardedFor)
		assert.Contains(t, body, `"auth_enabled":false`, "local status, forwarded %q", forwardedFor)
	}
}
