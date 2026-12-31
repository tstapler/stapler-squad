package instance

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/writelease"
)

// The plan pane leaves the input box empty, so only the plan check holds automated text back,
// with pane_write_gate on or off.
func TestPlanReview_should_RefuseAutomatedWritesOnly(t *testing.T) {
	t.Parallel()
	screen, err := os.ReadFile("../detection/testdata/claude_plan_review_idle.txt")
	require.NoError(t, err)
	for name, gate := range map[string]bool{"write gate on": true, "write gate off": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, sent := newGatedInstance(t, string(screen))
			inst.SetDialogGate(func() bool { return gate })
			assert.True(t, inst.WaitingOnPerson())
			assert.ErrorIs(t, inst.CheckSubmit("looks good"), writelease.ErrDialogPending)

			lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
			require.True(t, ok)
			err := writelease.SendKeysWithTimeout(context.Background(), inst, lease, "looks good", writelease.DefaultSendKeysTimeout)
			assert.ErrorIs(t, err, writelease.ErrDialogPending)
			assert.ErrorIs(t, err, writelease.ErrLeaseBusy, "callers treat it as retry later")
			assert.Zero(t, sent())

			human, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
			require.True(t, ok)
			human.AllowHumanTyped()
			require.NoError(t, writelease.SendKeysWithTimeout(context.Background(), inst, human, "my comment", writelease.DefaultSendKeysTimeout))
			assert.Equal(t, 1, sent())
		})
	}
}
