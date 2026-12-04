package auth

import (
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// R3-5
func TestCeremony_ShouldRefuseWrongKindOrRP_WithoutConsuming(t *testing.T) {
	t.Parallel()
	sm := NewSessionManager("")
	t.Cleanup(sm.Close)
	key, err := sm.StoreCeremonyForRP(ceremonyLogin, webauthn.SessionData{Challenge: "c"}, proxyTestHost)
	require.NoError(t, err)

	_, err = sm.TakeCeremony(key, ceremonyRegister, proxyTestHost)
	require.ErrorIs(t, err, errCeremonyKindMismatch)
	_, err = sm.TakeCeremony(key, ceremonyLogin, "")
	require.ErrorIs(t, err, errCeremonyRPMismatch)

	data, err := sm.TakeCeremony(key, ceremonyLogin, proxyTestHost)
	require.NoError(t, err)
	assert.Equal(t, "c", data.Challenge)
	_, err = sm.TakeCeremony(key, ceremonyLogin, proxyTestHost)
	require.ErrorIs(t, err, errCeremonyNotFound, "consumed once")
}
