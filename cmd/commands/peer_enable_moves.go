package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
)

// moveFlags are the config-only flags a host needs for session moves. The server reads them at
// startup, so a restart is needed for the change to take effect.
var moveFlags = []string{featureflags.PeerWriteChannelFlagName, featureflags.SessionMoveFlagName}

func defaultSetFlag(name string, value bool) error {
	return config.LoadConfig().SetFeatureFlag(name, value)
}

func newPeerEnableMovesCmd(env *peerEnv) *cobra.Command {
	var disable bool
	cmd := &cobra.Command{
		Use:   "enable-moves",
		Short: "Turn on (or with --disable, off) session moves and the peer write channel in this host's config",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			set := env.SetFlag
			if set == nil {
				set = defaultSetFlag
			}
			for _, name := range moveFlags {
				if err := set(name, !disable); err != nil {
					return fmt.Errorf("set %s: %w", name, err)
				}
			}
			state := "enabled"
			if disable {
				state = "disabled"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Session moves %s (flags %v). Restart stapler-squad for this to take effect.\n", state, moveFlags)
			return nil
		},
	}
	cmd.Flags().BoolVar(&disable, "disable", false, "Turn the flags off instead of on")
	return cmd
}
