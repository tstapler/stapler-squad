package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
)

// Serial: HOME and the state directory are process environment.
func TestBuildServiceDeps_should_BuildOneRemoteRegistryAndShareItWithSessionService(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	envtest.NewIsolatedStateDir(t)
	core, err := BuildCoreDeps()
	require.NoError(t, err)
	sessions, err := services.NewSessionServiceFromConfig(flagsvc.FlagRegistry())
	require.NoError(t, err)
	core.SessionService = sessions

	svc, err := BuildServiceDeps(core)
	require.NoError(t, err)

	require.NotNil(t, svc.RemoteWiring)
	assert.Same(t, svc.RemoteWiring.Registry, sessions.RemoteRegistry(), "SessionService uses the registry the root built")
	assert.Same(t, svc.RemoteWiring, (&RuntimeDeps{ServiceDeps: svc}).ToServerDeps().RemoteWiring)
}
