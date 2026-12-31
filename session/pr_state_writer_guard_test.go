package session

import (
	"context"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// Invariant I1: only the PR status poller writes a PullRequestState row's state
// columns. Instance saves insert a missing row (EnsureState) and never update one,
// so a stale snapshot cannot overwrite a fresher poll.

func stateRowIs(t *testing.T, repo *EntRepository, ref domain.PRRef, state domain.PRState, terminal bool, when string) {
	t.Helper()
	row := reload(t, repo, ref)
	assert.Equal(t, string(state), row.State, "%s: state", when)
	assert.Equal(t, terminal, row.Terminal, "%s: terminal", when)
}

// staleSession adds a second persisted session whose snapshot still holds ref as
// unknown terminal=true, the shape a backfill seeds.
func staleSession(t *testing.T, storage *Storage, title, uuid string, ref domain.PRRef) *instance.Instance {
	t.Helper()
	inst := newTestInstance(title)
	inst.UUID = uuid
	inst.GitHubOwner, inst.GitHubRepo = "acme", "app"
	instance.FinishInstanceConstruction(inst)
	require.NoError(t, inst.AttachPR(ref, domain.AttachSourceBackfill, domain.PRInitial{State: domain.PRStateUnknown, Terminal: true}))
	require.NoError(t, storage.AddInstance(inst)) // create path
	return inst
}

func TestFullSave_ShouldNotOverwritePolledState_WhenAnyFullSavePath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	storage, inst := persistedPRSession(t)
	inst.PRTracker().SetPersister(storage)
	ref := fixturetest.MustPRRef(t, "", "acme", "app", 12)

	require.NoError(t, inst.AttachPR(ref, domain.AttachSourceBackfill, domain.PRInitial{State: domain.PRStateUnknown, Terminal: true}))
	stateRowIs(t, storage.Repo, ref, domain.PRStateUnknown, true, "seeded")
	// The poll core arrives in a later wave: apply its observation directly.
	res, err := storage.Repo.UpdatePullRequestState(ctx, ref, fetchObs(domain.PRSourceTick, domain.PRStateOpen, prRepoT0))
	require.NoError(t, err)
	require.True(t, res.Applied, "the poll must be applied for the rest of the test to mean anything")
	stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "polled")
	require.Equal(t, domain.PRStateUnknown, inst.Snapshot().GitHub.PRs[0].State, "the snapshot is stale on purpose")

	t.Run("update path", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, storage.UpdateInstance(inst))
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "UpdateInstance")
	})
	t.Run("save instances", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "SaveInstances")
	})
	t.Run("prPersistPending flush", func(t *testing.T) {
		t.Parallel()
		inst.SetPRPersistPendingForTest(true)
		storage.saved.reset() // an unchanged row would otherwise skip the write the flush rides on
		require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))
		require.False(t, inst.PRTracker().PersistPending(), "the flush ran")
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "pending flush")
	})
	t.Run("create path for another session with a stale snapshot", func(t *testing.T) {
		t.Parallel()
		staleSession(t, storage, "stale-create", "uuid-stale-create", ref)
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "create")
	})
	t.Run("archived session with a stale snapshot", func(t *testing.T) {
		t.Parallel()
		archived := staleSession(t, storage, "stale-archived", "uuid-stale-archived", ref)
		at := prRepoT0
		archived.SetArchivedAt(&at)
		require.NoError(t, storage.UpdateInstance(archived))
		require.NoError(t, storage.SaveInstances([]*instance.Instance{archived}))
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "archived")
	})
	t.Run("suspended session with a stale snapshot", func(t *testing.T) {
		t.Parallel()
		suspended := staleSession(t, storage, "stale-suspended", "uuid-stale-suspended", ref)
		require.True(t, suspended.Snapshot().Status.IsSuspended())
		require.NoError(t, storage.SaveInstances([]*instance.Instance{suspended}))
		stateRowIs(t, storage.Repo, ref, domain.PRStateOpen, false, "suspended")
	})
	assert.Equal(t, 1, countStates(t, storage.Repo), "every save shared the one state row")
}

// ---- caller allow-lists (U-35) ---------------------------------------------------

// ---- the artifact scan never creates a session PR (U-128) ------------------------
