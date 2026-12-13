package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func requestFrom(peer string, headers map[string]string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	r.RemoteAddr = peer
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func TestIsLocalhostRequest_ShouldDecideByPeerAndForwardingHeaders(t *testing.T) {
	t.Parallel()
	const local = "127.0.0.1:5000"
	for name, c := range map[string]struct {
		peer    string
		headers map[string]string
		want    bool
	}{
		"direct":                {local, nil, true},
		"local proxy hop":       {local, map[string]string{"X-Forwarded-For": "127.0.0.1"}, true},
		"remote peer":           {"203.0.113.9:5000", nil, false},
		"forwarded remote":      {local, map[string]string{"X-Forwarded-For": "203.0.113.9"}, false},
		"other client header":   {local, map[string]string{"X-Real-IP": "127.0.0.1", "Forwarded": "for=203.0.113.9"}, false},
		"proxy hides client":    {local, map[string]string{"Via": "1.1 proxy"}, false},
		"remote peer with hops": {"203.0.113.9:5000", map[string]string{"X-Forwarded-For": "127.0.0.1"}, false},
	} {
		assert.Equal(t, c.want, IsLocalhostRequest(requestFrom(c.peer, c.headers)), name)
	}
}

func TestStatus_ShouldReportByListener_When_PeerIsLoopback(t *testing.T) {
	t.Parallel()
	forwarded := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	for name, c := range map[string]struct {
		listener    string
		headers     map[string]string
		authEnabled string
	}{
		"local direct":      {ListenerLocal, nil, `"auth_enabled":false`},
		"local forwarded":   {ListenerLocal, forwarded, `"auth_enabled":false`},
		"remote direct":     {ListenerRemote, nil, `"auth_enabled":true`},
		"remote forwarded":  {ListenerRemote, forwarded, `"auth_enabled":true`},
		"unknown direct":    {ListenerUnknown, nil, `"auth_enabled":false`},
		"unknown forwarded": {ListenerUnknown, forwarded, `"auth_enabled":true`},
	} {
		sm, _ := newStatusSessions(t)
		h := newStatusHandlers(sm, &Handler{}, false, false, "")
		h.listener = func(*http.Request) string { return c.listener }
		rec := httptest.NewRecorder()

		h.status(rec, requestFrom("127.0.0.1:5000", c.headers))

		assert.Contains(t, rec.Body.String(), c.authEnabled, name)
	}
}
