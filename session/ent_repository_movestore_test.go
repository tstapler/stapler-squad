package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent/session"
	"github.com/tstapler/stapler-squad/session/movestore"
)

// CommitFence archives the hub row through Ports.ArchiveSessionTx; a nil port fails
// only at the first fence, so every constructor path must wire it (test D20).
func TestEntRepository_should_WireMoveStoreArchivePort_When_ConstructedByAnyPath(t *testing.T) {
	t.Parallel()
	seeded := NewTestEntRepository(t)
	fromClient := NewEntRepositoryFromClient(seeded.Client)
	opened, err := NewEntRepository(WithDatabasePath(filepath.Join(t.TempDir(), "sessions.db")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })

	at := time.Date(2026, 12, 10, 10, 1, 0, 0, time.UTC)
	for name, repo := range map[string]*EntRepository{"seeded": seeded, "from-client": fromClient, "opened": opened} {
		ctx := context.Background()
		uuid := "7f3c2a10-1111-4222-8333-94445555" + map[string]string{"seeded": "0001", "from-client": "0002", "opened": "0003"}[name]
		moveID := movespec.MoveID(map[string]string{"seeded": "01JEXAMPLEMOVE0000000000A1", "from-client": "01JEXAMPLEMOVE0000000000A2", "opened": "01JEXAMPLEMOVE0000000000A3"}[name])
		require.NoError(t, repo.Create(ctx, domain.InstanceData{Title: "mv-" + name, UUID: uuid, Path: "/p", Program: "claude"}), name)
		require.NoError(t, repo.PutOwnership(ctx, movespec.OwnershipRecord{SessionUUID: movespec.SessionUUID(uuid), OwnerHostID: "host_src", Epoch: 1, State: movespec.OwnershipOwned, UpdatedAt: at}), name)
		require.NoError(t, repo.CreateMove(ctx, movespec.MoveRecord{ID: moveID, SessionUUID: movespec.SessionUUID(uuid), Role: movespec.RoleSource, PeerHostID: "host_tgt", Phase: string(movespec.PhaseImported), IntentAt: at}), name)

		_, err := repo.CommitFence(ctx, movestore.FenceInput{MoveID: moveID, SessionUUID: movespec.SessionUUID(uuid), NewEpoch: 2, TargetHostID: "host_tgt", At: at})

		require.NoError(t, err, name)
		row, err := repo.Client.Session.Query().Where(session.UUID(uuid)).Only(ctx)
		require.NoError(t, err, name)
		require.NotNil(t, row.ArchivedAt, "%s: CommitFence must archive the hub row through the wired port", name)
		assert.True(t, row.ArchivedAt.Equal(at), name)
	}
}
