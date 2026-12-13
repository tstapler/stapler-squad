package triage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// TestApplyTriageResultToUpdate_should_OnlySetValidPriorityAndCategory covers the
// decision table for what triage's assessed priority/item_category actually get
// applied vs. left alone: out-of-range priority, invalid/empty category, and the
// happy path all need to behave correctly for auto-spawn's priority ordering to be
// trustworthy (a clobbered or garbage value would be worse than never assigning one).
func TestApplyTriageResultToUpdate_should_OnlySetValidPriorityAndCategory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		priority     int
		itemCategory string
		wantPriority *int
		wantCategory *string
	}{
		{"valid priority and category", 1, "bugfix", intPtr(1), svctest.StrPtr("bugfix")},
		{"zero priority (omitted) leaves it unset", 0, "feature", nil, svctest.StrPtr("feature")},
		{"negative priority rejected", -1, "", nil, nil},
		{"priority above range rejected", 6, "", nil, nil},
		{"empty category leaves it unset", 3, "", intPtr(3), nil},
		{"invalid category rejected", 2, "not-a-real-category", intPtr(2), nil},
		{"all valid categories accepted", 3, "chore", intPtr(3), svctest.StrPtr("chore")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := &pipeline.HeadlessTriageResult{Priority: tc.priority, ItemCategory: tc.itemCategory}
			update := &backlogdto.BacklogItemUpdate{}
			applyTriageResultToUpdate(result, update)
			if tc.wantPriority == nil {
				assert.Nil(t, update.Priority)
			} else {
				require.NotNil(t, update.Priority)
				assert.Equal(t, *tc.wantPriority, *update.Priority)
			}
			if tc.wantCategory == nil {
				assert.Nil(t, update.Category)
			} else {
				require.NotNil(t, update.Category)
				assert.Equal(t, *tc.wantCategory, *update.Category)
			}
		})
	}
}

func TestApplyTriageResultToUpdate_should_NeverStoreModelWaiver_And_RepoCarriesExistingWaiverByText(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	existing, err := domain.SerializeAcCriteria([]domain.AcCriterion{
		{Index: 0, Text: "pending one", Status: domain.AcStatusWaived, WaiverReason: "owner call", WaivedBy: "owner"},
		{Index: 1, Text: "done one", Status: domain.AcStatusDone},
	})
	require.NoError(t, err)
	seeded, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "waived item", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: existing,
	})
	require.NoError(t, err)

	// Re-triage: reorders, inserts, and the model emits a bogus waived status plus waiver metadata.
	result := &pipeline.HeadlessTriageResult{AcceptanceCriteria: []domain.AcCriterion{
		{Text: "brand new", Status: domain.AcStatusWaived, WaiverReason: "model says so", WaivedBy: "model"},
		{Text: "done one", Status: domain.AcStatusDone},
		{Text: "Pending One", Status: domain.AcStatusPending},
	}}
	var update backlogdto.BacklogItemUpdate
	applyTriageResultToUpdate(result, &update)
	_, err = storage.UpdateBacklogItem(domain.WithAcActor(t.Context(), domain.AcActor{Class: domain.AcActorSystem, Source: "api"}), seeded.ID, update, nil)
	require.NoError(t, err)

	item, err := storage.GetBacklogItem(t.Context(), seeded.ID)
	require.NoError(t, err)
	got, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, domain.AcStatusPending, got[0].Status, "model-emitted waiver is normalised away")
	assert.Empty(t, got[0].WaivedBy)
	assert.Equal(t, domain.AcStatusWaived, got[2].Status, "existing waiver follows its text to the new index")
	assert.Equal(t, "owner call", got[2].WaiverReason)
	assert.NotEmpty(t, got[2].WaivedBy)
}
