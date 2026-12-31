package remote

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

func TestNewWiring_should_RegisterBuiltinKindsAndKeepGivenStores(t *testing.T) {
	t.Parallel()
	keys := sshremote.NewKeyStore()

	w := NewWiring(nil, keys, nil)

	assert.Same(t, keys, w.KeyStore)
	assert.ElementsMatch(t, []remotespec.RemoteKind{remotespec.KindSSH, remotespec.KindSSHConfig, remotespec.KindStdio}, w.Registry.Kinds())
}

func TestNewRemoteService_should_Panic_When_NoRegistryInjected(t *testing.T) {
	t.Parallel()
	assert.Panics(t, func() { NewRemoteService(nil, nil, func() *config.Config { return &config.Config{} }) })
}
