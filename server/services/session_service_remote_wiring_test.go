package services

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/config"
	remotesvc "github.com/tstapler/stapler-squad/server/services/remote"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// The registry and stores the composition root installs are the only ones the service uses, so
// a trust decision and a cached transport are never split across instances.
func TestSessionService_should_UseInstalledWiringForRegistryAndStores(t *testing.T) {
	t.Parallel()
	svc := &SessionService{}
	keys := sshremote.NewKeyStore()
	w := remotesvc.NewWiring(nil, keys, nil)

	svc.SetRemoteWiring(w)

	assert.Same(t, w.Registry, svc.RemoteRegistry())
	gotKeys, gotHosts := svc.remoteStores()
	assert.Same(t, keys, gotKeys)
	assert.Nil(t, gotHosts)
}

func TestSessionService_should_ReturnStablePlaceholderRegistryWithNoStores_When_NoWiringInstalled(t *testing.T) {
	t.Parallel()
	svc := &SessionService{}

	first := svc.RemoteRegistry()

	assert.Same(t, first, svc.RemoteRegistry())
	keys, hosts := svc.remoteStores()
	assert.Nil(t, keys)
	assert.Nil(t, hosts)
}

func TestSessionService_should_CloseReplacedRegistry_When_WiringIsSwapped(t *testing.T) {
	t.Parallel()
	svc := &SessionService{}
	old := remotesvc.NewWiring(nil, nil, nil)
	svc.SetRemoteWiring(old)
	probe := &config.RemoteConfig{Name: "x", Host: "h", User: "u", BasePath: "/w"}

	svc.SetRemoteWiring(remotesvc.NewWiring(nil, nil, nil))

	_, err := old.Registry.TransportFor(probe)
	assert.ErrorIs(t, err, remoteregistry.ErrRegistryClosed)
}

func TestSessionService_should_KeepRegistryOpen_When_SameWiringIsInstalledAgain(t *testing.T) {
	t.Parallel()
	svc := &SessionService{}
	w := remotesvc.NewWiring(nil, nil, nil)
	svc.SetRemoteWiring(w)

	svc.SetRemoteWiring(w)

	_, err := w.Registry.TransportFor(&config.RemoteConfig{Name: "x", Host: "h", User: "u", BasePath: "/w"})
	assert.NotErrorIs(t, err, remoteregistry.ErrRegistryClosed)
}

func TestSessionService_should_KeepRegistryOpen_When_NewWiringSharesTheRegistry(t *testing.T) {
	t.Parallel()
	svc := &SessionService{}
	old := remotesvc.NewWiring(nil, nil, nil)
	svc.SetRemoteWiring(old)
	keys := sshremote.NewKeyStore()

	svc.SetRemoteWiring(&remotesvc.Wiring{Registry: old.Registry, KeyStore: keys})

	_, err := old.Registry.TransportFor(&config.RemoteConfig{Name: "x", Host: "h", User: "u", BasePath: "/w"})
	assert.NotErrorIs(t, err, remoteregistry.ErrRegistryClosed)
}
