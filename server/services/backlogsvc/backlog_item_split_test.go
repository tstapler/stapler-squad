package backlogsvc

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestSiblingCount_BudgetBoundaries(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		est  scopeEstimate
		want int
	}{
		{"below threshold", scopeEstimate{Lines: 299, Files: 3}, 1},
		{"at threshold", scopeEstimate{Lines: 300, Files: 8}, 1},
		{"one line over", scopeEstimate{Lines: 301}, 2},
		{"lines dominate", scopeEstimate{Lines: 900, Files: 2}, 3},
		{"files dominate", scopeEstimate{Lines: 10, Files: 25}, 4},
		{"capped", scopeEstimate{Lines: 100000}, maxSplitSiblings},
		{"empty", scopeEstimate{}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, siblingCount(tc.est, 300, 8))
		})
	}
}

func TestEstimateItemScope_UsesGitDiffWhenAvailable(t *testing.T) {
	t.Parallel()
	endedAt := time.Now()
	ended := &endedAt
	sessions := []backlogdto.ItemSessionSummary{{ID: "s1", Role: instance.SessionRoleWork, EndedAt: ended, BaseCommitSha: "a", LastCommitSha: "b"}}
	stats := func(_, _, _ string) ([]git.FileStat, error) {
		return []git.FileStat{{Path: "x", Additions: 100, Deletions: 20}, {Path: "y", Additions: 5}}, nil
	}
	est := estimateItemScope(&backlogdto.BacklogItemData{ID: "i"}, sessions, stats)
	assert.Equal(t, scopeEstimate{Lines: 125, Files: 2, Source: scopeSourceGitDiff}, est)
}

func TestEstimateItemScope_FallsBackToTextProxy(t *testing.T) {
	t.Parallel()
	item := &backlogdto.BacklogItemData{ID: "i", Description: strings.Repeat("x", 160)}
	failing := func(_, _, _ string) ([]git.FileStat, error) { return nil, errors.New("no repo") }
	endedAt := time.Now()
	ended := &endedAt
	withSession := []backlogdto.ItemSessionSummary{{Role: instance.SessionRoleWork, EndedAt: ended, BaseCommitSha: "a", LastCommitSha: "b"}}

	for name, sessions := range map[string][]backlogdto.ItemSessionSummary{"no sessions": nil, "git error": withSession} {
		est := estimateItemScope(item, sessions, failing)
		assert.Equal(t, scopeEstimate{Lines: 2, Source: scopeSourceTextProxy}, est, name)
	}
}

func TestPartitionACs_RoundRobinRenumbered(t *testing.T) {
	t.Parallel()
	acs := []domain.AcCriterion{{Text: "a", Status: domain.AcStatusDone}, {Text: "b"}, {Text: "c"}}
	got := partitionACs(acs, 2)
	require.Len(t, got, 2)
	assert.Equal(t, []domain.AcCriterion{{Index: 0, Text: "a", Status: domain.AcStatusPending}, {Index: 1, Text: "c", Status: domain.AcStatusPending}}, got[0])
	assert.Equal(t, []domain.AcCriterion{{Index: 0, Text: "b", Status: domain.AcStatusPending}}, got[1])

	assert.Len(t, partitionACs(nil, 3), 3)
	assert.Empty(t, partitionACs(acs[:1], 3)[2])
}

func oversizedItem(t *testing.T, storage interface {
	CreateBacklogItem(context.Context, backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error)
}, descLen int) *backlogdto.BacklogItemData {
	t.Helper()
	cap2 := 2
	budget := 1.5
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:                  "Big feature",
		Description:            strings.Repeat("d", descLen),
		AcceptanceCriteria:     `[{"index":0,"text":"ac0","status":"pending"},{"index":1,"text":"ac1","status":"pending"},{"index":2,"text":"ac2","status":"pending"}]`,
		Priority:               2,
		Status:                 string(domain.BacklogStatusIdea),
		RepoPath:               t.TempDir(),
		BaseBranch:             "release",
		Category:               "feature",
		AutoSpawnSession:       true,
		AutoCreatePR:           true,
		AutoApprovePlan:        true,
		SkipReviewGate:         true,
		SkipPlanning:           true,
		CostBudgetThresholdUsd: &budget,
		ReworkCapOverride:      &cap2,
	})
	require.NoError(t, err)
	return item
}

