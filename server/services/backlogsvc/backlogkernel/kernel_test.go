package backlogkernel

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestBacklogWorkBranchSlug(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "a-b9z", Slugify("--A b9Z!"))
	assert.Equal(t, "my-repo-fix-it", BacklogWorkBranchSlug("/src/My_Repo", "Fix it"))
}

func TestPlanArtifactsPathMissing(t *testing.T) {
	t.Parallel()
	present := t.TempDir()
	absent := filepath.Join(present, "gone")
	item := func(p string) *backlogdto.BacklogItemData { return &backlogdto.BacklogItemData{PlanArtifactsPath: p} }

	assert.True(t, PlanArtifactsPathMissing(item(absent), domain.BacklogStatusInProgress))
	assert.False(t, PlanArtifactsPathMissing(item(present), domain.BacklogStatusInProgress))
	assert.False(t, PlanArtifactsPathMissing(item(""), domain.BacklogStatusInProgress))
	assert.False(t, PlanArtifactsPathMissing(item(absent), domain.BacklogStatusReview))
}

func TestResolveACSnapshot(t *testing.T) {
	t.Parallel()
	const live = `[{"index":0,"text":"live","status":"unmet"}]`
	const snap = `[{"index":0,"text":"snap","status":"unmet"}]`
	text := func(ws *backlogdto.ItemSessionSummary) string { return ResolveACSnapshot(ws, live)[0].Text }

	assert.Equal(t, "live", text(nil))
	assert.Equal(t, "live", text(&backlogdto.ItemSessionSummary{}))
	assert.Equal(t, "live", text(&backlogdto.ItemSessionSummary{AcSnapshot: "[]"}))
	assert.Equal(t, "snap", text(&backlogdto.ItemSessionSummary{AcSnapshot: snap}))
}

func TestBudgets(t *testing.T) {
	t.Parallel()
	own := 0.0
	assert.Same(t, &own, EffectiveBudgetThreshold(&own), "an item's own threshold wins, including zero")

	total, unpriced := cumulativeItemSpendUSD([]backlogdto.ItemSessionSummary{
		{EstimatedCostUsd: 1, CostPriced: true}, {EstimatedCostUsd: 2, CostPriced: true}, {},
	})
	assert.InDelta(t, 3.0, total, 1e-9)
	assert.Equal(t, 1, unpriced)
}

func TestTriageBudgets(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 3*time.Hour, TriageCallBudget)
	assert.Equal(t, TriageCallBudget+15*time.Minute, MaxTriageSessionAge)
}
