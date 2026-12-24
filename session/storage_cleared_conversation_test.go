package session

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// "Clear conversation state" must survive a restart: neither the conversation nor a
// pre-clear process may bring it back.
func TestStorage_should_KeepTheConversationCleared_When_Reloaded(t *testing.T) {
	t.Parallel()
	const conversation = "11111111-2222-3333-4444-555555555555"
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	now := time.Now()
	data := domain.InstanceData{
		Title: "cleared", Path: "/repo", Status: domain.Paused, Program: "claude", CreatedAt: now, UpdatedAt: now,
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: conversation, Metadata: map[string]string{"k": "v"}},
	}
	require.NoError(t, storage.Repo.Create(t.Context(), data))
	instances, err := storage.LoadInstances()
	require.NoError(t, err)
	require.Len(t, instances, 1)

	instances[0].ClearConversationState()
	require.NoError(t, storage.UpdateInstance(instances[0]))
	reloaded, err := storage.LoadInstances()
	require.NoError(t, err)
	require.Len(t, reloaded, 1)

	assert.Empty(t, reloaded[0].GetClaudeConversationUUID())
	uuid, at := reloaded[0].ClearedConversation()
	assert.Equal(t, conversation, uuid)
	assert.WithinDuration(t, now, at, time.Minute)
	reloaded[0].SetLiveHistoryInfo(conversation, "/p/old.jsonl", now.Add(-time.Hour))
	assert.False(t, reloaded[0].HasClaudeSession(), "a process older than the clear still reports it")
}

// An empty conversation alone proves nothing (a partial load has one too).
func TestStorage_should_KeepTheConversation_When_SavedWithoutOneAndNothingWasCleared(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	data := domain.InstanceData{
		Title: "partial", Path: "/repo", Status: domain.Paused, Program: "claude",
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: "11111111-2222-3333-4444-555555555555"},
	}
	require.NoError(t, storage.Repo.Create(t.Context(), data))
	data.ClaudeSession.ConversationUUID = ""
	require.NoError(t, storage.Repo.Update(t.Context(), data))

	id, err := storage.Repo.GetClaudeConversationUUIDBySessionUUID(t.Context(), "partial")
	require.NoError(t, err)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", id)
}

// Resuming the cleared conversation on purpose makes it an ordinary link again: a later
// write from a partial load, which carries no conversation, must not delete it.
func TestStorage_should_KeepARelinkedConversation_When_ArchivedByID(t *testing.T) {
	t.Parallel()
	const conversation = "11111111-2222-3333-4444-555555555555"
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	data := domain.InstanceData{
		Title: "relinked", UUID: "squad-relinked", Path: "/repo", Status: domain.Paused, Program: "claude",
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: conversation},
	}
	require.NoError(t, storage.Repo.Create(t.Context(), data))
	instances, err := storage.LoadInstances()
	require.NoError(t, err)
	instances[0].ClearConversationState()
	require.NoError(t, storage.UpdateInstance(instances[0]))
	instances[0].SetLiveHistoryInfo(conversation, "/p/c.jsonl", time.Now().Add(time.Second))
	require.NoError(t, storage.UpdateInstance(instances[0]))

	archived, err := storage.ArchiveInstanceDataByID("squad-relinked", time.Now())
	require.NoError(t, err)
	require.True(t, archived)

	id, err := storage.Repo.GetClaudeConversationUUIDBySessionUUID(t.Context(), "relinked")
	require.NoError(t, err)
	assert.Equal(t, conversation, id)
}
