package commands

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
	"github.com/tstapler/stapler-squad/session/peertunnel"
)

type peerPairHello struct {
	HostID    string `json:"host_id"`
	PublicKey []byte `json:"public_key"`
	TLSPin    string `json:"tls_pin"`
	NonceT    []byte `json:"nonce_t"`
}

func newPeerPairCmd(env *peerEnv) *cobra.Command {
	var codeStdin bool
	var rejectedCode string
	cmd := &cobra.Command{
		Use:   "pair <host:port>",
		Short: "Pair with a peer using the one-time code its operator minted with pair-offer",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("code") {
				return errors.New("--code is not accepted: a code in argv lands in shell history; use the prompt or --code-stdin")
			}
			code, err := readPairingCode(cmd, env, codeStdin)
			if err != nil {
				return err
			}
			return runPair(cmd, env, args[0], code)
		},
	}
	cmd.Flags().BoolVar(&codeStdin, "code-stdin", false, "read the pairing code from stdin")
	cmd.Flags().StringVar(&rejectedCode, "code", "", "rejected: never pass the code in argv")
	_ = cmd.Flags().MarkHidden("code")
	return cmd
}

func readPairingCode(cmd *cobra.Command, env *peerEnv, fromStdin bool) (string, error) {
	if fromStdin {
		return readLine(env.Stdin)
	}
	fmt.Fprint(cmd.OutOrStdout(), "Pairing code: ")
	code, err := env.ReadSecret()
	fmt.Fprintln(cmd.OutOrStdout())
	return strings.TrimSpace(code), err
}

func runPair(cmd *cobra.Command, env *peerEnv, addr, code string) error {
	ctx := cmd.Context()
	key, err := peertrust.MACKey(code)
	if err != nil {
		return err
	}
	self, peer, err := exchangeAdvertisements(ctx, env, addr)
	if err != nil {
		return err
	}
	observed, err := env.ObservedPin(ctx, addr)
	if err != nil {
		return err
	}
	var hello peerPairHello
	if err := postPair(ctx, env, self, peer, addr, map[string]string{"phase": "hello"}, &hello); err != nil {
		return err
	}
	if hello.HostID != peer.HostID.String() || !bytes.Equal(hello.PublicKey, peer.PublicKey) || hello.TLSPin != observed {
		return errors.New("pairing_transcript_mismatch: the peer's answer disagrees with its advertised key or the TLS certificate on the wire")
	}
	nS := make([]byte, 16)
	if _, err := io.ReadFull(randReader(), nS); err != nil {
		return err
	}
	tr := peertrust.Transcript{
		SID: self.ID.String(), SPub: self.PublicKey, SPin: env.OwnPin,
		TID: peer.HostID.String(), TPub: ed25519.PublicKey(peer.PublicKey), TPin: observed, NS: nS, NT: hello.NonceT,
	}
	var proved struct {
		MACT []byte `json:"mac_t"`
	}
	if err := postPair(ctx, env, self, peer, addr, map[string]any{
		"phase": "prove", "s_pub": []byte(self.PublicKey), "s_pin": env.OwnPin, "n_s": nS, "n_t": hello.NonceT,
		"display_name": "", "mac_s": peertrust.ProofS(key, tr),
	}, &proved); err != nil {
		return err
	}
	if err := verifyPeerProof(key, tr, proved.MACT); err != nil {
		return err
	}
	trust, err := env.trust()
	if err != nil {
		return err
	}
	if _, err := trust.ApprovePaired(peertrust.ObserveInput{HostID: peer.HostID.String(), PublicKey: peer.PublicKey, TLSPin: observed}, env.Now()); err != nil {
		return err
	}
	if len(env.ViaArgv) > 0 {
		dir, err := env.dir()
		if err != nil {
			return err
		}
		if err := peertunnel.NewRoutes(dir).Save(peer.HostID.String(), env.ViaArgv); err != nil {
			return fmt.Errorf("remember tunnel route: %w", err)
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "paired with %s; both directions approved\n", peer.HostID)
	return nil
}

// postPair sends one v2-signed pairing request, verifies the signed response against the
// registry key and decodes it into out. A non-200 answer surfaces its reason line.
func postPair(ctx context.Context, env *peerEnv, self hostclaim.HostIdentity, peer hostclaim.RegistryEntry, addr string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+hostclaim.PeerPairPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	nonce, err := hostclaim.SignOutgoing(req, self, peer.HostID, body, env.Now(), nil)
	if err != nil {
		return err
	}
	resp, err := env.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("pairing request to %s: %w", addr, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("peer refused pairing (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if err := hostclaim.VerifyResponseV2(ed25519.PublicKey(peer.PublicKey), nonce, resp.StatusCode, raw, resp.Header.Get(hostclaim.PeerResponseSigHeader)); err != nil {
		return fmt.Errorf("pairing response signature: %w", err)
	}
	return json.Unmarshal(raw, out)
}

// verifyPeerProof checks the target's MAC over the transcript; failing it approves nothing.
func verifyPeerProof(key []byte, tr peertrust.Transcript, got []byte) error {
	if !peertrust.VerifyProof(peertrust.ProofT(key, tr), got) {
		return errors.New("pairing_transcript_mismatch: the peer's proof does not verify; nothing was approved")
	}
	return nil
}
