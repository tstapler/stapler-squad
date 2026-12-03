package auth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const lanTestHost = "onyx.local"

func TestRegisterOrigin_ShouldSelectPortlessInstance_When_HostCarriesListenerPort(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	wa, err := h.webauthnForHost(proxyReq(proxyTestHost+":8543", nil))
	require.NoError(t, err)
	assert.Equal(t, proxyTestHost, wa.Config.RPID)
	assert.Equal(t, []string{"https://" + proxyTestHost}, wa.Config.RPOrigins)
}

func TestRegisterOrigin_ShouldFailClosedWithoutRegistering_When_HostNotListed(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	_, err := h.webauthnForHost(proxyReq("other.example.test", nil))
	require.ErrorContains(t, err, "no valid rpID")
	assert.Len(t, h.webauthn, 2, "no instance may be added by a request")
	assert.Len(t, h.proxyRPIDs, 1)
}

func TestWebauthnForHost_ShouldMatchProxyRPIDExactly_When_SubdomainOrLookalikeHost(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	for _, host := range []string{"x." + proxyTestHost, "evil" + proxyTestHost, "evilapp.example.test", proxyTestHost + ".evil.test"} {
		req := proxyReq(host, nil)
		_, err := h.webauthnForHost(req)
		require.ErrorContains(t, err, "no valid rpID", host)
		assert.False(t, h.isProxyRequest(req), host)
		policy, ttl := h.SessionPolicy(req)
		assert.Equal(t, CookiePolicyPasskeyRemote, policy, "a lookalike must not select the 12h proxy policy: %s", host)
		assert.Equal(t, authTokenTTL, ttl, host)
	}
	assert.Len(t, h.proxyRPIDs, 1, "proxyRPIDs is unchanged")

	wa, err := h.webauthnForHost(proxyReq(strings.ToUpper(proxyTestHost), nil))
	require.NoError(t, err, "a host differing only in case still selects the proxy instance")
	assert.Equal(t, proxyTestHost, wa.Config.RPID)

	lan, err := h.webauthnForHost(proxyReq("sub."+lanTestHost, nil))
	require.NoError(t, err, "a LAN rpID keeps its subdomain behaviour")
	assert.Equal(t, lanTestHost, lan.Config.RPID)
}

func TestRegisterOrigin_ShouldReject_When_OriginNotExactlyPortlessHTTPSOfRPID(t *testing.T) {
	t.Parallel()
	cases := map[string][2]string{
		"empty rpID":     {"", "https://app.example.test"},
		"empty origin":   {proxyTestHost, ""},
		"http scheme":    {proxyTestHost, "http://app.example.test"},
		"ported origin":  {proxyTestHost, "https://app.example.test:8444"},
		"host mismatch":  {proxyTestHost, "https://other.example.test"},
		"path":           {proxyTestHost, "https://app.example.test/x"},
		"trailing slash": {proxyTestHost, "https://app.example.test/"},
		"userinfo":       {proxyTestHost, "https://u@app.example.test"},
		"query":          {proxyTestHost, "https://app.example.test?a=1"},
		"upper rpID":     {"App.Example.Test", "https://App.Example.Test"},
		"rpID with port": {"app.example.test:8443", "https://app.example.test:8443"},
		"ip rpID":        {"10.0.0.1", "https://10.0.0.1"},
	}
	for name, c := range cases {
		h := newBareProxyHandler(t)
		require.Error(t, h.RegisterOrigin(c[0], c[1]), name)
		assert.Empty(t, h.proxyRPIDs, name)
		assert.Len(t, h.webauthn, 1, name)
	}
}

func TestRegisterOrigin_ShouldRefuseDuplicateAndLANCollision_When_AlreadyKnown(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	before := h.webauthn[proxyTestHost]

	require.ErrorContains(t, h.RegisterOrigin(proxyTestHost, "https://"+proxyTestHost), "already registered")
	assert.Same(t, before, h.webauthn[proxyTestHost], "a duplicate must not overwrite the instance")

	require.ErrorContains(t, h.RegisterOrigin(lanTestHost, "https://"+lanTestHost), "collides")
	require.ErrorContains(t, h.RegisterOrigin("app."+lanTestHost, "https://app."+lanTestHost), "collides with LAN rpID")
	assert.Len(t, h.proxyRPIDs, 1)
}

func TestRegisterHostname_ShouldNotOverwriteProxyInstance_When_DetectorReportsProxyHost(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	before := h.webauthn[proxyTestHost]
	require.Error(t, h.RegisterHostname(proxyTestHost))
	assert.Same(t, before, h.webauthn[proxyTestHost])
	assert.NotContains(t, h.rpIDs, proxyTestHost)
}

