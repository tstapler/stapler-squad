package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (g *gateRig) proxySession(t *testing.T) string {
	t.Helper()
	tok, err := g.sessions.CreateAuthSessionRP(proxySessionTTL, SessionMethodPasskey, proxyTestHost)
	require.NoError(t, err)
	return tok
}

// M2: a proxy-origin session replayed on :8444 gets none of the limited actions.
func TestProxySession_ShouldBeRefusedOnRemoteListener_When_InviteRevokeOrRegister(t *testing.T) {
	t.Parallel()
	g := newGateRigWith(t, NewInviteManager(), "ca.pem", SessionOnlyOnProxy())
	proxyTok := g.proxySession(t)
	lanTok := g.session(t)

	remote := func(path, tok string) int {
		return g.do(gateReq{path: path, host: lanTestHost, stamp: ListenerRemote, origin: "https://" + lanTestHost, cookies: []string{tok}}).Code
	}
	for _, path := range []string{"/auth/invite/generate", "/auth/credentials/abcd/revoke", "/auth/register/begin"} {
		assert.Equal(t, http.StatusUnauthorized, remote(path, proxyTok), "proxy-class session on :8444: %s", path)
	}
	assert.Equal(t, http.StatusOK, remote("/auth/invite/generate", lanTok), "LAN-class sessions keep working on :8444")
	assert.Equal(t, http.StatusOK, remote("/auth/register/begin", lanTok))

	local := g.do(gateReq{path: "/auth/register/begin", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{proxyTok}})
	assert.Equal(t, http.StatusOK, local.Code, "the proxy session still registers through the proxy")
}

func TestProxySession_ShouldSkipToLiveLANCookie_When_ProxyCookieAlsoPresented(t *testing.T) {
	t.Parallel()
	g := newGateRigWith(t, NewInviteManager(), "ca.pem", SessionOnlyOnProxy())
	rec := g.do(gateReq{path: "/auth/invite/generate", host: lanTestHost, stamp: ListenerRemote, cookies: []string{g.proxySession(t), g.session(t)}})
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestSessionRPID_ShouldPersistAndLoadLegacyAsLAN_When_Reloaded(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "auth-sessions.json")
	sm := NewSessionManager(path)
	t.Cleanup(sm.Close)
	proxyTok, err := sm.CreateAuthSessionRP(proxySessionTTL, SessionMethodPasskey, proxyTestHost)
	require.NoError(t, err)
	lanTok, err := sm.CreateAuthSessionTTL(proxySessionTTL, SessionMethodPasskey)
	require.NoError(t, err)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"rp_id":"`+proxyTestHost+`"`)
	assert.Equal(t, 1, countSub(string(raw), `"rp_id"`), "LAN sessions omit the field")

	reloaded := NewSessionManager(path)
	t.Cleanup(reloaded.Close)
	info, ok := reloaded.SessionInfo(proxyTok)
	require.True(t, ok)
	assert.Equal(t, proxyTestHost, info.RPID)
	info, ok = reloaded.SessionInfo(lanTok)
	require.True(t, ok)
	assert.Empty(t, info.RPID)
}

func countSub(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}

func TestFinishLogin_ShouldStampSessionWithServingRP_When_ProxyOrLAN(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	a, lan := newSoftAuthenticatorID(t, 0x81), newSoftAuthenticatorID(t, 0x82)
	registerCredential(t, h, proxyTestHost, a)
	registerCredential(t, h, lanTestHost, lan)

	login := func(host string, who *softAuthenticator) string {
		assertion, key, err := h.BeginLogin(proxyReq(host, nil))
		require.NoError(t, err)
		ch := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
		tok, err := h.FinishLogin(key, proxyReq(host, who.loginBody(t, host, ch, "https://"+host)))
		require.NoError(t, err)
		return tok
	}
	info, _ := h.session.SessionInfo(login(proxyTestHost, a))
	assert.Equal(t, proxyTestHost, info.RPID)
	info, _ = h.session.SessionInfo(login(lanTestHost, lan))
	assert.Empty(t, info.RPID)
}

// M3: the ceremony is bound to the RP ID it began on.
func TestFinishLogin_ShouldRefuse_When_CeremonyBegunOnLANAndFinishedOnProxy(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	a := newSoftAuthenticatorID(t, 0x83)
	registerCredential(t, h, proxyTestHost, a)
	registerCredential(t, h, lanTestHost, newSoftAuthenticatorID(t, 0x84))

	assertion, key, err := h.BeginLogin(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	ch := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	// UP-only, which a LAN-begun ceremony would not reject on its own.
	_, err = h.FinishLogin(key, proxyReq(proxyTestHost, a.loginBodyFlags(t, proxyTestHost, ch, "https://"+proxyTestHost, flagsUP)))
	require.ErrorIs(t, err, errCeremonyRPMismatch)
}

func TestFinishRegistration_ShouldRefuse_When_CeremonyBegunOnLANAndFinishedOnProxy(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	sd, _, key, err := h.BeginRegistration(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	a := newSoftAuthenticatorID(t, 0x85)
	body := a.registrationBodyFlags(t, proxyTestHost, sd.Challenge, "https://"+proxyTestHost, flagsUP)
	_, _, err = h.FinishRegistration(key, proxyReq(proxyTestHost, body), "x", true)
	require.ErrorIs(t, err, errCeremonyRPMismatch)
	assert.Empty(t, h.store.data.Credentials)
}

// S1: no proxy-RP ceremony on a request stamped remote.
func TestProxyCeremonies_ShouldBeRefusedOnRemoteListener_When_HostIsProxyRP(t *testing.T) {
	t.Parallel()
	g := newGateRig(t, SessionOnlyOnProxy())
	for _, path := range []string{"/auth/register/begin", "/auth/register/finish", "/auth/login/begin", "/auth/login/finish"} {
		rec := g.do(gateReq{path: path, host: proxyTestHost, stamp: ListenerRemote, query: "setup_token=" + g.setupTok + "&ceremony_key=x"})
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
	}
	assert.True(t, g.setup.IsValid(g.setupTok), "the refusal does not burn the setup token")
	assert.Empty(t, g.h.store.data.Credentials)
}

func TestLocalLoginExchange_ShouldStampProxyRPID_When_OptionNamesOne(t *testing.T) {
	t.Parallel()
	sm := NewSessionManager("")
	t.Cleanup(sm.Close)
	l := NewLocalLogin(sm, NewLocalValidator(sm, "tok"), WithLoginSessionRPID(func(r *http.Request) string {
		if r.Host == proxyTestHost {
			return proxyTestHost
		}
		return ""
	}))
	exchange := func(host string) string {
		l.mu.Lock()
		l.codes["c1"] = l.now().Add(loginCodeTTL)
		l.mu.Unlock()
		req := httptest.NewRequest(http.MethodGet, "/auth/local-login?code=c1", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		l.exchange(rec, req)
		cs := rec.Result().Cookies()
		require.Len(t, cs, 1)
		info, ok := sm.SessionInfo(cs[0].Value)
		require.True(t, ok)
		return info.RPID
	}
	assert.Equal(t, proxyTestHost, exchange(proxyTestHost))
	assert.Empty(t, exchange("localhost:8543"))
}
