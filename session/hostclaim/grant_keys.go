package hostclaim

import (
	"crypto/ed25519"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// GrantKeyResolver adapts the peer registry to movespec.KeyResolver, so an ActivationGrant
// verifies against the Ed25519 key pinned (TOFU) for its source host.
type GrantKeyResolver struct {
	Registry *HostRegistry
}

// PublicKey returns the pinned key of id; it reports false for a malformed or unenrolled host
// and for a zero resolver.
func (g GrantKeyResolver) PublicKey(id movespec.HostID) (ed25519.PublicKey, bool) {
	if g.Registry == nil {
		return nil, false
	}
	host, err := ParseHostID(string(id))
	if err != nil {
		return nil, false
	}
	entry, ok := g.Registry.Lookup(host)
	if !ok {
		return nil, false
	}
	return entry.PublicKey, true
}
