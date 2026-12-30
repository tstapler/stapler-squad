package backlogsvc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Each subtest fails when its line of NewBacklogService's steer.Deps is removed.
// ScopeOn and RuleLProbe are pinned by the PR-hold and PR-count wire tests.
func TestNewBacklogService_should_WireEveryDeliveryHandlersDependency(t *testing.T) {
	t.Parallel()

	t.Run("Storage", func(t *testing.T) {
		t.Parallel()
		_, err := newBacklogService(t).GetBacklogItemShipStatus(t.Context(),
			connect.NewRequest(&sessionv1.GetBacklogItemShipStatusRequest{ItemId: "missing"}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		_, err = newBacklogServiceNilStorage().GetBacklogItemShipStatus(t.Context(),
			connect.NewRequest(&sessionv1.GetBacklogItemShipStatusRequest{ItemId: "x"}))
		assert.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	})

	// The bus is installed after construction, and Shutdown must end the subscription.
	t.Run("EventBus and ShutdownCtx", func(t *testing.T) {
		t.Parallel()
		svc, _, bus := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
		svc.StartVerdictSteering()
		require.Equal(t, 1, bus.SubscriberCount())
		svc.Shutdown()
		require.Eventually(t, func() bool { return bus.SubscriberCount() == 0 }, 3*time.Second, 5*time.Millisecond)
	})

	t.Run("AutoReopenAfterFailedReview", func(t *testing.T) {
		t.Parallel()
		svc := NewBacklogService(svctest.CreateTestStorage(t), &mockSessionCreator{}, nil, nil, nil, nil)
		repoPath := t.TempDir()
		svctest.InitGitRepoWithCommit(t, repoPath)
		item, err := svc.storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
			Title: "waived", RepoPath: repoPath, Status: string(domain.BacklogStatusReview)})
		require.NoError(t, err)

		svc.ResumeAfterOwnerWaiver(t.Context(), item.ID)

		requireItemStatus(t, svc.storage, item.ID, string(domain.BacklogStatusInProgress))
	})

	t.Run("ResolveLatestWorkCommit", func(t *testing.T) {
		t.Parallel()
		repoPath := t.TempDir()
		svctest.InitGitRepoWithCommit(t, repoPath)
		storage, repo := createTestStorageWithRepo(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
		item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
			Title: "tip", RepoPath: repoPath, Status: string(domain.BacklogStatusDone)})
		require.NoError(t, err)
		sha := svctest.RunGitTestCmd(t, repoPath, "rev-parse", "HEAD")
		attachWorkSessionWithCommit(t, storage, repo, item.ID, "tip-work", repoPath, repoPath, "main", sha[:40])
		svctest.RunGitTestCmd(t, repoPath, "commit", "--allow-empty", "-m", "newer tip")

		resp, err := svc.GetBacklogItemShipStatus(t.Context(),
			connect.NewRequest(&sessionv1.GetBacklogItemShipStatusRequest{ItemId: item.ID}))

		require.NoError(t, err)
		assert.Equal(t, "newer tip", resp.Msg.Status.LastCommitMessage, "the live tip, not the stored SHA")
	})

	t.Run("NotifyRespawnBlockedByActiveSession", func(t *testing.T) {
		t.Parallel()
		svc := newBacklogService(t)
		itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

		// No steerer wired, so the steer degrades to the core's notify-only path.
		svc.SteerActiveSessionForPRFix(t.Context(), itemID, "blocked", domain.BacklogStatusPRPending,
			&backlogdto.ItemSessionSummary{SessionUUID: activeSessionUUIDPrimary, Role: instance.SessionRoleWork}, ciOnlyFixContext)

		assert.True(t, openStuckReasons(t, svc)[domain.StuckReasonRespawnBlockedActive])
	})

	t.Run("ResolveRespawnBlockedActiveLogged", func(t *testing.T) {
		t.Parallel()
		svc, _, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
		itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
		_, err := svc.storage.MarkStuck(t.Context(), itemID, domain.StuckReasonRespawnBlockedActive,
			domain.BacklogStatusPRPending, "earlier tick")
		require.NoError(t, err)

		require.NoError(t, svc.AutoReopenForPRFix(t.Context(), itemID, ciOnlyFixContext))

		assert.Empty(t, openStuckReasons(t, svc))
	})
}

// The failed-review router must park an item whose reviewer flagged a criterion for the owner.
func TestAutoReopenAfterFailedReview_should_EscalateToOwner_When_VerdictFlagsACriterion(t *testing.T) {
	t.Parallel()
	svc, storage, _ := newTestBacklogServiceWithBus(t)
	ctx := context.Background()
	criteria, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "c", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "flagged", Status: string(domain.BacklogStatusReview), AcceptanceCriteria: criteria})
	require.NoError(t, err)
	is, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "flagging-review", SessionRole: instance.SessionRoleReview})
	require.NoError(t, err)
	perCriterion, err := json.Marshal([]domain.CriterionVerdict{
		{CriterionIndex: 0, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassUnattainable}})
	require.NoError(t, err)
	require.NoError(t, storage.SaveReviewVerdict(ctx, is.ID, backlogdto.ReviewVerdictData{
		ItemSessionID: is.ID, OverallOutcome: domain.ReviewOutcomeFail, PerCriterion: string(perCriterion)}))
	var announced []string
	storage.SetGuidanceCreatedHook(func(_ context.Context, d *domain.GuidanceRequestData) { announced = append(announced, d.ID) })

	require.NoError(t, svc.AutoReopenAfterFailedReview(ctx, item.ID))

	requireItemStatus(t, storage, item.ID, string(domain.BacklogStatusReview))
	rows, _, _, err := storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{rows[0].ID}, announced, "the owner is told about the escalation once")
}

// Fails when the SessionQuietPastStale line of steer.Deps is removed: a second
// prompt for a quiet session would be held.
func TestNewBacklogService_should_WireSessionQuietPastStale(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	first, _ := promptTick(t, storage, itemID, time.Hour)
	second, _ := promptTick(t, storage, itemID, time.Hour)
	assert.Equal(t, []int{1, 1}, []int{first, second})
}
