package peertrust

import "github.com/tstapler/stapler-squad/session/hostclaim"

// FlagReader is the consumer-side port for the two config-only flags; the composition root
// wires the real readers.
type FlagReader interface {
	SessionMoveEnabled() bool
	PeerWriteChannelEnabled() bool
}

// Gate answers move-capability questions from the trust file. It satisfies hostclaim.TrustGate.
type Gate struct {
	store *Store
	flags FlagReader
}

// NewGate returns a Gate; a nil FlagReader denies everything.
func NewGate(store *Store, flags FlagReader) *Gate { return &Gate{store: store, flags: flags} }

// ReasonFlagOff is reported while either move flag is off.
const ReasonFlagOff = "flag_off"

func (g *Gate) allowed(id hostclaim.HostID, want func(PeerTrust) bool) (bool, string) {
	if g.flags == nil || !g.flags.SessionMoveEnabled() || !g.flags.PeerWriteChannelEnabled() {
		return false, ReasonFlagOff
	}
	p, ok, err := g.store.Get(id.String())
	if err != nil || !ok || p.State != StateApproved || p.IdentityChanged {
		return false, hostclaim.ReasonUntrusted
	}
	if !want(p) {
		return false, hostclaim.ReasonDirection
	}
	return true, ""
}

// AllowAcceptFrom reports whether from may send a session to this host.
func (g *Gate) AllowAcceptFrom(from hostclaim.HostID) (bool, string) {
	return g.allowed(from, func(p PeerTrust) bool { return p.MayAcceptFromPeer })
}

// AllowMoveTo reports whether this host may send a session to to.
func (g *Gate) AllowMoveTo(to hostclaim.HostID) (bool, string) {
	return g.allowed(to, func(p PeerTrust) bool { return p.MayMoveToPeer })
}
