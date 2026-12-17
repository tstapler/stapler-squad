package remote

import (
	"fmt"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

// Wiring is the one set of remote collaborators a process builds: the identity and host-key stores
// and the registry that hands out transports over those same stores. Every consumer (session
// creation, restored sessions, RemoteService, health probers) shares it, so a trust decision and a
// cached transport are never split across two instances.
type Wiring struct {
	Registry   *remoteregistry.Registry
	KeyStore   *sshremote.KeyStore
	KnownHosts *sshremote.KnownHostsStore
}

// OpenWiring opens the default stores (the known-hosts file under the config directory and the OS
// keychain) and builds the registry over them. A nil pool uses the process-wide SSH pool.
func OpenWiring(pool *sshtransport.SSHClientPool) (*Wiring, error) {
	knownHosts, err := sshremote.NewKnownHostsStore()
	if err != nil {
		return nil, fmt.Errorf("open known hosts: %w", err)
	}
	return NewWiring(pool, sshremote.NewKeyStore(), knownHosts), nil
}

// NewWiring builds the registry, with the built-in kinds registered, over the given stores. The
// registry reads the saved remotes and feature flags from the current config on each use.
func NewWiring(pool *sshtransport.SSHClientPool, keyStore *sshremote.KeyStore, knownHosts *sshremote.KnownHostsStore) *Wiring {
	lookup := remoteregistry.LookupFromConfig(config.LoadConfig)
	opts := []remoteregistry.RegistryOption{
		remoteregistry.WithLookup(lookup),
		remoteregistry.WithFlagEnabled(remoteregistry.FlagsFromConfig(config.LoadConfig)),
	}
	if pool != nil {
		opts = append(opts, remoteregistry.WithSSHPool(pool))
	}
	reg := remoteregistry.NewRegistry(opts...)
	stores := func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return keyStore, knownHosts }
	if err := remoteregistry.RegisterBuiltinFactories(reg, remoteregistry.BuiltinDeps{Stores: stores, Lookup: lookup}); err != nil {
		log.Error("register built-in remote factories", "err", err)
	}
	return &Wiring{Registry: reg, KeyStore: keyStore, KnownHosts: knownHosts}
}