func TestCredentialStore_ShouldPersistRPIDAndLoadLegacyRecords_When_SavedAndReloaded(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "passkeys.json")
	cs := &CredentialStore{filePath: path}
	h := newBareProxyHandler(t)
	h.store = cs
	require.NoError(t, h.RegisterOrigin(proxyTestHost, "https://"+proxyTestHost))
	registerCredential(t, h, proxyTestHost, newSoftAuthenticatorID(t, 0x01))

	reloaded := &CredentialStore{filePath: path}
	require.NoError(t, reloaded.load())
	require.Len(t, reloaded.data.Credentials, 1)
	assert.Equal(t, proxyTestHost, reloaded.data.Credentials[0].RPID)

	legacy := `{"credentials":[{"id":"AQ==","public_key":"Ag==","attestation_type":"none","authenticator":{}}]}`
	legacyPath := filepath.Join(t.TempDir(), "legacy.json")
	require.NoError(t, os.WriteFile(legacyPath, []byte(legacy), 0o600))
	old := &CredentialStore{filePath: legacyPath}
	require.NoError(t, old.load())
	require.Len(t, old.data.Credentials, 1)
	assert.Empty(t, old.data.Credentials[0].RPID)
	assert.Len(t, old.GetCredentialsForRP(""), 1, "a legacy credential stays usable on the LAN listener")
	assert.Empty(t, old.GetCredentialsForRP(proxyTestHost))
	raw, err := json.Marshal(old.data.Credentials[0])
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "rp_id", "an empty RPID is omitted")
}

