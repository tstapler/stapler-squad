package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestStore_should_KeepQueueAndHoldSessions_When_ReopenedAfterRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sessions.db")
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	open := func() *EntRepository {
		repo, err := NewEntRepository(WithDatabasePath(path))
		require.NoError(t, err)
		return repo
	}

	repo := open()
	seeds := []struct{ session, key string }{{"cut", "a"}, {"cut", "b"}, {"idle", "c"}}
	ids := make([]uuid.UUID, 0, len(seeds))
	for _, m := range seeds {
		d, _, err := repo.EnqueueMessage(ctx, domain.EnqueueMessageInput{
			SessionUUID: m.session, ClientKey: m.key, Text: m.key, Mode: domain.ComposerModeQueue,
			Attachments: []string{"/u/" + m.key}, ConversationID: "conv",
		}, now)
		require.NoError(t, err)
		ids = append(ids, uuid.MustParse(d.ID))
	}
	ok, err := repo.ClaimQueuedMessage(ctx, ids[0], 1, now)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, repo.Close())

	repo = open()
	t.Cleanup(func() { _ = repo.Close() })
	n, err := repo.RecoverDeliveringMessages(ctx, now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	cut, err := repo.GetQueuedMessage(ctx, ids[0])
	require.NoError(t, err)
	assert.Equal(t, domain.QueuedMessageUnconfirmed, cut.State)
	assert.Equal(t, []string{"/u/a"}, cut.Attachments)
	assert.Equal(t, "conv", cut.ConversationID)
	reason, held, err := repo.GetComposerHold(ctx, "cut")
	require.NoError(t, err)
	assert.True(t, held)
	assert.Equal(t, domain.ComposerHoldUnconfirmed, reason)
	_, held, err = repo.GetComposerHold(ctx, "idle")
	require.NoError(t, err)
	assert.False(t, held, "queued messages resume by themselves")
	ok, err = repo.ClaimQueuedMessage(ctx, ids[2], 1, now)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = repo.ClaimQueuedMessage(ctx, ids[1], 1, now)
	require.NoError(t, err)
	assert.False(t, ok, "the session whose delivery was cut off waits for a resume")
}
