package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

// Only a mergeable PR with finished CI refunds the prompt cap, and only once.
func TestReconcilePRPending_should_ResetThePromptBudget_OnlyWhen_PRRecovered(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	ctx := context.Background()
	f.storage.RecordFlowMarker(ctx, f.itemID, markerstore.FlowMarkerPRFixPrompt, "session|sig|1", 1)
	values := func() []string {
		markers, err := f.storage.ListFlowMarkersForItem(ctx, f.itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
		require.NoError(t, err)
		out := make([]string, len(markers))
		for i, m := range markers {
			out[i] = m.Value
		}
		return out
	}

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE", CIPending: true}
	f.sweep()
	require.Len(t, values(), 1, "running CI is not a recovery")

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
	f.sweep()
	f.sweep()
	got := values()
	require.Len(t, got, 2)
	assert.Contains(t, got[1], markerstore.PRFixPromptResetPrefix)
}
