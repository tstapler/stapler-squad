package auth

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// R3-2: a proxy-only credential store must not hide the LAN bootstrap.
func TestStatusAndLoginBegin_ShouldReportNoLANCredentials_When_OnlyProxyCredentialsAndGateOn(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	require.NoError(t, g.h.store.RemoveCredential(g.lanID))
	require.NoError(t, g.h.store.RemoveCredential(g.otherID))

	for _, stamp := range []string{ListenerRemote, ListenerLocal} {
		st := g.get(t, gateReq{path: "/auth/status", host: lanTestHost, stamp: stamp})
		assert.Equal(t, false, st["has_credentials"], stamp)
		assert.Equal(t, http.StatusPreconditionFailed, g.do(gateReq{path: "/auth/login/begin", host: lanTestHost, stamp: stamp}).Code, stamp)
	}
	assert.Equal(t, true, g.get(t, gateReq{path: "/auth/status", host: proxyTestHost, stamp: ListenerLocal})["has_credentials"])
	assert.Equal(t, http.StatusPreconditionFailed, g.do(gateReq{path: "/auth/login/begin", host: otherProxyHost, stamp: ListenerLocal}).Code, "an address with no passkeys of its own")
}

func TestStatusAndLoginBegin_ShouldStayStoreWide_When_GateOff(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t)
	require.NoError(t, g.h.store.RemoveCredential(g.lanID))
	require.NoError(t, g.h.store.RemoveCredential(g.otherID))
	assert.Equal(t, true, g.get(t, gateReq{path: "/auth/status", host: lanTestHost, stamp: ListenerRemote})["has_credentials"])
	assert.NotEqual(t, http.StatusPreconditionFailed, g.do(gateReq{path: "/auth/login/begin", host: lanTestHost, stamp: ListenerRemote}).Code)
}
