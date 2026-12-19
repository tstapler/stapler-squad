package commands

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/peertrust"
)

const approvePrompt = "Type the fingerprint shown on the other host's console (do not copy it from the browser): "

func newPeerApproveCmd(env *peerEnv) *cobra.Command {
	var direction string
	cmd := &cobra.Command{
		Use:   "approve <host-id>",
		Short: "Approve a pending peer by typing the fingerprint from its own console",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := parseDirection(direction)
			if err != nil {
				return err
			}
			if !env.IsTerminal() {
				return errors.New("approval requires an interactive terminal")
			}
			trust, err := env.trust()
			if err != nil {
				return err
			}
			if _, ok, err := trust.Get(args[0]); err != nil {
				return err
			} else if !ok {
				return fmt.Errorf("%w: %s", peertrust.ErrUnknownPeer, args[0])
			}
			fmt.Fprint(cmd.OutOrStdout(), approvePrompt)
			typed, err := readLine(env.Stdin)
			if err != nil {
				return fmt.Errorf("read fingerprint: %w", err)
			}
			p, err := trust.ApproveWithTypedFingerprint(args[0], typed, dir, env.Now())
			if err != nil {
				if errors.Is(err, peertrust.ErrFingerprintMismatch) {
					return errors.New("fingerprint_mismatch: the typed value does not match the pending peer; nothing was approved")
				}
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "\napproved %s (%s) fingerprint %s\n", p.HostID, direction, p.Fingerprint().Display())
			return nil
		},
	}
	cmd.Flags().StringVar(&direction, "direction", "both", "send, receive or both")
	return cmd
}

func parseDirection(s string) (peertrust.Direction, error) {
	switch d := peertrust.Direction(s); d {
	case peertrust.DirectionSend, peertrust.DirectionReceive, peertrust.DirectionBoth:
		return d, nil
	}
	return "", fmt.Errorf("--direction must be send, receive or both, got %q", s)
}
