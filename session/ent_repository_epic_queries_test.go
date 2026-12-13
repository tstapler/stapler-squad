package session

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent/backlogitem"
)

func TestRecordReplan_should_ReportLoss_When_ExpectedVersionIsStale(t *testing.T) {
	t.Parallel()
	repo, cleanup := createTestEntRepository(t)
	defer cleanup()
	ctx := context.Background()
	epic, err := repo.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic", PlanVersion: 1})
	require.NoError(t, err)

	v, ok, err := repo.RecordReplan(ctx, epic.ID, 1, `[{"version":2}]`)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 2, v)

	_, ok, err = repo.RecordReplan(ctx, epic.ID, 1, `[{"version":"stale"}]`)
	require.NoError(t, err)
	assert.False(t, ok, "a stale expected version loses the compare-and-swap")
	got, err := repo.GetBacklogItem(ctx, epic.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got.PlanVersion)
	assert.Equal(t, `[{"version":2}]`, got.PlanLog, "the losing writer does not overwrite the log")
}

func TestCreateBacklogItem_should_RejectMalformedEpicLinks(t *testing.T) {
	t.Parallel()
	repo, cleanup := createTestEntRepository(t)
	defer cleanup()
	ctx := context.Background()
	cases := []struct {
		name string
		data backlogdto.BacklogItemData
	}{
		{"parent_id", backlogdto.BacklogItemData{Title: "x", ParentID: "not-a-uuid"}},
		{"discovered_from_item_id", backlogdto.BacklogItemData{Title: "x", DiscoveredFromItemID: "not-a-uuid"}},
	}
	for _, tc := range cases {
		_, err := repo.CreateBacklogItem(ctx, tc.data)
		require.Error(t, err, tc.name)
		assert.Contains(t, err.Error(), tc.name)
	}
}

func TestListEpicChildren_should_IncludeLegacyIntegrationChild_When_ItLacksParentID(t *testing.T) {
	t.Parallel()
	repo, cleanup := createTestEntRepository(t)
	defer cleanup()
	ctx := context.Background()
	epic, sibs := newEpicWithSiblings(t, repo, 1)
	child, _, err := repo.CreateIntegrationChild(ctx, epic.ID, sibs, "make e2e")
	require.NoError(t, err)
	// Simulate a row written before the integration child carried parent_id.
	childID := uuid.MustParse(child.ID)
	_, err = repo.Client.BacklogItem.Update().Where(backlogitem.ID(childID)).ClearParentID().Save(ctx)
	require.NoError(t, err)

	children, err := repo.ListEpicChildren(ctx, epic.ID)
	require.NoError(t, err)
	require.Len(t, children, 1)
	assert.Equal(t, child.ID, children[0].ID)
}