func TestCredentialStore_ShouldListRPIDAndOmitItForLegacy_When_Listed(t *testing.T) {
	t.Parallel()
	cs := &CredentialStore{filePath: filepath.Join(t.TempDir(), "passkeys.json")}
	require.NoError(t, cs.AddCredential(webauthn.Credential{ID: []byte{0x01}}, "proxy", proxyTestHost))
	require.NoError(t, cs.AddCredential(webauthn.Credential{ID: []byte{0x02}}, "lan", ""))

	listed := cs.ListCredentials()
	require.Len(t, listed, 2)
	byName := map[string]StoredCredentialInfo{listed[0].DisplayName: listed[0], listed[1].DisplayName: listed[1]}
	assert.Equal(t, proxyTestHost, byName["proxy"].RPID)
	assert.Empty(t, byName["lan"].RPID)

	raw, err := json.Marshal(byName["lan"])
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "rp_id", "a legacy credential has no rp_id key")
	raw, err = json.Marshal(byName["proxy"])
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"rp_id":"`+proxyTestHost+`"`)
}

// registerCredential runs a full registration ceremony on host and returns the
// FinishRegistration results.
func registerCredential(t *testing.T, h *Handler, host string, a *softAuthenticator) (token string, minted bool) {
	t.Helper()
	token, minted, err := tryRegister(t, h, proxyReq(host, nil), host, a)
	require.NoError(t, err)
	return token, minted
}

func tryRegister(t *testing.T, h *Handler, beginReq *http.Request, host string, a *softAuthenticator) (string, bool, error) {
	t.Helper()
	sd, _, key, err := h.BeginRegistration(beginReq)
	require.NoError(t, err)
	origin := "https://" + host
	body := a.registrationBody(t, host, sd.Challenge, origin)
	finish := proxyReq(host, body)
	for _, c := range beginReq.Cookies() {
		finish.AddCookie(c)
	}
	return h.FinishRegistration(key, finish, "label", h.isProxyRequest(finish))
}

func TestFinishRegistration_ShouldMintNothing_When_LiveSessionPresent(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	t1, err := h.session.CreateAuthSessionTTL(proxySessionTTL, SessionMethodLocalCode)
	require.NoError(t, err)
	infoBefore, ok := h.session.SessionInfo(t1)
	require.True(t, ok)

	begin := proxyReq(proxyTestHost, nil)
	begin.AddCookie(&http.Cookie{Name: AuthCookieName, Value: t1})
	token, minted, err := tryRegister(t, h, begin, proxyTestHost, newSoftAuthenticatorID(t, 0x03))
	require.NoError(t, err)
	assert.False(t, minted)
	assert.Empty(t, token)
	infoAfter, ok := h.session.SessionInfo(t1)
	require.True(t, ok)
	assert.Equal(t, infoBefore, infoAfter, "the current session is unchanged")
	require.Len(t, h.store.data.Credentials, 1)
	assert.Equal(t, proxyTestHost, h.store.data.Credentials[0].RPID)
}

func TestFinishRegistration_ShouldMintSession_When_NoSessionPresent(t *testing.T) {
	t.Parallel()
	h := newBareProxyHandler(t)
	token, minted := registerCredential(t, h, lanTestHost, newSoftAuthenticatorID(t, 0x04))
	assert.True(t, minted, "the :8444 first-passkey bootstrap still mints")
	info, ok := h.session.SessionInfo(token)
	require.True(t, ok)
	assert.Equal(t, SessionMethodPasskey, info.Method)
	assert.Equal(t, authTokenTTL, info.ExpiresAt.Sub(info.CreatedAt))
	assert.Empty(t, h.store.data.Credentials[0].RPID, "LAN credentials carry no RPID")
}

func TestFinishLogin_ShouldPickTTLAndPolicyFromRPID_When_ProxyOrLAN(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	proxyAuth, lanAuth := newSoftAuthenticatorID(t, 0x05), newSoftAuthenticatorID(t, 0x06)
	registerCredential(t, h, proxyTestHost, proxyAuth)
	registerCredential(t, h, lanTestHost, lanAuth)

	login := func(host string, a *softAuthenticator) (string, error) {
		assertion, key, err := h.BeginLogin(proxyReq(host, nil))
		require.NoError(t, err)
		challenge := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
		return h.FinishLogin(key, proxyReq(host, a.loginBody(t, host, challenge, "https://"+host)))
	}

	token, err := login(proxyTestHost, proxyAuth)
	require.NoError(t, err)
	info, ok := h.session.SessionInfo(token)
	require.True(t, ok)
	assert.Equal(t, SessionMethodPasskey, info.Method)
	assert.Equal(t, 12*time.Hour, info.ExpiresAt.Sub(info.CreatedAt))
	policy, _ := h.SessionPolicy(proxyReq(proxyTestHost, nil))
	assert.Equal(t, CookiePolicyPasskeyProxy, policy)

	token, err = login(lanTestHost, lanAuth)
	require.NoError(t, err)
	info, ok = h.session.SessionInfo(token)
	require.True(t, ok)
	assert.Equal(t, SessionMethodPasskey, info.Method)
	assert.Equal(t, 30*24*time.Hour, info.ExpiresAt.Sub(info.CreatedAt))
	policy, _ = h.SessionPolicy(proxyReq(lanTestHost, nil))
	assert.Equal(t, CookiePolicyPasskeyRemote, policy)
}

func allowedCredentialIDs(t *testing.T, assertion interface{}) [][]byte {
	t.Helper()
	allowed := assertion.(*protocol.CredentialAssertion).Response.AllowedCredentials
	ids := make([][]byte, 0, len(allowed))
	for _, d := range allowed {
		ids = append(ids, d.CredentialID)
	}
	return ids
}

func TestBeginLogin_ShouldListOnlyServingRPIDCredentials_When_ProxyAndLANCredentialsStored(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	c1, c2 := newSoftAuthenticatorID(t, 0x11), newSoftAuthenticatorID(t, 0x12)
	registerCredential(t, h, proxyTestHost, c1)
	registerCredential(t, h, lanTestHost, c2)

	assertion, _, err := h.BeginLogin(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	assert.Equal(t, [][]byte{c1.credID}, allowedCredentialIDs(t, assertion))

	assertion, _, err = h.BeginLogin(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	assert.Equal(t, [][]byte{c2.credID}, allowedCredentialIDs(t, assertion), "legacy credentials still work on their own listener")
}

func TestFinishLogin_ShouldFailOnRPIDHash_When_LANCredentialPresentedOnProxyOrigin(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	c1, c2 := newSoftAuthenticatorID(t, 0x21), newSoftAuthenticatorID(t, 0x22)
	registerCredential(t, h, proxyTestHost, c1)
	registerCredential(t, h, lanTestHost, c2)

	// The ceremony is begun on the LAN origin, so c2 is in its allowed list and the
	// only remaining defence is the rpIdHash check on the proxy instance.
	assertion, key, err := h.BeginLogin(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	challenge := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	body := c2.loginBody(t, lanTestHost, challenge, "https://"+proxyTestHost)
	_, err = h.FinishLogin(key, proxyReq(proxyTestHost, body))
	var perr *protocol.Error
	require.ErrorAs(t, err, &perr)
	assert.Contains(t, perr.DevInfo, "RP Hash", "must fail on the rpIdHash check, not elsewhere")
}

func TestFinishLogin_ShouldRefuseLANCredential_When_ProxyCeremonyDidNotAllowIt(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	registerCredential(t, h, proxyTestHost, newSoftAuthenticatorID(t, 0x31))
	c2 := newSoftAuthenticatorID(t, 0x32)
	registerCredential(t, h, lanTestHost, c2)

	assertion, key, err := h.BeginLogin(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	challenge := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	_, err = h.FinishLogin(key, proxyReq(proxyTestHost, c2.loginBody(t, proxyTestHost, challenge, "https://"+proxyTestHost)))
	require.ErrorContains(t, err, "allowed credential list")
}

func TestProxyRP_ShouldRequireUserVerification_When_BeginningCeremonies(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)

	_, creation, _, err := h.BeginRegistration(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	assert.Equal(t, protocol.VerificationRequired, creation.(*protocol.CredentialCreation).Response.AuthenticatorSelection.UserVerification)

	registerCredential(t, h, proxyTestHost, newSoftAuthenticatorID(t, 0x71))
	assertion, _, err := h.BeginLogin(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	assert.Equal(t, protocol.VerificationRequired, assertion.(*protocol.CredentialAssertion).Response.UserVerification)

	_, creation, _, err = h.BeginRegistration(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	assert.NotEqual(t, protocol.VerificationRequired, creation.(*protocol.CredentialCreation).Response.AuthenticatorSelection.UserVerification, "LAN RP behaviour is unchanged")
}

func TestProxyRP_ShouldRejectUserPresenceOnlyCeremonies_And_LANStillAcceptsThem(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	origin := "https://" + proxyTestHost

	// Registration with UP only fails on the proxy RP.
	upOnly := newSoftAuthenticatorID(t, 0x72)
	sd, _, key, err := h.BeginRegistration(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	_, _, err = h.FinishRegistration(key, proxyReq(proxyTestHost, upOnly.registrationBodyFlags(t, proxyTestHost, sd.Challenge, origin, flagsUP)), "x", true)
	require.Error(t, err, "UV flag not set must fail on a proxy RP")
	assert.Empty(t, h.store.data.Credentials)

	// Login with UP only fails on the proxy RP.
	a := newSoftAuthenticatorID(t, 0x73)
	registerCredential(t, h, proxyTestHost, a)
	assertion, key, err := h.BeginLogin(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
	challenge := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	_, err = h.FinishLogin(key, proxyReq(proxyTestHost, a.loginBodyFlags(t, proxyTestHost, challenge, origin, flagsUP)))
	var perr *protocol.Error
	require.ErrorAs(t, err, &perr)
	assert.Contains(t, perr.DevInfo, "User verification required", "must fail on the UV check, not elsewhere")

	// The same UP-only assertion is accepted on the LAN RP.
	lan := newSoftAuthenticatorID(t, 0x74)
	registerCredential(t, h, lanTestHost, lan)
	assertion, key, err = h.BeginLogin(proxyReq(lanTestHost, nil))
	require.NoError(t, err)
	challenge = assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	_, err = h.FinishLogin(key, proxyReq(lanTestHost, lan.loginBodyFlags(t, lanTestHost, challenge, "https://"+lanTestHost, flagsUP)))
	require.NoError(t, err)
}

// Run with -race: RegisterOrigin and RegisterHostname write the instance maps
// while requests read them through webauthnForHost.
func TestWebauthnForHost_ShouldNotRace_When_RegisteringOriginsAndHostnamesConcurrently(t *testing.T) {
	t.Parallel()
	h := newBareProxyHandler(t)
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(3)
		go func() {
			defer wg.Done()
			assert.NoError(t, h.RegisterOrigin(fmt.Sprintf("p%d.example.test", i), fmt.Sprintf("https://p%d.example.test", i)))
		}()
		go func() {
			defer wg.Done()
			assert.NoError(t, h.RegisterHostname(fmt.Sprintf("l%d.lan.test", i)))
		}()
		go func() {
			defer wg.Done()
			_, _ = h.webauthnForHost(proxyReq(fmt.Sprintf("p%d.example.test", i), nil))
			_, _ = h.webauthnForHost(proxyReq(lanTestHost, nil))
			h.isProxyRequest(proxyReq(proxyTestHost, nil))
		}()
	}
	wg.Wait()
	for i := range n {
		_, err := h.webauthnForHost(proxyReq(fmt.Sprintf("p%d.example.test", i), nil))
		assert.NoError(t, err)
		_, err = h.webauthnForHost(proxyReq(fmt.Sprintf("l%d.lan.test", i), nil))
		assert.NoError(t, err)
	}
}
