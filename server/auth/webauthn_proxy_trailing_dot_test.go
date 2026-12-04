package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// R3-6
func TestProxyHost_ShouldMatchWithTrailingDot(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	for _, host := range []string{proxyTestHost + ".", proxyTestHost + ".:443", "APP.example.test."} {
		r := proxyReq(host, nil)
		assert.True(t, h.isProxyRequest(r), host)
		assert.Equal(t, proxyTestHost, h.servingRPID(r), host)
		wa, err := h.webauthnForHost(r)
		require.NoError(t, err, host)
		assert.NotNil(t, wa)
	}
}
