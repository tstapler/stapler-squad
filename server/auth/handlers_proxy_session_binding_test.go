package auth

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// R3-4
func TestPrivilegedRoutes_ShouldBindProxySessionToServingRPID_When_GateOn(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	proxyTok, lanTok := g.proxySession(t), g.session(t)
	otherTok, err := g.sessions.CreateAuthSessionRP(proxySessionTTL, SessionMethodPasskey, otherProxyHost)
	require.NoError(t, err)
	list := func(host, tok string) int {
		return g.do(gateReq{method: http.MethodGet, path: "/auth/credentials", host: host, stamp: ListenerLocal, cookies: []string{tok}}).Code
	}
	assert.Equal(t, http.StatusOK, list(proxyTestHost, proxyTok))
	assert.Equal(t, http.StatusUnauthorized, list(proxyTestHost, otherTok), "another proxy host's session")
	assert.Equal(t, http.StatusUnauthorized, list(lanTestHost, proxyTok), "a proxy session on a LAN address")
	assert.Equal(t, http.StatusOK, list(proxyTestHost, lanTok), "LAN-class sessions keep working at a proxy host")
	assert.Equal(t, http.StatusOK, list(lanTestHost, lanTok))

	off := newPrivRig(t)
	assert.Equal(t, http.StatusOK, off.do(gateReq{method: http.MethodGet, path: "/auth/credentials", host: lanTestHost, stamp: ListenerLocal, cookies: []string{off.proxySession(t)}}).Code, "gate off: unchanged")
}
