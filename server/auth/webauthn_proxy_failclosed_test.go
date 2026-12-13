package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func trustsHosts(hosts ...string) func(string) bool {
	return func(host string) bool {
		for _, h := range hosts {
			if strings.EqualFold(h, host) {
				return true
			}
		}
		return false
	}
}

// newPermissiveLANHandler is a Handler whose hostname validator accepts every
// host, like main.go's DNS-resolves-locally check does for a proxy host.
func newPermissiveLANHandler(t *testing.T) *Handler {
	t.Helper()
	h := newBareProxyHandler(t)
	h.hostnameValidator = func(string) bool { return true }
	return h
}

func TestWebauthnForHost_ShouldRefuseTrustedHostAndNotRegisterLANRP_When_ProxyOriginNotYetRegistered(t *testing.T) {
	t.Parallel()
	h := newPermissiveLANHandler(t)
	h.RefuseUnregisteredProxyHosts(trustsHosts(proxyTestHost))

	_, _, _, err := h.BeginRegistration(proxyReq(proxyTestHost, nil))
	require.Error(t, err)
	h.mu.RLock()
	_, leaked := h.webauthn[proxyTestHost]
	rpIDs := append([]string(nil), h.rpIDs...)
	h.mu.RUnlock()
	assert.False(t, leaked, "a trusted proxy host must never become a LAN RP ID")
	assert.Equal(t, []string{lanTestHost}, rpIDs)

	require.NoError(t, h.RegisterOrigin(proxyTestHost, "https://"+proxyTestHost), "registration still works after the early refusal")
	_, _, _, err = h.BeginRegistration(proxyReq(proxyTestHost, nil))
	require.NoError(t, err)
}

func TestWebauthnForHost_ShouldStayRefused_When_ProxyHostRegistrationFailed(t *testing.T) {
	t.Parallel()
	const host = "a." + lanTestHost // a subdomain of a LAN RP ID: RegisterOrigin refuses it
	h := newPermissiveLANHandler(t)
	h.RefuseUnregisteredProxyHosts(trustsHosts(host))
	require.Error(t, h.RegisterOrigin(host, "https://"+host))

	_, _, _, err := h.BeginRegistration(proxyReq(host, nil))
	assert.Error(t, err, "a failed registration must fail closed, not fall back to the LAN RP")
}

func TestWebauthnForHost_ShouldKeepLANBehaviour_When_NoProxyPredicateSet(t *testing.T) {
	t.Parallel()
	h := newPermissiveLANHandler(t)
	_, _, _, err := h.BeginRegistration(proxyReq("other.lan", nil))
	require.NoError(t, err, "flag off: validator-registered LAN hosts unchanged")
}
