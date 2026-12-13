package adminmisc

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
)

type logCall struct {
	listener     string
	requiresAuth bool
	method, path string
	peer         string
	hdr          http.Header
}

func serveLogLevel(c logCall) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	NewLogLevelHandler().RegisterRoutes(mux)
	chain := access.WithRequestRecord(c.listener, c.requiresAuth)(mux)
	chain = access.WithLocalWriteVerdictConfig(middleware.VerdictConfig{})(chain)
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"package":"session/tmux","level":"INFO"}`))
	req.Host = "localhost:8543"
	req.RemoteAddr = c.peer
	for k, v := range c.hdr {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)
	return rec
}

func TestLogLevelWrites_ShouldRefuseNonLocalCaller_When_ListenerDoesNotRequireAuth(t *testing.T) {
	t.Cleanup(func() { log.ClearPackageLevel("session/tmux") })
	for _, c := range []struct {
		name, method, path string
	}{
		{"global", http.MethodPost, "/api/debug/log-level"},
		{"package set", http.MethodPost, "/api/debug/log-level/packages"},
		{"package clear", http.MethodDelete, "/api/debug/log-level/packages"},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, http.StatusForbidden, serveLogLevel(logCall{listener: access.ListenerLocal, method: c.method, path: c.path, peer: "203.0.113.9:5555"}).Code, "non-loopback peer")
			proxied := http.Header{"X-Forwarded-For": {"203.0.113.9"}}
			assert.Equal(t, http.StatusForbidden, serveLogLevel(logCall{listener: access.ListenerLocal, method: c.method, path: c.path, peer: "127.0.0.1:5555", hdr: proxied}).Code, "loopback proxy hop")
		})
	}
}

func TestLogLevelWrites_ShouldAllowLoopbackCallerAndAuthenticatedListener(t *testing.T) {
	t.Cleanup(func() { log.ClearPackageLevel("session/tmux") })
	assert.Equal(t, http.StatusOK, serveLogLevel(logCall{listener: access.ListenerLocal, method: http.MethodPost, path: "/api/debug/log-level/packages", peer: "127.0.0.1:5555"}).Code)
	assert.Equal(t, http.StatusOK, serveLogLevel(logCall{listener: access.ListenerRemote, requiresAuth: true, method: http.MethodPost, path: "/api/debug/log-level/packages", peer: "203.0.113.9:5555"}).Code, "the auth cookie is the boundary on the remote listener")
}

func TestLogLevelReads_ShouldStayOpen_When_CallerIsNotLocal(t *testing.T) {
	assert.Equal(t, http.StatusOK, serveLogLevel(logCall{listener: access.ListenerLocal, method: http.MethodGet, path: "/api/debug/log-level", peer: "203.0.113.9:5555"}).Code)
}
