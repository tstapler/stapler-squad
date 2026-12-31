package auth

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupManager_should_RefuseAFileToken_When_TheGateSaysNo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "setup-token.json")
	token, err := NewSetupManager().GenerateToFile(path)
	require.NoError(t, err)

	allowed := false
	s := NewSetupManager()
	s.SetFileTokenGate(func() bool { return allowed })
	require.NoError(t, s.LoadFromFile(path))

	assert.False(t, s.IsValid(token))
	assert.False(t, s.IsActive())
	assert.False(t, s.Consume(token))

	allowed = true
	assert.True(t, s.IsActive())
	assert.True(t, s.IsValid(token), "a refused Consume must not burn the token")
	assert.True(t, s.Consume(token))
}

func TestSetupManager_should_HonourAServerToken_When_TheFileGateSaysNo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "setup-token.json")
	_, err := NewSetupManager().GenerateToFile(path)
	require.NoError(t, err)
	s := NewSetupManager()
	s.SetFileTokenGate(func() bool { return false })
	require.NoError(t, s.LoadFromFile(path))

	token, err := s.Init()
	require.NoError(t, err)

	assert.True(t, s.IsValid(token))
	assert.True(t, s.Consume(token))
}
