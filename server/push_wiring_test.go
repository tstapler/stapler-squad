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
	"github.com/tstapler/stapler-squad/server/services/access"
)

func TestPushSubscription_should_EndWithTheSignIn_When_TheOwnerLogsOut(t *testing.T) {
	t.Parallel()
	sessions := serverauth.NewSessionManager(filepath.Join(t.TempDir(), "sessions.json"))
	t.Cleanup(sessions.Close)
	token, err := sessions.CreateAuthSession(serverauth.SessionMethodPasskey)
	require.NoError(t, err)
	srv := &Server{mux: http.NewServeMux(), pushService: push.NewPushService(t.TempDir())}
	srv.pushService.SetChecks(func() bool { return true })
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

func TestPushRegistration_should_NotCountAsLocal_When_TheRequestIsProxiedOrFromAnotherHost(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	for name, tc := range map[string]struct {
		peer, forwarded string
		local           bool
	}{
		"direct loopback": {peer: "127.0.0.1:5000", local: true},
		"proxied":         {peer: "127.0.0.1:5000", forwarded: "203.0.113.7"},
		"another host":    {peer: "192.168.1.20:5000"},
	} {
		var got push.Registration
		h := access.WithRequestRecord(access.ListenerLocal, false)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = srv.pushRegistration(r)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", nil)
		req.RemoteAddr = tc.peer
		if tc.forwarded != "" {
			req.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		assert.Equal(t, tc.local, got.Local, name)
	}
}