// 300 lines * 80 chars = 24000 chars is the at-threshold text size.
const atThresholdChars = 300 * textProxyCharsPerLine

func TestSplitOversizedItem_CreatesSiblingsWithInheritedFields(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	bus := events.NewEventBus(8)
	svc.SetEventBus(bus)
	item := oversizedItem(t, storage, atThresholdChars*2+80)
	est := textProxyScope(item)
	require.Equal(t, 602, est.Lines)

	ids, err := svc.splitOversizedItem(t.Context(), item, est, 3)
	require.NoError(t, err)
	require.Len(t, ids, 3)

	for i, id := range ids {
		sib, err := storage.GetBacklogItem(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, "Big feature [part "+string(rune('1'+i))+"/3]", sib.Title)
		assert.Equal(t, item.RepoPath, sib.RepoPath)
		assert.Equal(t, "release", sib.BaseBranch)
		assert.Equal(t, "feature", sib.Category)
		assert.Equal(t, 2, sib.Priority)
		assert.True(t, sib.AutoSpawnSession && sib.AutoCreatePR && sib.AutoApprovePlan && sib.SkipReviewGate && sib.SkipPlanning)
		require.NotNil(t, sib.CostBudgetThresholdUsd)
		assert.Equal(t, 1.5, *sib.CostBudgetThresholdUsd)
		require.NotNil(t, sib.ReworkCapOverride)
		assert.Equal(t, 2, *sib.ReworkCapOverride)
		assert.Equal(t, string(domain.BacklogStatusIdea), sib.Status)
		assert.True(t, strings.HasPrefix(sib.Description, item.Description), "full original context")
		assert.Contains(t, sib.Description, "text_proxy")
		assert.True(t, isSplitSibling(sib))
	}

	open, err := storage.FindOpenStuckStates(t.Context())
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, domain.StuckReasonOversizedScope, open[0].Reason)
	assert.Equal(t, item.ID, open[0].ItemID)
	for _, id := range ids {
		assert.Contains(t, open[0].Context, id)
	}
}

func TestSplitOversizedItem_PublishesNotificationNamingScopeSource(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	bus := events.NewEventBus(8)
	svc.SetEventBus(bus)
	ch, _ := bus.Subscribe(t.Context())

	item := oversizedItem(t, storage, atThresholdChars*2)
	_, err := svc.splitOversizedItem(t.Context(), item, scopeEstimate{Lines: 600, Source: scopeSourceGitDiff}, 2)
	require.NoError(t, err)

	select {
	case ev := <-ch:
		assert.Equal(t, events.EventNotification, ev.Type)
		assert.Equal(t, item.ID, ev.NotificationMetadata["item_id"])
		assert.Equal(t, scopeSourceGitDiff, ev.NotificationMetadata["scope_source"])
		assert.Contains(t, ev.NotificationMessage, "Big feature")
		assert.Contains(t, ev.NotificationMessage, "2 sibling items")
	case <-time.After(2 * time.Second):
		t.Fatal("expected a split notification")
	}
}

func triggerTriage(svc *BacklogService, id string) error {
	_, err := svc.TriggerTriage(context.Background(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: id}))
	return err
}

