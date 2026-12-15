package hostclaim

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"
)

// AdvertisementEndpointPath is the HTTP path the gossip advertisement
// endpoint is served on. Shared between the client side (this file) and the
// server-side handler (server/auth/host_advertisement.go) so the two can't
// drift out of sync.
//
// Per docs/adr/ADR-002-workspace-host-registry-gossip.md and plan.md Story 3.2 Task 1: this is served on the existing
// --remote-port HTTPS server (main.go's startRemoteAccess, registered via
// server/auth.RegisterRoutes's shared mux) -- confirmed as the only
// cross-host-reachable HTTP surface in this codebase. It is deliberately
// NOT a new listener and NOT piggybacked on WorkspacePeer (which is
// local-only: DB + `tmux list-sessions`, see session/workspacepeers).
const AdvertisementEndpointPath = "/internal/host-advertisement"

// HostAdvertiser is the client side of the gossip-style advertisement
// exchange described in docs/adr/ADR-002-workspace-host-registry-gossip.md: it periodically POSTs this instance's own
// signed AdvertisementRecord to every peer currently known to HostRegistry,
// and performs the bounded one-hop re-gossip of records it learns about for
// the first time.
//
// Fan-out is bounded by construction rather than an explicit hop counter:
// HostRegistry.Advertise returns isNew=false for a repeat advertisement of
// an already-known HostIdentity, so a caller (the HTTP handler in
// server/auth/host_advertisement.go) only ever invokes ReGossip once per
// newly learned identity per receiving instance -- there is no recursive
// unbounded flood, just a single extra hop per new fact.
type HostAdvertiser struct {
	identity  HostIdentity
	registry  *HostRegistry
	addresses []string
	client    *http.Client
	interval  time.Duration
	tlsPin    func() string
	dialerFor func(HostID) DialFunc
}

// DialFunc opens a connection to addr, for example through a tunnel command.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// tunnelledTimeout covers starting the tunnel command (a `work ssh` login takes seconds).
const tunnelledTimeout = 30 * time.Second

// SetDialerFor lets a peer reached only through a tunnel be advertised to over it; a nil
// result dials directly. Without it a tunnelled peer's registry entry is never refreshed and
// expires after DefaultHostRegistryTTL. Call before Run.
func (a *HostAdvertiser) SetDialerFor(source func(HostID) DialFunc) { a.dialerFor = source }

func (a *HostAdvertiser) clientFor(id HostID) *http.Client {
	if a.dialerFor == nil {
		return a.client
	}
	dial := a.dialerFor(id)
	if dial == nil {
		return a.client
	}
	return &http.Client{
		Timeout: tunnelledTimeout,
		// One tunnel process per exchange: keep-alives would pool it forever in a transport that is discarded each round.
		Transport: &http.Transport{
			DialContext:         dial,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: tunnelledTimeout,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, // #nosec G402 -- transport-only TLS, as in NewHostAdvertiser
		},
	}
}

// SetTLSPin makes every later advertisement carry (and sign) this host's TLS leaf pin. A nil
// source, or one returning "", keeps the record in the pin-less v1 shape. Call before Run.
func (a *HostAdvertiser) SetTLSPin(source func() string) { a.tlsPin = source }

func (a *HostAdvertiser) build(at time.Time) AdvertisementRecord {
	if a.tlsPin != nil {
		if pin := a.tlsPin(); pin != "" {
			return BuildAdvertisementWithPin(a.identity, a.addresses, at, pin)
		}
	}
	return BuildAdvertisement(a.identity, a.addresses, at)
}

