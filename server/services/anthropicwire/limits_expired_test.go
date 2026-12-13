package anthropicwire

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/credkit"
)

type expiredSource struct{}

func (expiredSource) Name() string { return "expired" }
func (expiredSource) Resolve(context.Context, string) (credkit.Credential, bool, error) {
	return credkit.Credential{}, false, fmt.Errorf("token expired: %w", credkit.ErrCredentialExpired)
}

func TestAnthropicLimitsClient_should_LabelExpiredCredential_When_ChainReportsExpiry(t *testing.T) {
	t.Parallel()
	c := NewAnthropicLimitsClient(credkit.NewChain(expiredSource{}), "")
	lim, err := c.QueryLimits(context.Background())
	require.Error(t, err)
	assert.False(t, lim.Available)
	assert.Equal(t, "credential_expired", lim.LastErrorCode)
}
