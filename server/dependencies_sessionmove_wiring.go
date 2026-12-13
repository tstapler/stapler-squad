package server

import (
	"context"
	"net/http"
	"time"

	"github.com/tstapler/stapler-squad/config"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
)

// PeerPairingConfig wires POST /internal/peer-pair onto the shared remote-port mux.
type PeerPairingConfig struct {
	ConfigDir string // holds the trust file and pairing offers; the operator CLI edits the same files
	Identity  hostclaim.HostIdentity
	Registry  *hostclaim.HostRegistry
	// TLSPin returns this host's TLS leaf pin as peers see it on the wire; "" until known.
	TLSPin func() string
	// TLSPinFor, when set, wins over TLSPin: the pin of the leaf served on the request's own connection.
	TLSPinFor func(*http.Request) string
	// Flags defaults to the live config reader. Tests inject a fake.
	Flags interface{ PeerWriteChannelEnabled() bool }
	Now   func() time.Time
}

// RegisterPeerPairing serves the pairing endpoint. With peer_write_channel off (the default)
// the route answers 404 for every caller, so registering it changes nothing until the operator
// turns the config-only flag on.
func RegisterPeerPairing(mux *http.ServeMux, c PeerPairingConfig) error {
	trust, err := peertrust.NewStore(c.ConfigDir)
	if err != nil {
		return err
	}
	offers, err := peertrust.NewOfferStore(c.ConfigDir)
	if err != nil {
		return err
	}
	flags := c.Flags
	if flags == nil {
		flags = flagsvc.MoveFlagReader{Config: config.LoadConfig}
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	pin := c.TLSPin
	if pin == nil {
		pin = func() string { return "" }
	}
	serverauth.RegisterPeerPairRoute(mux, serverauth.PeerPairDeps{
		Identity: c.Identity, Registry: c.Registry, Trust: trust, Offers: offers, Flags: flags,
		TLSPin: pin, TLSPinFor: c.TLSPinFor, ProcessStart: now(), Now: now,
	})
	return nil
}

// moveTombstoneSource is the slice of the move store the tombstone guard reads.
type moveTombstoneSource interface {
	MovedTo(ctx context.Context, sessionUUID string) (movespec.HostID, bool, error)
}

// moveTombstoneAdapter adapts the move store to services.MoveTombstoneLookup.
type moveTombstoneAdapter struct{ src moveTombstoneSource }

func (a moveTombstoneAdapter) MovedTo(ctx context.Context, sessionUUID string) (string, bool, error) {
	host, moved, err := a.src.MovedTo(ctx, sessionUUID)
	return string(host), moved, err
}
