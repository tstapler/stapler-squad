package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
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

// moveGit runs the git CLI as a fixture builder and oracle.
func moveGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", args...) // test fixture builder and oracle only
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func TestMoveHost_TargetPaths_should_UseTheRepoThatOwnsTheHeldCopy_When_OtherClonesOfTheRepoExist(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	full := filepath.Join(root, "full")
	require.NoError(t, os.Mkdir(full, 0o750))
	moveGit(t, full, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(full, "a"), []byte("1"), 0o600))
	moveGit(t, full, "add", "a")
	moveGit(t, full, "commit", "-q", "-m", "one")
	shallow := filepath.Join(root, "shallow")
	moveGit(t, root, "clone", "-q", "--depth", "1", "file://"+full, shallow)
	tomb := filepath.Join(root, "tombstone")
	moveGit(t, full, "worktree", "add", "-q", "-b", "feat", tomb)

	// The shallow scratch clone is listed first, as a live laptop's first matching session was.
	scratch := instance.NewWithData(fields.Data{Title: "scratch", UUID: "uuid-scratch", Path: shallow, Status: domain.Paused, GitHubOwner: "acme", GitHubRepo: "widgets"})
	// A second full clone with more sessions would win a plain ranking; only the held copy decides.
	crowded := filepath.Join(root, "crowded")
	require.NoError(t, os.Mkdir(crowded, 0o750))
	moveGit(t, crowded, "init", "-q", "-b", "main")
	crowd := make([]*instance.Instance, 0, 3)
	for _, id := range []string{"c1", "c2", "c3"} {
		crowd = append(crowd, instance.NewWithData(fields.Data{Title: id, UUID: "uuid-" + id, Path: crowded, Status: domain.Paused, GitHubOwner: "acme", GitHubRepo: "widgets"}))
	}
	held := instance.NewWithData(fields.Data{Title: "held", UUID: "uuid-held", Path: tomb, Status: domain.Stopped, GitHubOwner: "acme", GitHubRepo: "widgets"})
	at := time.Now()
	instance.SetStatusForTest(t, held, domain.Stopped, &at)
	h := &MoveHost{svc: &SessionService{}, Instances: func() []*instance.Instance { return append([]*instance.Instance{scratch, held}, crowd...) }}
	h.RepoRoot = h.repoRootFromSessions

	got, _, err := h.TargetPaths(sessionmove.FetchRequest{SessionUUID: "uuid-held", RepoOwner: "acme", RepoName: "widgets"})
	require.NoError(t, err)
	assert.Equal(t, evalSymlinks(t, full), evalSymlinks(t, got), "a revival lands in the repository that holds the archived copy")

	other, _, err := h.TargetPaths(sessionmove.FetchRequest{SessionUUID: "uuid-new", RepoOwner: "acme", RepoName: "widgets"})
	require.NoError(t, err)
	assert.Equal(t, evalSymlinks(t, crowded), evalSymlinks(t, other), "a fresh import prefers the usable clone most sessions share over a shallow scratch clone")
}

func TestMoveHost_RepoRoot_should_PreferTheCloneMostSessionsShare_When_NoneIsShallow(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mk := func(name string) string {
		d := filepath.Join(root, name)
		require.NoError(t, os.Mkdir(d, 0o750))
		moveGit(t, d, "init", "-q", "-b", "main")
		return d
	}
	a, b := mk("a"), mk("b")
	sess := func(uuid, path string) *instance.Instance {
		return instance.NewWithData(fields.Data{Title: uuid, UUID: uuid, Path: path, Status: domain.Paused, GitHubOwner: "acme", GitHubRepo: "widgets"})
	}
	list := []*instance.Instance{sess("1", a), sess("2", b), sess("3", b)}
	h := &MoveHost{svc: &SessionService{}, Instances: func() []*instance.Instance { return list }}
	h.RepoRoot = h.repoRootFromSessions
	got, ok := h.RepoRoot(sessionmove.PrepareRequest{RepoOwner: "acme", RepoName: "widgets"})
	require.True(t, ok)
	assert.Equal(t, evalSymlinks(t, b), evalSymlinks(t, got))
}

func evalSymlinks(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	require.NoError(t, err)
	return r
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
