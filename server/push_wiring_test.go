package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/push"
)

func TestPushSubscription_should_EndWithTheSignIn_When_TheOwnerLogsOut(t *testing.T) {
	t.Parallel()
	sessions := serverauth.NewSessionManager(filepath.Join(t.TempDir(), "sessions.json"))
	t.Cleanup(sessions.Close)
	token, err := sessions.CreateAuthSession(serverauth.SessionMethodPasskey)
	require.NoError(t, err)
	srv := &Server{mux: http.NewServeMux(), pushService: push.NewPushService(t.TempDir())}
	srv.SetPushSessionRegistry(sessions)
	handler := push.NewPushHandler(srv.pushService)
	handler.SetRegistrar(srv.pushRegistration)
	handler.RegisterRoutes(srv.mux)

	req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", strings.NewReader(
		`{"endpoint":"https://fcm.googleapis.com/x","keys":{"p256dh":"k","auth":"a"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: serverauth.AuthCookieName, Value: token})
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, srv.pushService.GetSubscriptions(), 1)

	sessions.RevokeAuthSession(token)

	assert.Empty(t, srv.pushService.GetSubscriptions())
}

func TestLocalChain_should_RefusePushSubscribe_When_OriginIsForeign(t *testing.T) {
	t.Parallel()
	srv, reached := newRebindingTestServer(t, "localhost:8543")
	chain := srv.localChain()

	assert.Equal(t, http.StatusForbidden, postPath(chain, "/api/push/subscribe", "localhost:8543", "https://evil.example"))
	assert.Zero(t, *reached)
}