func TestTriggerTriage_SplitGate(t *testing.T) {
	t.Parallel()

	t.Run("above threshold splits before any headless session", func(t *testing.T) {
		t.Parallel()
		storage := svctest.CreateTestStorage(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil) // nil headlessPool: reaching it would fail
		item := oversizedItem(t, storage, atThresholdChars*2+80)

		require.NoError(t, triggerTriage(svc, item.ID))

		all, err := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})
		require.NoError(t, err)
		assert.Len(t, all, 4, "original + 3 siblings")
		sessions, err := storage.ListItemSessions(t.Context(), item.ID)
		require.NoError(t, err)
		assert.Empty(t, sessions)
	})

	t.Run("at threshold does not split", func(t *testing.T) {
		t.Parallel()
		storage := svctest.CreateTestStorage(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
		item := oversizedItem(t, storage, atThresholdChars-3*3) // AC text adds 9 chars
		require.Equal(t, 300, textProxyScope(item).Lines)

		err := triggerTriage(svc, item.ID)
		var ce *connect.Error
		require.ErrorAs(t, err, &ce)
		assert.Equal(t, connect.CodeUnimplemented, ce.Code(), "fell through to the headless pool check")
		all, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})
		assert.Len(t, all, 1)
	})

	t.Run("second trigger and respawn do not re-split", func(t *testing.T) {
		t.Parallel()
		storage := svctest.CreateTestStorage(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
		item := oversizedItem(t, storage, atThresholdChars*2)
		require.NoError(t, triggerTriage(svc, item.ID))
		before, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})

		err := triggerTriage(svc, item.ID)
		var ce *connect.Error
		require.ErrorAs(t, err, &ce)
		assert.Equal(t, connect.CodeFailedPrecondition, ce.Code())
		require.Error(t, svc.AutoRespawnTriage(t.Context(), item.ID))

		after, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})
		assert.Len(t, after, len(before))
	})

	t.Run("siblings are exempt from the gate", func(t *testing.T) {
		t.Parallel()
		storage := svctest.CreateTestStorage(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
		item := oversizedItem(t, storage, atThresholdChars*2)
		require.NoError(t, triggerTriage(svc, item.ID))
		all, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})

		for _, it := range all {
			if it.ID == item.ID {
				continue
			}
			err := triggerTriage(svc, it.ID)
			var ce *connect.Error
			require.ErrorAs(t, err, &ce)
			assert.Equal(t, connect.CodeUnimplemented, ce.Code(), "sibling %s must reach the headless pool check, not re-split", it.ID)
		}
		final, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})
		assert.Len(t, final, len(all))
	})
}

func TestTriageSplitBudget_ReadsLiveConfig(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	svc := NewBacklogService(nil, nil, cfg, nil, nil, nil)
	lines, files := svc.triageSplitBudget()
	assert.Equal(t, 300, lines)
	assert.Equal(t, 8, files)

	l, f := 120, 3
	svc.cfgMu.Lock()
	cfg.TriageSplitMaxLines, cfg.TriageSplitMaxFiles = &l, &f
	svc.cfgMu.Unlock()
	lines, files = svc.triageSplitBudget()
	assert.Equal(t, 120, lines, "a config change applies without rebuilding the service")
	assert.Equal(t, 3, files)
}

func TestSplitOversizedItem_FailureLeavesNoSiblingsAndNoMarker(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	t.Run("status changed under us: marker not applied", func(t *testing.T) {
		t.Parallel()
		item := oversizedItem(t, storage, atThresholdChars*2)
		stale := *item
		stale.Status = string(domain.BacklogStatusReview)
		_, err := svc.splitOversizedItem(t.Context(), &stale, scopeEstimate{Lines: 600, Source: scopeSourceTextProxy}, 2)
		require.Error(t, err)
		open, _ := storage.FindOpenStuckStates(t.Context())
		for _, o := range open {
			assert.NotEqual(t, item.ID, o.ItemID)
		}
		all, _ := storage.ListBacklogItems(t.Context(), backlogdto.BacklogItemFilter{})
		for _, it := range all {
			assert.False(t, isSplitSibling(&it) && strings.HasSuffix(it.Labels[0], item.ID), "sibling of the failed split must be rolled back")
		}
	})

	t.Run("malformed acceptance criteria", func(t *testing.T) {
		t.Parallel()
		item := oversizedItem(t, storage, atThresholdChars*2)
		bad := *item
		bad.AcceptanceCriteria = "{not json"
		_, err := svc.splitOversizedItem(t.Context(), &bad, scopeEstimate{Lines: 600}, 2)
		require.Error(t, err)
	})
}
