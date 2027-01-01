package session_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestKeepAcCriterion_should_RecordTextHashAndAudit_When_TextIsUnchanged(t *testing.T) {
	t.Parallel()
	repo := session.NewTestEntRepository(t)
	id := newWaiverItem(t, repo)

	require.NoError(t, repo.KeepAcCriterion(context.Background(), id, 0, domain.CriterionTextHash("Needs  macOS proof")))

	got := loadCriteria(t, repo, id)
	assert.True(t, got[0].IsOwnerKept())
	assert.Equal(t, domain.AcStatusPending, got[0].Status)
	audit, err := repo.ListAcAudit(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, audit, 1)
	assert.Equal(t, "owner_kept", audit[0].NewStatus)
}

func TestKeepAcCriterion_should_Refuse_When_TextChangedOrCriterionSettled(t *testing.T) {
	t.Parallel()
	repo := session.NewTestEntRepository(t)
	id := newWaiverItem(t, repo)
	ctx := context.Background()

	assert.ErrorIs(t, repo.KeepAcCriterion(ctx, id, 0, domain.CriterionTextHash("edited")), backlogdto.ErrAcCriterionTextChanged)
	assert.ErrorIs(t, repo.KeepAcCriterion(ctx, id, 1, domain.CriterionTextHash("other")), backlogdto.ErrAcCriterionAlreadyDone)
	require.NoError(t, repo.WaiveAcCriterion(ctx, id, 0, "why"))
	assert.ErrorIs(t, repo.KeepAcCriterion(ctx, id, 0, domain.CriterionTextHash("needs macOS proof")), backlogdto.ErrAcCriterionAlreadyWaived)
	assert.False(t, loadCriteria(t, repo, id)[0].IsOwnerKept())
}

func TestReconcileAcWaivers_should_CarryOwnerKeepByText_When_ListIsRewritten(t *testing.T) {
	t.Parallel()
	existing := []domain.AcCriterion{{Index: 0, Text: "a", OwnerKeptTextHash: domain.CriterionTextHash("a")}}
	forged := domain.CriterionTextHash("b")

	merged, _, err := backlogdto.ReconcileAcWaivers(existing, []domain.AcCriterion{
		{Index: 0, Text: "b", OwnerKeptTextHash: forged},
		{Index: 1, Text: "A"},
	})
	require.NoError(t, err)
	assert.False(t, merged[0].IsOwnerKept(), "an update cannot set a keep")
	assert.True(t, merged[1].IsOwnerKept(), "the keep follows the text")
}

func TestWaiveAcCriterionWithText_should_Refuse_When_TheTextChanged(t *testing.T) {
	t.Parallel()
	repo := session.NewTestEntRepository(t)
	ctx := context.Background()
	id := newWaiverItem(t, repo)

	err := repo.WaiveAcCriterionWithText(ctx, id, 0, domain.CriterionTextHash("old words"), "why")
	require.ErrorIs(t, err, backlogdto.ErrAcCriterionTextChanged)
	require.NoError(t, repo.WaiveAcCriterionWithText(ctx, id, 0, domain.CriterionTextHash("Needs  macOS proof"), "why"))
}
