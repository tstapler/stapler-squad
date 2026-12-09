package credkit

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCredentialChain_should_WrapErrCredentialExpiredNotErrNoCredential_When_OnlyExpiredSource(t *testing.T) {
	t.Parallel()
	expired := fmt.Errorf("claude oauth: access token expired: %w", ErrCredentialExpired)
	_, err := NewChain(noCredStubSource{err: expired}).Resolve(context.Background(), "anthropic")
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrNoCredential))
	assert.True(t, errors.Is(err, ErrCredentialExpired))
}

func TestCredentialChain_should_FallThroughToLaterSource_When_EarlierSourceExpired(t *testing.T) {
	t.Parallel()
	expired := noCredStubSource{err: fmt.Errorf("expired: %w", ErrCredentialExpired)}
	valid := noCredStubSource{cred: Credential{Provider: "anthropic", APIKey: "k"}, ok: true}
	cred, err := NewChain(expired, valid).Resolve(context.Background(), "anthropic")
	require.NoError(t, err)
	assert.Equal(t, "k", cred.APIKey)
}

func TestCredentialChain_should_ForgetSourceError_When_SourceRecovers(t *testing.T) {
	t.Parallel()
	c := NewChain(noCredStubSource{err: errors.New("boom")})
	_, _ = c.Resolve(context.Background(), "p")
	_, _ = c.Resolve(context.Background(), "p")
	_, seen := c.lastSourceErr.Load("p|stub")
	assert.True(t, seen)

	c.sources = []CredentialSource{noCredStubSource{cred: Credential{Provider: "p", APIKey: "k"}, ok: true}}
	_, err := c.Resolve(context.Background(), "p")
	require.NoError(t, err)
	_, seen = c.lastSourceErr.Load("p|stub")
	assert.False(t, seen, "recovery must reset the once-per-state-change log")
}
