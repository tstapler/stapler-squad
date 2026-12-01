package backlogsvc

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tokens"
)

// The tests in this file, with the triage and re-review tests beside them, fail when
// a line of NewBacklogService's triage.Deps is miswired.

// The stopper is installed after construction, so the handlers must read it per call.
func TestNewBacklogService_should_StopTriageSessions_When_TheStopperIsInstalledLater(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "cancel", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "cancel-me", SessionRole: instance.SessionRoleTriage})
	require.NoError(t, err)
	stopper := &svctest.MockSessionStopper{}
	svc.SetSessionStopper(stopper)

	_, err = svc.CancelTriage(t.Context(), connect.NewRequest(&sessionv1.CancelTriageRequest{ItemId: item.ID}))

	require.NoError(t, err)
	assert.Equal(t, []string{"cancel-me"}, stopper.StoppedUUIDs, "SessionStopper")
}

// A tmux-backed re-review uses the later-installed driver starter and token store,
// and stamps the new session's base commit.
func TestNewBacklogService_should_DriveStampAndPriceReReview_When_DependenciesAreInstalledLater(t *testing.T) {
	t.Parallel()
	storage, repo := createTestStorageWithRepo(t)
	loadClaudeSessionsOnEveryQuery(storage)
	creator := &mockSessionCreator{}
	svc := NewBacklogService(storage, creator, nil, nil, nil, nil)
	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)
	itemID := setupItemInReview(t, svc, repoPath)
	// mockSessionCreator names its first instance mock-session-0.
	require.NoError(t, repo.Create(t.Context(), domain.InstanceData{
		Title: "re-review", UUID: "mock-session-0", Path: repoPath, Status: domain.Paused, Program: "claude",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: "re-review-conversation"},
	}))
	starter := &fakeAutonomousDriverStarter{}
	svc.SetAutonomousDriverStarter(starter)
	svc.SetTokenStore(oneConversationTokenStore{conversationUUID: "re-review-conversation"}, tokens.DefaultPricingTable())

	resp, err := svc.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: itemID}))

	require.NoError(t, err)
	require.Len(t, creator.calls, 1)
	assert.Len(t, starter.calls, 1, "AutonomousStarter")
	assert.False(t, creator.calls[0].oneShot, "AutonomousStarter")
	assert.Positive(t, resp.Msg.ItemSession.EstimatedCostUsd, "BuildCostLookup")
	sessions, err := storage.ListItemSessions(t.Context(), itemID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	head := svctest.RunGitTestCmd(t, repoPath, "rev-parse", "HEAD")
	assert.Equal(t, head[:40], sessions[0].BaseCommitSha, "StampBaseCommit")
}

// A PASS whose done transition fails must reach the operator.
func TestNewBacklogService_should_NotifyOperator_When_ReReviewPassCannotReachDone(t *testing.T) {
	t.Parallel()
	svc, _, bus := newTestBacklogServiceWithBus(t)
	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)
	itemID := setupItemInReview(t, svc, repoDir)
	pool := &fakeHeadlessPool{response: `{"overall":"PASS","summary":"ok","verdicts":[{"criterion_index":0,"outcome":"PASS","evidence":"verified"}],"tool_reads":["README.md"]}`}
	// The item leaves review while the call is running, so the done transition's precondition fails.
	pool.onCall = func(string) {
		_, err := svc.TransitionBacklogItemStatus(context.Background(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
			ItemId: itemID, TargetStatus: string(domain.BacklogStatusInProgress)}))
		assert.NoError(t, err)
	}
	svc.SetHeadlessPool(pool)
	svc.SetCapabilityCheck(headless.NewPassedCapabilitySelfCheckForTesting())
	subCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch, _ := bus.Subscribe(subCtx)

	_, err := svc.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: itemID}))

	require.NoError(t, err)
	assert.Contains(t, drainNotificationTitles(ch), "Status update failed after work completed", "NotifyTransitionFailed")
}
