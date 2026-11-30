package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequireLoopbackListenAddr(t *testing.T) {
	for _, ok := range []string{"localhost:8543", "127.0.0.1:8543", "[::1]:8543", "localhost:0"} {
		assert.NoError(t, requireLoopbackListenAddr(ok), ok)
	}
	for _, bad := range []string{"0.0.0.0:8543", ":8543", "192.168.1.5:8543", "example.com:8543", "8543", ""} {
		assert.Error(t, requireLoopbackListenAddr(bad), bad)
	}
}

func TestLocalTokenHeaderHint_ShouldFollowConfigDir_WhenDefaultInstanceAndWorkspace(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	for _, rel := range []string{".stapler-squad", ".stapler-squad/instances/dev", ".stapler-squad/workspaces/ab12cd"} {
		assert.Equal(t, rel+"/auth/local-api-token.header", localTokenHeaderHint(filepath.Join(home, rel)), rel)
	}
	assert.Empty(t, localTokenHeaderHint("/not/under/home"))
}
