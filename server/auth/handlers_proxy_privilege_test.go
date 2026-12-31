package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	otherProxyHost = "other.example.test"
	evilOrigin     = "https://evil.example.test"
)

// privRig is a gateRig whose store holds one credential per RP ID: the serving
// proxy host, another proxy host, and a LAN/legacy one.
type privRig struct {
	*gateRig
	proxyID, otherID, lanID []byte
}

func newPrivRig(t *testing.T, opts ...RouteOption) *privRig {
	t.Helper()
	g := newGateRigWith(t, NewInviteManager(), "ca.pem", opts...)
	r := &privRig{gateRig: g, proxyID: []byte("proxy-cred-0001"), otherID: []byte("other-cred-0001"), lanID: []byte("lan-cred-000001")}
	for id, rp := range map[*[]byte]string{&r.proxyID: proxyTestHost, &r.otherID: otherProxyHost, &r.lanID: ""} {
		require.NoError(t, g.h.store.AddCredential(webauthn.Credential{ID: *id}, rp, rp))
	}
	return r
}

func (p *privRig) revoke(id []byte, r gateReq) *httptest.ResponseRecorder {
	r.path = fmt.Sprintf("/auth/credentials/%x/revoke", id)
	return p.do(r)
}

func TestOriginCheck_ShouldRefuseForeignOriginOnEveryStateChangingPost_When_GateOnAndNotRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	for _, path := range []string{"/auth/logout", fmt.Sprintf("/auth/credentials/%x/revoke", g.lanID), "/auth/invite/generate"} {
		t1 := g.session(t)
		host := lanTestHost // not a proxy host, so the invite endpoint's own proxy refusal cannot mask the origin check
		assert.Equal(t, http.StatusForbidden, g.do(gateReq{path: path, host: host, stamp: ListenerLocal, origin: evilOrigin, cookies: []string{t1}}).Code, path)
		assert.Equal(t, http.StatusForbidden, g.do(gateReq{path: path, host: host, stamp: "", origin: evilOrigin, cookies: []string{t1}}).Code, path+" unstamped fails closed")
		_, live := g.sessions.SessionInfo(t1)
		assert.True(t, live, path+": a refused request changes nothing")
	}
	assert.Equal(t, 3, g.h.store.CredentialCount(), "no credential was revoked")
}

func TestOriginCheck_ShouldAllowAllowedOriginAndAbsentOrigin_When_GateOnAndNotRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	allowed := "https://" + proxyTestHost
	for _, origin := range []string{allowed, ""} {
		assert.Equal(t, http.StatusOK, g.do(gateReq{path: "/auth/invite/generate", host: lanTestHost, stamp: ListenerLocal, origin: origin, cookies: []string{g.session(t)}}).Code, "invite origin=%q", origin)
		t1 := g.session(t)
		assert.Equal(t, http.StatusOK, g.do(gateReq{path: "/auth/logout", host: proxyTestHost, stamp: ListenerLocal, origin: origin, cookies: []string{t1}}).Code, "logout origin=%q", origin)
		_, live := g.sessions.SessionInfo(t1)
		assert.False(t, live)
	}
}

func TestOriginCheck_ShouldBehaveAsBefore_When_StampedRemoteOrGateOff(t *testing.T) {
	t.Parallel()
	on := newPrivRig(t, SessionOnlyOnProxy())
	assert.Equal(t, http.StatusOK, on.do(gateReq{path: "/auth/logout", host: lanTestHost, stamp: ListenerRemote, origin: evilOrigin, cookies: []string{on.session(t)}}).Code, "stamped remote: no allowed-origin check")
	assert.Equal(t, http.StatusOK, on.revoke(on.lanID, gateReq{host: lanTestHost, stamp: ListenerRemote, origin: evilOrigin, cookies: []string{on.session(t)}}).Code)

	off := newPrivRig(t)
	assert.Equal(t, http.StatusOK, off.do(gateReq{path: "/auth/logout", host: lanTestHost, stamp: ListenerLocal, origin: evilOrigin, cookies: []string{off.session(t)}}).Code, "flag off: untouched")
}

func TestRevokeCredential_ShouldOnlyRemoveServingRPIDCredentials_When_GateOnAndNotRemote(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	t1 := g.session(t)
	proxy := gateReq{host: proxyTestHost, stamp: ListenerLocal, origin: "https://" + proxyTestHost, cookies: []string{t1}}
	assert.Equal(t, http.StatusNotFound, g.revoke(g.otherID, proxy).Code, "another RP's credential")
	assert.Equal(t, http.StatusNotFound, g.revoke(g.lanID, proxy).Code, "legacy/LAN credentials are not revocable from a proxy session")
	assert.Equal(t, 3, g.h.store.CredentialCount())
	assert.Equal(t, http.StatusOK, g.revoke(g.proxyID, proxy).Code, "its own RP's credential")
	assert.Equal(t, 2, g.h.store.CredentialCount())
}

func TestRevokeCredential_ShouldRemoveAnyCredential_When_StampedRemoteOrGateOff(t *testing.T) {
	t.Parallel()
	on := newPrivRig(t, SessionOnlyOnProxy())
	remote := gateReq{host: lanTestHost, stamp: ListenerRemote, cookies: []string{on.session(t)}}
	assert.Equal(t, http.StatusOK, on.revoke(on.otherID, remote).Code)
	assert.Equal(t, http.StatusOK, on.revoke(on.proxyID, remote).Code)

	off := newPrivRig(t)
	assert.Equal(t, http.StatusOK, off.revoke(off.otherID, gateReq{host: proxyTestHost, stamp: ListenerLocal, cookies: []string{off.session(t)}}).Code)
}

func TestInviteGenerate_ShouldRefuseProxySession_And_StillServeOtherCallers(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	assert.Equal(t, http.StatusForbidden, g.do(gateReq{path: "/auth/invite/generate", host: proxyTestHost, stamp: ListenerLocal, origin: "https://" + proxyTestHost, cookies: []string{g.session(t)}}).Code)
	assert.Equal(t, http.StatusOK, g.do(gateReq{path: "/auth/invite/generate", host: lanTestHost, stamp: ListenerRemote, cookies: []string{g.session(t)}}).Code, ":8444 unchanged")
	off := newPrivRig(t)
	assert.Equal(t, http.StatusOK, off.do(gateReq{path: "/auth/invite/generate", host: proxyTestHost, stamp: ListenerLocal, cookies: []string{off.session(t)}}).Code, "flag off unchanged")
}

func TestRevokeCredential_ShouldTellRevocationListeners_AboutThatAddressOnly(t *testing.T) {
	t.Parallel()
	g := newPrivRig(t, SessionOnlyOnProxy())
	// A second passkey there, so the last-credential revocation does not fire instead.
	require.NoError(t, g.h.store.AddCredential(webauthn.Credential{ID: []byte("proxy-cred-0002")}, proxyTestHost, proxyTestHost))
	var matches []func(ref, rpID string) bool
	session := g.session(t)
	g.sessions.OnRevoke(func(match func(ref, rpID string) bool) { matches = append(matches, match) })

	require.Equal(t, http.StatusOK, g.revoke(g.proxyID, gateReq{host: proxyTestHost, stamp: ListenerLocal, origin: "https://" + proxyTestHost, cookies: []string{session}}).Code)

	require.NotEmpty(t, matches)
	assert.True(t, matches[0]("any", proxyTestHost))
	assert.False(t, matches[0]("any", lanTestHost))
}
