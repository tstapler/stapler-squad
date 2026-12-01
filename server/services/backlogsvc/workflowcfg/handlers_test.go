package workflowcfg

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestBuildGuardInput_should_ConsultEachPortOnlyForItsTargetStatus(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "x", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)

	lookupErr := errors.New("lookup failed")
	cases := []struct {
		name                      string
		to                        domain.BacklogStatus
		shipped, blocked          bool
		blockersErr               error
		wantUnshipped, wantBlocks bool
	}{
		{name: "done with unshipped code", to: domain.BacklogStatusDone, blocked: true, wantUnshipped: true},
		{name: "done with shipped code", to: domain.BacklogStatusDone, shipped: true},
		{name: "in progress with a blocker", to: domain.BacklogStatusInProgress, blocked: true, wantBlocks: true},
		{name: "failed blocker lookup", to: domain.BacklogStatusInProgress, blocked: true, blockersErr: lookupErr},
		{name: "other target consults neither", to: domain.BacklogStatusReview, blocked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := New(Deps{
				Storage:               storage,
				HasUnresolvedBlockers: func(context.Context, string) (bool, error) { return tc.blocked, tc.blockersErr },
				IsCodeShippedToMain:   func(context.Context, string, string, string) bool { return tc.shipped },
			})
			got, err := h.BuildGuardInput(t.Context(), item, tc.to, "test")
			require.ErrorIs(t, err, tc.blockersErr)
			assert.Equal(t, tc.wantUnshipped, got.HasUnshippedCode)
			assert.Equal(t, tc.wantBlocks, got.HasUnresolvedBlockers)
		})
	}
}
