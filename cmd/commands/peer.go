package commands

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
	"github.com/tstapler/stapler-squad/session/peertunnel"
)

// peerListFooter labels fingerprints in `peer list` as display-only (ADR-001 display rule).
const peerListFooter = "Fingerprints shown here are what the peer presented. Compare with the other host's console; this list is not proof."

// peerEnv holds the process-level seams of the peer commands so tests can drive them without
// a terminal, a real config directory or a real TLS handshake.
type peerEnv struct {
	Dir          string // holds the host identity, registry, trust file and pairing offers
	Now          func() time.Time
	Stdin        io.Reader
	IsTerminal   func() bool
	ReadSecret   func() (string, error)
	OwnAddresses []string
	// Hostname names this host when OwnAddresses is empty; nil means os.Hostname.
	Hostname func() (string, error)
	OwnPin   string
	// ObservedPin returns the TLS leaf pin the peer at addr presents on the wire.
	ObservedPin func(ctx context.Context, addr string) (string, error)
	OnDenied    func(reason string)
	// Dial replaces the TCP dial for pairing and advertisement traffic (the --via tunnel); nil
	// means a direct connection.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// SetFlag persists a config flag; nil means the real config file.
	SetFlag func(name string, value bool) error
	// ViaArgv is the tunnel command set by useVia; a successful pairing stores it as the peer's route.
	ViaArgv []string
}

// httpClient builds the pairing HTTP client over env.Dial. It skips certificate verification
// because the pairing transcript binds the observed TLS pin.
func (e *peerEnv) httpClient() *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // #nosec G402 -- pin is bound into the MAC transcript
	if e.Dial != nil {
		tr.DialContext = e.Dial
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: tr}
}

// useVia routes pairing traffic through a command (for example `work ssh <ws> -- stapler-squad peer-bridge`).
func (e *peerEnv) useVia(argv []string) {
	e.ViaArgv = argv
	e.Dial = peertunnel.Dialer{Argv: argv}.DialContext
	e.ObservedPin = func(ctx context.Context, addr string) (string, error) {
		return observedPinVia(ctx, e.Dial, addr)
	}
}

func defaultPeerEnv() *peerEnv {
	return &peerEnv{
		Now:        time.Now,
		Stdin:      os.Stdin,
		IsTerminal: func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }, // #nosec G115 -- fd fits int
		ReadSecret: func() (string, error) {
			b, err := term.ReadPassword(int(os.Stdin.Fd())) // #nosec G115 -- fd fits int
			return string(b), err
		},
		ObservedPin: dialObservedPin,
	}
}

// ownAddresses is what this host advertises. A CLI invocation has no listener to read an address
// from, so it falls back to hostname:defaultPeerPort, which the registry accepts but a peer behind
// a tunnel cannot dial back.
func (e *peerEnv) ownAddresses() ([]string, error) {
	if len(e.OwnAddresses) > 0 {
		return e.OwnAddresses, nil
	}
	hostname := e.Hostname
	if hostname == nil {
		hostname = os.Hostname
	}
	name, err := hostname()
	if err != nil {
		return nil, fmt.Errorf("own address: %w", err)
	}
	return []string{net.JoinHostPort(name, strconv.Itoa(defaultPeerPort))}, nil
}

func (e *peerEnv) dir() (string, error) {
	if e.Dir != "" {
		return e.Dir, nil
	}
	return config.GetConfigDir()
}

func (e *peerEnv) trust() (*peertrust.Store, error) {
	dir, err := e.dir()
	if err != nil {
		return nil, err
	}
	st, err := peertrust.NewStore(dir)
	if err != nil {
		return nil, err
	}
	st.OnApprovalDenied = e.OnDenied
	return st, nil
}

func (e *peerEnv) offers() (*peertrust.OfferStore, error) {
	dir, err := e.dir()
	if err != nil {
		return nil, err
	}
	return peertrust.NewOfferStore(dir)
}

func (e *peerEnv) identityAndRegistry() (hostclaim.HostIdentity, *hostclaim.HostRegistry, error) {
	dir, err := e.dir()
	if err != nil {
		return hostclaim.HostIdentity{}, nil, err
	}
	id, err := hostclaim.LoadOrCreateHostIdentity(dir)
	if err != nil {
		return hostclaim.HostIdentity{}, nil, err
	}
	reg, err := hostclaim.NewHostRegistry(dir, hostclaim.DefaultHostRegistryTTL)
	return id, reg, err
}

