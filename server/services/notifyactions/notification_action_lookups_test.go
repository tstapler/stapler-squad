package notifyactions

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

type fakeGuidanceLister []*domain.GuidanceRequestData

func (f fakeGuidanceLister) ListAllPendingGuidanceRequests(context.Context) ([]*domain.GuidanceRequestData, error) {
	return f, nil
}

func TestGuidanceLookup_should_FlagOnlyBatchedAsks_When_RowsAreMixed(t *testing.T) {
	t.Parallel()
	lookup := NewGuidanceLookup(fakeGuidanceLister{{ID: "ask", AskVersion: 1}, {ID: "legacy"}})

	open, err := lookup.OpenGuidance(context.Background(), []string{"ask", "legacy"})

	require.NoError(t, err)
	require.Len(t, open, 2)
	assert.True(t, open["ask"].BatchedAsk)
	assert.False(t, open["legacy"].BatchedAsk)
}
