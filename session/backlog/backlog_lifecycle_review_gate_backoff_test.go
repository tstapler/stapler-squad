package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/internal/blktest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

func newReviewItemWithoutGate(t *testing.T, storage *session.Storage, title string) string {
	t.Helper()
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:              title,
		AcceptanceCriteria: `[]`,
		Priority:           1,
		Status:             string(domain.BacklogStatusReview),
		RepoPath:           blktest.NewNonEmptyDiffGitRepo(t),
	})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: uuid.New().String(),
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	return item.ID
}

func TestRespawnReviewGatesWithoutGate_SkipsItemsInAbandonedReviewBackoff(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()

	blockedID := newReviewItemWithoutGate(t, storage, "backed off")
	_, err := storage.Repo.MarkStuck(ctx, blockedID, domain.StuckReasonAbandonedReview, domain.BacklogStatusReview, "abandoned")
	require.NoError(t, err)
	future := time.Now().Add(2 * time.Hour)
	_, err = storage.Repo.RecordRemediationAttempt(ctx, blockedID, domain.StuckReasonAbandonedReview, 1, &future)
	require.NoError(t, err)

	// The sentinel's spawn is the signal that the pass is done; the blocked
	// item's skip decision is made synchronously before any spawn goroutine starts.
	newReviewItemWithoutGate(t, storage, "sentinel not backed off")

	spawner := &blktest.MockReviewGateSpawner{}
	listener := NewBacklogLifecycleListener(storage)
	listener.SetSessionCreator(spawner)
	listener.respawnReviewGatesWithoutGate(ctx, storage.Repo)

	wait.RequireEventually(t, func() bool { return spawner.CallCount() >= 1 }, 10*time.Second, 20*time.Millisecond)
	assert.Equal(t, 1, spawner.CallCount(), "only the sentinel spawns; the item with an open abandoned_review backoff must be skipped")
}

func TestRespawnReviewGatesWithoutGate_SpawnsWhenNoStuckRow(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()

	newReviewItemWithoutGate(t, storage, "no stuck row")

	spawner := &blktest.MockReviewGateSpawner{}
	listener := NewBacklogLifecycleListener(storage)
	listener.SetSessionCreator(spawner)
	listener.respawnReviewGatesWithoutGate(ctx, storage.Repo)

	wait.RequireEventually(t, func() bool { return spawner.CallCount() == 1 }, 10*time.Second, 20*time.Millisecond)
}
