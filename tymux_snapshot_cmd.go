package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/tymux"
)

// compareTymuxSnapshot fails only when the daemon was stopped or replaced; sessions missing under
// the same daemon are printed but not treated as a failed restart.
func compareTymuxSnapshot(cmd *cobra.Command, path string, take func(context.Context) (tymux.SessionSnapshot, error)) error {
	data, err := os.ReadFile(path) // #nosec G304 -- operator-supplied path to their own snapshot
	if err != nil {
		return err
	}
	var before tymux.SessionSnapshot
	if err := json.Unmarshal(data, &before); err != nil {
		return fmt.Errorf("invalid snapshot %s: %w", path, err)
	}
	if len(before.Sessions) == 0 {
		cmd.Println("no tymux sessions were live before the restart")
		return nil
	}
	now, err := take(cmd.Context())
	if err != nil {
		return err
	}
	lost, daemonLost := tymux.LostSessions(before, now)
	for _, s := range lost {
		cmd.Printf("tymux session gone: %s (%s)\n", s.Name, s.ID)
	}
	if daemonLost {
		return fmt.Errorf("tymuxd was stopped or replaced: %d tymux sessions did not survive the restart", len(lost))
	}
	cmd.Printf("tymux sessions surviving the restart: %d of %d\n", len(before.Sessions)-len(lost), len(before.Sessions))
	return nil
}

// newTymuxSnapshotCmd backs the restart-loss check in scripts/install-service.sh.
func newTymuxSnapshotCmd() *cobra.Command {
	var out, compare string
	cmd := &cobra.Command{
		Use:           "tymux-snapshot",
		Short:         "Record live tymux sessions, or report which of a recorded set are gone",
		SilenceUsage:  true,
		SilenceErrors: true, // main prints the returned error
		RunE: func(cmd *cobra.Command, _ []string) error {
			if compare == "" {
				now, err := tymux.TakeSessionSnapshot(cmd.Context())
				if err != nil {
					return err
				}
				data, err := json.Marshal(now)
				if err != nil {
					return err
				}
				return os.WriteFile(out, data, 0o600)
			}
			return compareTymuxSnapshot(cmd, compare, tymux.TakeSessionSnapshot)
		},
	}
	cmd.Flags().StringVar(&out, "out", "/dev/stdout", "file to write the snapshot to")
	cmd.Flags().StringVar(&compare, "compare", "", "snapshot to compare the current sessions against")
	return cmd
}