// dialObservedPin returns the SPKI SHA-256 of the leaf certificate addr presents. TLS only
// carries transport encryption here, so verification is skipped and the pin is the datum.
func dialObservedPin(ctx context.Context, addr string) (string, error) {
	return observedPinVia(ctx, nil, addr)
}

func observedPinVia(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), addr string) (string, error) {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	raw, err := dial(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("dial %s: %w", addr, err)
	}
	conn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- the pin is what is being measured
	defer func() { _ = conn.Close() }()
	if err := conn.HandshakeContext(ctx); err != nil {
		return "", fmt.Errorf("dial %s: %w", addr, err)
	}
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", errors.New("peer presented no certificate")
	}
	sum := sha256.Sum256(certs[0].RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:]), nil
}

// NewPeerCmd is the operator-only `peer` command group. It edits the trust file directly: no
// RPC an agent can call approves a peer.
func NewPeerCmd() *cobra.Command { return newPeerCmd(defaultPeerEnv()) }

func newPeerCmd(env *peerEnv) *cobra.Command {
	cmd := &cobra.Command{Use: "peer", Short: "Manage trusted peer hosts (operator only)"}
	cmd.AddCommand(newPeerPairOfferCmd(env), newPeerPairCmd(env), newPeerApproveCmd(env),
		newPeerListCmd(env), newPeerRevokeCmd(env), newPeerAddCmd(env), newPeerEnableMovesCmd(env))
	var via string
	cmd.PersistentFlags().StringVar(&via, "via", "", "Reach the peer through this command's stdio (for example \"work ssh WS -- stapler-squad peer-bridge\")")
	cmd.PersistentPreRunE = func(*cobra.Command, []string) error {
		if via != "" {
			argv, err := resolveViaArgv(via)
			if err != nil {
				return err
			}
			env.useVia(argv)
		}
		return nil
	}
	return cmd
}

func newPeerPairOfferCmd(env *peerEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "pair-offer",
		Short: "Mint a one-time pairing code (valid 5 minutes) to give the other host's operator",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			offers, err := env.offers()
			if err != nil {
				return err
			}
			offer, err := offers.Create(nil, env.Now())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Pairing code: %s\nGive it to the other host's operator out of band. It works once and expires in %d minutes.\n",
				offer.Code, int(peertrust.OfferTTL.Minutes()))
			return nil
		},
	}
}

type peerListRow struct {
	HostID             string `json:"host_id"`
	DisplayName        string `json:"display_name,omitempty"`
	State              string `json:"state"`
	LastSeenAt         string `json:"last_seen_at"`
	Fingerprint        string `json:"fingerprint"`
	FingerprintDisplay bool   `json:"display_only"`
	IdentityChanged    bool   `json:"identity_changed,omitempty"`
}

func newPeerListCmd(env *peerEnv) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List peers with their trust state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			trust, err := env.trust()
			if err != nil {
				return err
			}
			peers, err := trust.List()
			if err != nil {
				return err
			}
			rows := make([]peerListRow, 0, len(peers))
			for _, p := range peers {
				rows = append(rows, peerListRow{
					HostID: p.HostID, DisplayName: p.DisplayName, State: string(p.State),
					LastSeenAt: p.LastSeenAt.UTC().Format(time.RFC3339), Fingerprint: p.Fingerprint().Display(),
					FingerprintDisplay: true, IdentityChanged: p.IdentityChanged,
				})
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return json.NewEncoder(out).Encode(rows)
			}
			for _, r := range rows {
				fmt.Fprintf(out, "%s\t%s\t%s\t%s (display only)\n", r.HostID, r.State, r.LastSeenAt, r.Fingerprint)
			}
			fmt.Fprintln(out, peerListFooter)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func newPeerRevokeCmd(env *peerEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "revoke <host-id>",
		Short: "Revoke a peer's trust",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			trust, err := env.trust()
			if err != nil {
				return err
			}
			if _, err := trust.Revoke(args[0], env.Now()); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "revoked %s\n", args[0])
			return nil
		},
	}
}

func readLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func randReader() io.Reader { return rand.Reader }
