package auth

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// S2/S3: on a proxy host the Origin is exactly https://<host>; elsewhere the
// allowed set plus loopback spellings of the served port.
func TestOriginCheck_ShouldBindToProxyHost_When_HostIsProxyHost(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	logout := func(origin string) int {
		return g.do(gateReq{path: "/auth/logout", host: proxyTestHost, stamp: ListenerLocal, origin: origin, cookies: []string{g.session(t)}}).Code
	}
	assert.Equal(t, http.StatusOK, logout("https://"+proxyTestHost))
	for _, origin := range []string{"http://localhost:8543", "https://" + proxyTestHost + ":8444", "HTTPS://" + proxyTestHost, "http://" + proxyTestHost, evilOrigin} {
		assert.Equal(t, http.StatusForbidden, logout(origin), origin)
	}
	assert.Equal(t, http.StatusForbidden, g.revoke(g.proxyID, gateReq{host: proxyTestHost, stamp: ListenerLocal, origin: "http://localhost:8543", cookies: []string{g.session(t)}}).Code)
	assert.Equal(t, http.StatusForbidden, g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, stamp: ListenerLocal, origin: "http://localhost:8543", cookies: []string{g.session(t)}}).Code)
}

func TestOriginCheck_ShouldAcceptLoopbackSpellingsOfServedPort_When_HostIsLoopback(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	logout := func(host, origin string) int {
		return g.do(gateReq{path: "/auth/logout", host: host, stamp: ListenerLocal, origin: origin, cookies: []string{g.session(t)}}).Code
	}
	for _, c := range []struct{ host, origin string }{
		{"127.0.0.1:8543", "http://127.0.0.1:8543"},
		{"[::1]:8543", "http://[::1]:8543"},
		{"localhost:8543", "http://127.0.0.1:8543"},
		{"localhost:8543", "http://localhost:8543"},
	} {
		assert.Equal(t, http.StatusOK, logout(c.host, c.origin), "%s %s", c.host, c.origin)
	}
	for _, c := range []struct{ host, origin string }{
		{"127.0.0.1:8543", "http://127.0.0.1:9999"},
		{"127.0.0.1:8543", "https://127.0.0.1:8543"},
		{"lan.example.test:8543", "http://127.0.0.1:8543"},
		{"127.0.0.1:8543", evilOrigin},
	} {
		assert.Equal(t, http.StatusForbidden, logout(c.host, c.origin), "%s %s", c.host, c.origin)
	}
}

func (g *privRig) get(t *testing.T, r gateReq) map[string]any {
	t.Helper()
	r.method = http.MethodGet
	rec := g.do(r)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func credentialRPIDs(body map[string]any) []string {
	creds := body["credentials"].([]any)
	out := make([]string, 0, len(creds))
	for _, c := range creds {
		rp, _ := c.(map[string]any)["rp_id"].(string)
		out = append(out, rp)
	}
	return out
}

// S6
func TestListCredentials_ShouldShowOnlyServingRPID_When_GateOnAndNotRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	tok := g.session(t)
	assert.Equal(t, []string{proxyTestHost}, credentialRPIDs(g.get(t, gateReq{path: "/auth/credentials", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{tok}})))
	assert.Equal(t, []string{""}, credentialRPIDs(g.get(t, gateReq{path: "/auth/credentials", host: lanTestHost, stamp: ListenerLocal, cookies: []string{tok}})), "legacy rp_id-less credentials are LAN, shown only off the proxy hosts")
	assert.Len(t, credentialRPIDs(g.get(t, gateReq{path: "/auth/credentials", host: lanTestHost, stamp: ListenerRemote, cookies: []string{tok}})), 3, ":8444 unchanged")

	off := newPrivRig(t)
	assert.Len(t, credentialRPIDs(off.get(t, gateReq{path: "/auth/credentials", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{off.session(t)}})), 3, "gate off unchanged")
}

func TestStatus_ShouldScopeHasCredentialsAndExposeRPIDToAuthenticatedOnly_When_GateOn(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	st := func(host string, cookies ...string) map[string]any {
		return g.get(t, gateReq{path: "/auth/status", host: host, stamp: ListenerLocal, cookies: cookies})
	}
	anon := st(proxyTestHost)
	assert.Equal(t, true, anon["has_credentials"])
	assert.NotContains(t, anon, "passkey_rp_id", "anonymous callers learn nothing beyond the boolean")
	authed := st(proxyTestHost, g.session(t))
	assert.Equal(t, proxyTestHost, authed["passkey_rp_id"])
	assert.NotContains(t, st(lanTestHost, g.session(t)), "passkey_rp_id", "LAN addresses have no proxy RP ID")

	// Only the other proxy host and a LAN credential remain: this host shows none.
	require.NoError(t, g.h.store.RemoveCredential(g.proxyID))
	assert.Equal(t, false, st(proxyTestHost)["has_credentials"])
	assert.Equal(t, true, st(otherProxyHost)["has_credentials"])
	assert.Equal(t, true, st(lanTestHost)["has_credentials"])

	off := newPrivRig(t)
	require.NoError(t, off.h.store.RemoveCredential(off.proxyID))
	body := off.get(t, gateReq{path: "/auth/status", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{off.session(t)}})
	assert.Equal(t, true, body["has_credentials"], "gate off: store-wide, as before")
	assert.NotContains(t, body, "passkey_rp_id")
}

// S4
func TestRevokeCredential_ShouldOnlyEndThatRPIDsSessions_When_LastProxyCredentialRemoved(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	proxyTok, lanTok := g.proxySession(t), g.session(t)
	other, err := g.sessions.CreateAuthSessionRP(proxySessionTTL, SessionMethodPasskey, otherProxyHost)
	require.NoError(t, err)

	rec := g.revoke(g.proxyID, gateReq{host: proxyTestHost, stamp: ListenerLocal, origin: "https://" + proxyTestHost, cookies: []string{proxyTok}})
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, true, body["last_credential"], "the last credential of this address")

	live := func(tok string) bool { _, ok := g.sessions.SessionInfo(tok); return ok }
	assert.False(t, live(proxyTok), "this address's sessions end")
	assert.True(t, live(lanTok), "LAN sessions survive")
	assert.True(t, live(other), "another proxy address's sessions survive")
}

func TestRevokeCredential_ShouldKeepStoreWideWipe_When_NotUnderGate(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	tok := g.session(t)
	for _, id := range [][]byte{g.proxyID, g.otherID} {
		require.NoError(t, g.h.store.RemoveCredential(id))
	}
	rec := g.revoke(g.lanID, gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{tok}})
	require.Equal(t, http.StatusOK, rec.Code)
	_, ok := g.sessions.SessionInfo(tok)
	assert.False(t, ok, ":8444 keeps the all-sessions wipe")
}
