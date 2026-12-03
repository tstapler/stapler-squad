package windowfocus

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

func TestFocusWindow_ShouldAllowARealLoopbackConnection(t *testing.T) {
	t.Parallel()
	const procedure = "/session.v1.SessionService/FocusWindow"
	svc := NewService()
	svc.activator = &stubActivator{}
	srv := httptest.NewServer(connect.NewUnaryHandler(procedure, svc.FocusWindow))
	t.Cleanup(srv.Close)
	client := connect.NewClient[sessionv1.FocusWindowRequest, sessionv1.FocusWindowResponse](srv.Client(), srv.URL+procedure)

	_, err := client.CallUnary(context.Background(), focusRequest("com.apple.Music"))

	assert.NoError(t, err)
}

func TestFocusWindow_ShouldDecideByPeerAndForwardingHeaders(t *testing.T) {
	t.Parallel()
	const local, remote = "127.0.0.1:4000", "203.0.113.9:4000"
	cases := []struct {
		name    string
		peer    string
		headers map[string]string
		denied  bool
	}{
		{"loopback", local, nil, false},
		{"loopback v6", "[::1]:4000", nil, false},
		{"loopback proxy for a local client", local, map[string]string{"X-Real-IP": "127.0.0.1"}, false},
		{"remote", remote, nil, true},
		{"no peer", "", nil, true},
		{"remote with real-ip", remote, map[string]string{"X-Real-IP": "127.0.0.1"}, true},
		{"remote with forwarded-for", remote, map[string]string{"X-Forwarded-For": "127.0.0.1"}, true},
		{"proxied remote client", local, map[string]string{"X-Forwarded-For": "203.0.113.9"}, true},
		{"proxied remote client, later hop", local, map[string]string{"X-Forwarded-For": "127.0.0.1, 203.0.113.9"}, true},
		{"headers disagree", local, map[string]string{"X-Real-IP": "127.0.0.1", "X-Forwarded-For": "203.0.113.9"}, true},
		{"proxy without a client address", local, map[string]string{"Forwarded": "for=203.0.113.9"}, true},
		{"local hops plus Forwarded", local, map[string]string{"X-Real-IP": "127.0.0.1", "Forwarded": "for=203.0.113.9"}, true},
		{"local hops plus Cf-Connecting-Ip", local, map[string]string{"X-Forwarded-For": "127.0.0.1", "Cf-Connecting-Ip": "203.0.113.9"}, true},
		{"local hops plus True-Client-Ip", local, map[string]string{"X-Real-IP": "127.0.0.1", "True-Client-Ip": "203.0.113.9"}, true},
		{"local hops plus X-Client-Ip", local, map[string]string{"X-Real-IP": "127.0.0.1", "X-Client-Ip": "203.0.113.9"}, true},
		{"local hops plus X-Original-Forwarded-For", local, map[string]string{"X-Real-IP": "127.0.0.1", "X-Original-Forwarded-For": "203.0.113.9"}, true},
	}
	for _, c := range cases {
		svc := NewService()
		svc.PeerAddr = func(connect.AnyRequest) string { return c.peer }
		req := focusRequest("com.apple.Music")
		for k, v := range c.headers {
			req.Header().Set(k, v)
		}
		_, err := svc.FocusWindow(context.Background(), req)
		if c.denied {
			assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), c.name)
		} else {
			assert.NoError(t, err, c.name)
		}
	}
}
