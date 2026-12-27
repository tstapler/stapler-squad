package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
)

func TestRemoteTransportsShutdownHook_should_CloseTheRegistry(t *testing.T) {
	t.Parallel()
	reg := remoteregistry.NewRegistry()
	require.NoError(t, remoteregistry.RegisterBuiltinFactories(reg, remoteregistry.BuiltinDeps{}))

	remoteTransportsShutdownHook(reg)()

	require.ErrorIs(t, closedLookupErr(reg), remoteregistry.ErrRegistryClosed)
}

func closedLookupErr(reg *remoteregistry.Registry) error {
	_, err := reg.TransportFor(&config.RemoteConfig{Name: "r"})
	return err
}