// NewHostAdvertiser constructs a HostAdvertiser that broadcasts addresses as
// this instance's own reachable AdvertisedAddress[] every interval.
func NewHostAdvertiser(identity HostIdentity, registry *HostRegistry, addresses []string, interval time.Duration) *HostAdvertiser {
	return &HostAdvertiser{
		identity:  identity,
		registry:  registry,
		addresses: addresses,
		// TLSClientConfig.InsecureSkipVerify: every peer's --remote-port
		// server (server/server.go's StartRemote) always serves TLS with a
		// locally-minted self-signed CA (server/tlscert/tls.go) -- there is no
		// shared CA between independently-provisioned hosts for per-
		// connection certificate verification to succeed against. Per
		// docs/adr/ADR-002-workspace-host-registry-gossip.md, peer identity is instead authenticated at the
		// application layer: HostRegistry.Advertise only accepts a record
		// whose Ed25519 signature verifies against a TOFU-pinned public
		// key. TLS here provides transport encryption only.
		client: &http.Client{
			Timeout:   5 * time.Second,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, // #nosec G402 -- see comment above: TLS is transport-only, identity is Ed25519/TOFU-verified at the application layer
		},
		interval: interval,
	}
}

// Run blocks, broadcasting this instance's advertisement to every known peer
// every interval, until ctx is cancelled. Callers should invoke this via
// `go advertiser.Run(ctx)` and cancel ctx during shutdown, mirroring the
// graceful-shutdown handling of other background loops in this package
// (e.g. SetupManager.WatchFile).
func (a *HostAdvertiser) Run(ctx context.Context) {
	ticker := time.NewTicker(a.interval)
	defer ticker.Stop()
	for {
		a.BroadcastOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// BroadcastOnce sends this instance's current advertisement to every peer
// presently known to the registry. Best-effort: an unreachable peer is
// skipped rather than aborting the whole round.
func (a *HostAdvertiser) BroadcastOnce(ctx context.Context) {
	record := a.build(time.Now())
	for _, peer := range a.registry.Snapshot() {
		client := a.clientFor(peer.HostID)
		for _, addr := range peer.AdvertisedAddress {
			_ = a.send(ctx, client, addr, record)
		}
	}
}

// SendAdvertisement POSTs record to addr's advertisement endpoint and, on
// success, upserts the responder's own self-advertisement (returned as the
// reply body) into the local registry.
func (a *HostAdvertiser) SendAdvertisement(ctx context.Context, addr string, record AdvertisementRecord) error {
	return a.send(ctx, a.client, addr, record)
}

func (a *HostAdvertiser) send(ctx context.Context, client *http.Client, addr string, record AdvertisementRecord) error {
	body, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("failed to marshal advertisement: %w", err)
	}
	// addr is a bare "host:port" (see main.go's selfAddresses, per docs/adr/ADR-002-workspace-host-registry-gossip.md's
	// AdvertisedAddress format) -- it needs an explicit scheme before it's a
	// valid absolute URL; without one, http.NewRequestWithContext fails to
	// parse it ("first path segment in URL cannot contain colon").
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+AdvertisementEndpointPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to build advertisement request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send advertisement to %s: %w", addr, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("advertisement to %s rejected: status %d", addr, resp.StatusCode)
	}

	var reply AdvertisementRecord
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return fmt.Errorf("failed to decode advertisement reply from %s: %w", addr, err)
	}
	if _, _, err := a.registry.Advertise(reply); err != nil {
		return fmt.Errorf("failed to record advertisement reply from %s: %w", addr, err)
	}
	return nil
}

// ReGossip fans record out to every peer this instance currently knows
// about, except record's own HostIdentity and any address in exclude
// (typically the sender's own AdvertisedAddress[], so a receiving instance
// doesn't immediately bounce the record straight back to where it came
// from). See the type doc comment for why this is safe from unbounded
// flooding without an explicit hop counter.
func (a *HostAdvertiser) ReGossip(ctx context.Context, record AdvertisementRecord, exclude map[string]bool) {
	for _, peer := range a.registry.Snapshot() {
		if peer.HostID.String() == record.HostIdentity.String() {
			continue
		}
		for _, addr := range peer.AdvertisedAddress {
			if exclude[addr] {
				continue
			}
			_ = a.SendAdvertisement(ctx, addr, record)
		}
	}
}
