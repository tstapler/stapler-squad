package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeImports struct{ uuids []movespec.SessionUUID }

func (f fakeImports) ListOwnershipByState(context.Context, movespec.OwnershipState) ([]movespec.SessionUUID, error) {
	return f.uuids, nil
}

func newMoveHostFixture(t *testing.T) (*MoveHost, *instance.Instance, *instance.Instance) {
	t.Helper()
	live := instance.NewWithData(fields.Data{Title: "live", UUID: "uuid-live", Path: t.TempDir(), Status: domain.Paused})
	archived := instance.NewWithData(fields.Data{Title: "archived", UUID: "uuid-archived", Path: t.TempDir(), Status: domain.Stopped})
	at := time.Now()
	instance.SetStatusForTest(t, archived, domain.Stopped, &at)
	h := &MoveHost{
		svc:       &SessionService{},
		Instances: func() []*instance.Instance { return []*instance.Instance{live, archived} },
		Imports:   fakeImports{uuids: []movespec.SessionUUID{movespec.SessionUUID(archived.Snapshot().UUID), movespec.SessionUUID(live.Snapshot().UUID), "gone"}},
	}
	h.RepoRoot = h.repoRootFromSessions
	return h, live, archived
}

func TestMoveHost_should_ListOnlyUnarchivedSessionsAsLive(t *testing.T) {
	t.Parallel()
	h, live, _ := newMoveHostFixture(t)
	got, err := h.Live(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []movespec.SessionUUID{movespec.SessionUUID(live.Snapshot().UUID)}, got)
}

func TestMoveHost_should_ListImportPendingOnlyWhenRowAndArchivedBothHold(t *testing.T) {
	t.Parallel()
	h, _, archived := newMoveHostFixture(t)
	got, err := h.ImportPending(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []movespec.SessionUUID{movespec.SessionUUID(archived.Snapshot().UUID)}, got,
		"a live session with a stale import row and a row with no session must not be swept")
}

func TestMoveHost_should_FindByUUID_And_ReportExists(t *testing.T) {
	t.Parallel()
	h, live, _ := newMoveHostFixture(t)
	assert.True(t, h.Exists(movespec.SessionUUID(live.Snapshot().UUID)))
	assert.False(t, h.Exists("nope"))
	_, ok := h.Dir("nope")
	assert.False(t, ok)
	alive, err := h.Alive(context.Background(), "nope")
	require.NoError(t, err)
	assert.False(t, alive)
}

func TestMoveHost_should_DeleteIdempotently_When_SessionMissing(t *testing.T) {
	t.Parallel()
	h, _, _ := newMoveHostFixture(t)
	assert.NoError(t, h.Delete(context.Background(), "nope"))
}

func TestMoveHost_should_KnowRepo_When_ASessionWorksInIt(t *testing.T) {
	t.Parallel()
	h, _, _ := newMoveHostFixture(t)
	assert.False(t, h.RepoKnown(sessionmove.PrepareRequest{RepoOwner: "o", RepoName: "r"}))
}

func TestMoveHost_should_NeverMatchAnEmptyRepoIdentity_When_SessionsHaveNoGitHubIdentity(t *testing.T) {
	t.Parallel()
	h, _, _ := newMoveHostFixture(t) // both fixture sessions have a path and no GitHub owner or repo
	for _, req := range []sessionmove.PrepareRequest{
		{},
		{RepoOwner: "o"},
		{RepoName: "r"},
	} {
		assert.False(t, h.RepoKnown(req), "%+v", req)
	}
}

func TestMoveHost_should_MatchByOwnerAndRepo_When_ASessionWorksInIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	inst := instance.NewWithData(fields.Data{Title: "gh", UUID: "uuid-gh", Path: dir, Status: domain.Paused, GitHubOwner: "acme", GitHubRepo: "widgets"})
	h := &MoveHost{svc: &SessionService{}, Instances: func() []*instance.Instance { return []*instance.Instance{inst} }}
	h.RepoRoot = h.repoRootFromSessions

	root, ok := h.RepoRoot(sessionmove.PrepareRequest{RepoOwner: "acme", RepoName: "widgets"})
	assert.True(t, ok)
	assert.Equal(t, dir, root)
	_, ok = h.RepoRoot(sessionmove.PrepareRequest{RepoOwner: "acme", RepoName: "other"})
	assert.False(t, ok)
}

func TestMoveHost_Create_should_KeepTheBundleUUID_So_FindAndSweepsMatchTheImport(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	const movedUUID = "7f3c2a10-1111-4222-8333-944455556666"
	h := fix.svc.NewMoveHost(fakeImports{uuids: []movespec.SessionUUID{movedUUID}}, t.TempDir())

	err := h.Create(context.Background(), sessionmove.ImportedSession{
		Projection: movespec.InstanceProjection{
			SessionUUID: movedUUID, Title: "moved-in", Branch: "claudesquad/moved", ProgramKind: movespec.ProgramClaude,
		},
		WorktreePath: t.TempDir(),
	})
	require.NoError(t, err)

	inst, ok := h.Find(movedUUID)
	require.True(t, ok, "Find(moved uuid) must match the imported instance, not a freshly minted one")
	assert.Equal(t, movedUUID, inst.Snapshot().UUID)
	assert.True(t, h.Exists(movedUUID))
	assert.NotNil(t, inst.Snapshot().ArchivedAt, "an import stays archived until activation")
	alive, aerr := h.Alive(context.Background(), movedUUID)
	require.NoError(t, aerr)
	assert.False(t, alive)
	_, dirOK := h.Dir(movedUUID)
	assert.True(t, dirOK, "Dir backs PaneAlive and ref cleanup; a missing session was ErrSessionNotLive")
	pending, perr := h.ImportPending(context.Background())
	require.NoError(t, perr)
	assert.Equal(t, []movespec.SessionUUID{movedUUID}, pending)
}

func TestMoveHost_Holds_should_ReportTitleAndArchiveState(t *testing.T) {
	t.Parallel()
	h, _, _ := newMoveHostFixture(t)

	title, archived, found := h.Holds("uuid-archived")
	assert.Equal(t, "archived", title)
	assert.True(t, archived)
	assert.True(t, found)
	title, archived, found = h.Holds("uuid-live")
	assert.Equal(t, "live", title)
	assert.False(t, archived)
	assert.True(t, found)
	_, _, found = h.Holds("nope")
	assert.False(t, found)
}

func TestMoveHost_unarchiveDurably_should_PersistTheClearedArchiveMark_BeforeThePaneStarts(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	const movedUUID = "7f3c2a10-1111-4222-8333-944455556677"
	h := fix.svc.NewMoveHost(fakeImports{}, t.TempDir())
	require.NoError(t, h.Create(context.Background(), sessionmove.ImportedSession{
		Projection:   movespec.InstanceProjection{SessionUUID: movedUUID, Title: "moved-in-2", Branch: "b", ProgramKind: movespec.ProgramClaude},
		WorktreePath: t.TempDir(),
	}))
	inst, ok := h.Find(movedUUID)
	require.True(t, ok)

	require.NoError(t, h.unarchiveDurably(inst))

	assert.Nil(t, inst.Snapshot().ArchivedAt)
	rows, err := fix.storage.ListInstanceData()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Nil(t, rows[0].ArchivedAt, "the archived reaper reads rows: a started pane over an archived row is killed on the next tick")
}
