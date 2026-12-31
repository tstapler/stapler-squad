package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
)

// exchangeAdvertisements sends this host's advertisement to addr, records the reply in the
// registry and notes the peer as pending in the trust file. Nothing here approves anything.
func exchangeAdvertisements(ctx context.Context, env *peerEnv, addr string) (hostclaim.HostIdentity, hostclaim.RegistryEntry, error) {
	id, reg, err := env.identityAndRegistry()
	if err != nil {
		return id, hostclaim.RegistryEntry{}, err
	}
	own, err := env.ownAddresses()
	if err != nil {
		return id, hostclaim.RegistryEntry{}, err
	}
	body, err := json.Marshal(hostclaim.BuildAdvertisementWithPin(id, own, env.Now(), env.OwnPin))
	if err != nil {
		return id, hostclaim.RegistryEntry{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+hostclaim.AdvertisementEndpointPath, bytes.NewReader(body))
	if err != nil {
		return id, hostclaim.RegistryEntry{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := env.httpClient().Do(req)
	if err != nil {
		return id, hostclaim.RegistryEntry{}, fmt.Errorf("advertise to %s: %w", addr, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return id, hostclaim.RegistryEntry{}, fmt.Errorf("advertisement to %s rejected: status %d", addr, resp.StatusCode)
	}
	var reply hostclaim.AdvertisementRecord
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&reply); err != nil {
		return id, hostclaim.RegistryEntry{}, fmt.Errorf("decode advertisement reply from %s: %w", addr, err)
	}
	if _, _, err := reg.Advertise(reply); err != nil {
		return id, hostclaim.RegistryEntry{}, err
	}
	entry, ok := reg.Lookup(reply.HostIdentity)
	if !ok {
		return id, hostclaim.RegistryEntry{}, fmt.Errorf("%s answered with an advertisement the registry did not accept", addr)
	}
	trust, err := env.trust()
	if err != nil {
		return id, entry, err
	}
	_, err = trust.Observe(peertrust.ObserveInput{HostID: entry.HostID.String(), PublicKey: entry.PublicKey, TLSPin: entry.TLSPin}, env.Now())
	return id, entry, err
}

func newPeerAddCmd(env *peerEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "add <host:port>",
		Short: "Seed a peer by sending one advertisement to its address",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, e, err := exchangeAdvertisements(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			fp := peertrust.FingerprintOf(e.PublicKey)
			fmt.Fprintf(cmd.OutOrStdout(), "Added %s as pending.\nDisplay only: compare with the other host's console, do not trust this value: %s\nApprove it with: stapler-squad peer approve %s\n",
				e.HostID, fp.Display(), e.HostID)
			return nil
		},
	}
}
