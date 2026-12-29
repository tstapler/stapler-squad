package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/tymux"
)

// newTymuxSnapshotCmd backs the restart-loss check in scripts/install-service.sh.
func newTymuxSnapshotCmd() *cobra.Command {
	var out, compare string
	cmd := &cobra.Command{
		Use:           "tymux-snapshot",
		Short:         "Record live tymux sessions, or report which of a recorded set are gone",
		SilenceUsage:  true,
		SilenceErrors: true, // main prints the returned error
		RunE: func(cmd *cobra.Command, _ []string) error {
			now, err := tymux.TakeSessionSnapshot(cmd.Context())
			if err != nil {
				return err
			}
			if compare == "" {
				data, err := json.Marshal(now)
				if err != nil {
					return err
				}
				return os.WriteFile(out, data, 0o600)
			}
			data, err := os.ReadFile(compare) // #nosec G304 -- operator-supplied path to their own snapshot
			if err != nil {
				return err
			}
			var before tymux.SessionSnapshot
			if err := json.Unmarshal(data, &before); err != nil {
				return fmt.Errorf("invalid snapshot %s: %w", compare, err)
			}
			lost := tymux.LostSessions(before, now)
			for _, s := range lost {
				cmd.Printf("lost tymux session: %s (%s)\n", s.Name, s.ID)
			}
			if len(lost) > 0 {
				return fmt.Errorf("%d of %d tymux sessions did not survive the restart", len(lost), len(before.Sessions))
			}
			cmd.Printf("tymux sessions surviving the restart: %d of %d\n", len(before.Sessions), len(before.Sessions))
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "/dev/stdout", "file to write the snapshot to")
	cmd.Flags().StringVar(&compare, "compare", "", "snapshot to compare the current sessions against")
	return cmd
}
