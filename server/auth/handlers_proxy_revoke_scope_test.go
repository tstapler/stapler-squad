package auth

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (g *gateRig) live(tok string) bool {
	_, ok := g.sessions.SessionInfo(tok)
	return ok
}

func lastCredential(t *testing.T, body []byte) bool {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out))
	return out["last_credential"] == true
}

// R3-1: removing the last LAN passkey on :8444 ends the LAN sessions, not the proxy ones.
func TestRevokeCredential_ShouldEndOnlyLANSessions_When_LastLANPasskeyRemovedOnRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	lanTok, proxyTok := g.session(t), g.proxySession(t)

	rec := g.revoke(g.lanID, gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{lanTok}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, lastCredential(t, rec.Body.Bytes()), "no LAN passkey remains")
	assert.False(t, g.live(lanTok), "LAN sessions end")
	assert.True(t, g.live(proxyTok), "proxy sessions survive")
}

func TestRevokeCredential_ShouldKeepSessions_When_AnotherLANPasskeyRemainsOnRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	require.NoError(t, g.h.store.AddCredential(webauthn.Credential{ID: []byte("lan-cred-000002")}, "second", ""))
	lanTok := g.session(t)

	rec := g.revoke(g.lanID, gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{lanTok}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, lastCredential(t, rec.Body.Bytes()))
	assert.True(t, g.live(lanTok))
}

func TestRevokeCredential_ShouldMatchMain_When_FlagOffOnRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t)
	lanTok := g.session(t)
	rec := g.revoke(g.lanID, gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{lanTok}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, lastCredential(t, rec.Body.Bytes()), "store-wide: proxy credentials still exist")
	assert.True(t, g.live(lanTok), "nothing revoked, as on main")
}

// R3-3
func TestRevokeSessionsForRP_ShouldDoNothing_When_RPIDEmpty(t *testing.T) {
	t.Parallel()
	g := newGateRig(t)
	lanTok, proxyTok := g.session(t), g.proxySession(t)
	g.sessions.RevokeSessionsForRP("")
	assert.True(t, g.live(lanTok))
	assert.True(t, g.live(proxyTok))

	g.sessions.RevokeLANSessions()
	assert.False(t, g.live(lanTok))
	assert.True(t, g.live(proxyTok))
}
