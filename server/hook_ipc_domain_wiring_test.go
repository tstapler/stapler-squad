package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: t.Setenv.
func TestServer_should_GiveTheHookClassifierADomainChecker_When_Wired(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	deps, err := BuildDependencies()
	require.NoError(t, err)

	srv := NewServerWithDeps("localhost:0", deps)
	t.Cleanup(func() { require.NoError(t, srv.Shutdown()) })

	require.NotNil(t, srv.hookIPC)
	assert.True(t, srv.hookIPC.classifier.HasDomainChecker())
}
