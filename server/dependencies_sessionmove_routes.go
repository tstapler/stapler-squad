package server

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/peertrust"
	"github.com/tstapler/stapler-squad/session/peertunnel"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveSessionPort is the full SessionPort, built from its source and target halves.
type moveSessionPort struct {
	liveMoveSource
	liveMoveTarget
}

var _ sessionmove.SessionPort = moveSessionPort{}

// NewMoveSessionPort joins the source and target adapters into one port.
func newMoveSessionPort(src liveMoveSource, tgt liveMoveTarget) sessionmove.SessionPort {
	return moveSessionPort{liveMoveSource: src, liveMoveTarget: tgt}
}

// errMovePeerPinMissing means the peer has no verified TLS pin yet, so the move cannot dial it.
var errMovePeerPinMissing = errors.New("sessionmove: peer has no verified TLS pin; pair it again")

// registryEndpointResolver resolves a paired peer from the host registry and dials it with its
// TLS leaf key pinned. The chain is self-signed, so the pin is the whole trust decision and a
// missing pin fails closed.
type registryEndpointResolver struct {
	Registry *hostclaim.HostRegistry
	// Trust holds the pin a successful pairing approved. It wins over the registry's advertised
	// pin: pairing verified it on the very connection path the move will use, and a pairing
	// writes only here.
	Trust interface {
		Get(hostID string) (peertrust.PeerTrust, bool, error)
	}
	// DialContext, when set, reaches the peer through a tunnel (the --via transport).
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	// Route returns the tunnel command a host was paired through; it overrides DialContext.
	Route func(hostID string) ([]string, bool)
}

func (r registryEndpointResolver) resolve(_ context.Context, id movespec.HostID) (sessionmove.PeerEndpoint, error) {
	hid, err := hostclaim.ParseHostID(string(id))
	if err != nil {
		return sessionmove.PeerEndpoint{}, err
	}
	entry, ok := r.Registry.Lookup(hid)
	if !ok || len(entry.AdvertisedAddress) == 0 {
		return sessionmove.PeerEndpoint{}, fmt.Errorf("sessionmove: peer %s is not in the host registry", id)
	}
	pin := r.pinFor(string(id), entry.TLSPin)
	if pin == "" {
		return sessionmove.PeerEndpoint{}, errMovePeerPinMissing
	}
	dial := r.DialContext
	if r.Route != nil {
		if argv, ok := r.Route(string(id)); ok {
			dial = peertunnel.Dialer{Argv: argv}.DialContext
		}
	}
	tr := &http.Transport{
		TLSClientConfig:     pinnedTLSConfig(pin),
		DialContext:         dial,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return sessionmove.PeerEndpoint{
		BaseURL:   "https://" + entry.AdvertisedAddress[0],
		HTTP:      &http.Client{Transport: tr, Timeout: 5 * time.Minute},
		PublicKey: entry.PublicKey,
	}, nil
}

// pinFor prefers the pin a pairing approved, then the registry's advertised pin.
func (r registryEndpointResolver) pinFor(hostID, advertised string) string {
	if r.Trust != nil {
		if p, ok, err := r.Trust.Get(hostID); err == nil && ok && p.State == peertrust.StateApproved && p.ApprovedPin != "" {
			return p.ApprovedPin
		}
	}
	return advertised
}

// pinnedTLSConfig accepts exactly the leaf whose SPKI hash equals pin.
func pinnedTLSConfig(pin string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // replaced by the SPKI pin check below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("sessionmove: peer presented no certificate")
			}
			leaf, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
			if hex.EncodeToString(sum[:]) != pin {
				return errors.New("sessionmove: peer TLS key does not match its pin")
			}
			return nil
		},
	}
}

// SessionMoveConfig wires the move endpoints onto the shared remote-port mux.
type SessionMoveConfig struct {
	ConfigDir string
	Identity  hostclaim.HostIdentity
	Registry  *hostclaim.HostRegistry
	Moves     *movestore.Moves
	Session   sessionmove.SessionPort
	Code      sessionmove.CodePort
	// Transports are the code transports besides origin; DefaultTransport is used when a move
	// names none (a transport name or auto; empty is origin).
	Transports       []sessionmove.CodeTransport
	DefaultTransport string
	// Tomb, when set, revives the archived copy a return move finds on this host.
	Tomb sessionmove.TombstonePort
	// DialContext routes peer traffic through a tunnel; nil dials directly.
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	// Route returns the tunnel command a peer was paired through; nil means every peer is direct.
	Route func(hostID string) ([]string, bool)
	// Flags defaults to the live config reader. Tests inject a fake.
	Flags interface {
		sessionmove.FlagReader
		peertrust.FlagReader
	}
	Now func() time.Time
}

// RegisterSessionMove builds the move service and serves its endpoints. With session_move or
// peer_write_channel off (the default) every route answers 404, so registering changes nothing
// until the operator turns both config-only flags on. The returned service starts moves.
func RegisterSessionMove(mux *http.ServeMux, c SessionMoveConfig) (*sessionmove.Service, error) {
	trust, err := peertrust.NewStore(c.ConfigDir)
	if err != nil {
		return nil, err
	}
	flags := c.Flags
	if flags == nil {
		flags = flagsvc.MoveFlagReader{Config: config.LoadConfig}
	}
	staging := filepath.Join(c.ConfigDir, "move-staging")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return nil, fmt.Errorf("create move staging dir: %w", err)
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	self := movespec.HostID(c.Identity.ID.String())
	svc := &sessionmove.Service{
		Self: self, Identity: c.Identity, Store: c.Moves, Session: c.Session, Code: c.Code, Tomb: c.Tomb, Transports: c.Transports, DefaultTransport: c.DefaultTransport,
		Keys: sessionmove.RegistryKeys{Registry: c.Registry}, Flags: flags, StagingDir: staging, Now: now, Observe: moveObserver(), OnStepError: logMoveStepError, OnWarning: logMoveWarning,
		Peers: &sessionmove.HTTPClient{
			Identity: c.Identity, Now: now,
			Resolve: registryEndpointResolver{Registry: c.Registry, Trust: trust, DialContext: c.DialContext, Route: c.Route}.resolve,
		},
	}
	sessionmove.RegisterRoutes(mux, sessionmove.HandlerDeps{
		Svc: svc, Identity: c.Identity, Registry: c.Registry, Gate: peertrust.NewGate(trust, flags), ProcessStart: now(),
	})
	return svc, nil
}
