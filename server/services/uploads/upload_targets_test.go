package uploads

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

func uploadVia(t *testing.T, store *fakeInstanceStore, id string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	NewSessionImageUploadHandler(store, nil).HandleUpload(rr, buildUploadRequest(t, id, "a.png", pngMagic()))
	var resp sessionImageUploadResponse
	if rr.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	}
	return rr, resp.Path
}

func worktreeStore(t *testing.T, worktreeOnDisk bool) (store *fakeInstanceStore, repo, worktree, id string) {
	t.Helper()
	repo, worktree = t.TempDir(), filepath.Join(t.TempDir(), "wt")
	if worktreeOnDisk {
		require.NoError(t, os.Mkdir(worktree, 0o750))
	}
	now := time.Now()
	inst, err := instance.FromInstanceData(domain.InstanceData{
		Title: "upload-wt", Path: repo, Program: "claude", Status: domain.Paused, CreatedAt: now, UpdatedAt: now,
		Worktree: domain.GitWorktreeData{RepoPath: repo, WorktreePath: worktree, BranchName: "b"},
	})
	require.NoError(t, err)
	return &fakeInstanceStore{instances: []*instance.Instance{inst}}, repo, worktree, inst.Title
}

func TestSessionImageUpload_ShouldSaveIntoTheSessionWorktree(t *testing.T) {
	t.Parallel()
	store, repo, worktree, id := worktreeStore(t, true)

	rr, saved := uploadVia(t, store, id)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, filepath.Join(worktree, "uploads"), filepath.Dir(saved))
	assert.NoDirExists(t, filepath.Join(repo, "uploads"))
}

func TestSessionImageUpload_ShouldReportAMissingWorktree(t *testing.T) {
	t.Parallel()
	store, repo, _, id := worktreeStore(t, false)

	rr, _ := uploadVia(t, store, id)

	assert.Equal(t, http.StatusUnprocessableEntity, rr.Code)
	assert.NoDirExists(t, filepath.Join(repo, "uploads"))
}

func TestSessionImageUpload_ShouldFollowAnAbsoluteLinkInsideTheSession(t *testing.T) {
	t.Parallel()
	store, dir := fixtureStore(t)
	target := filepath.Join(dir, "shared")
	require.NoError(t, os.Mkdir(target, 0o750))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "uploads")))

	rr, saved := uploadVia(t, store, "session-123")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.FileExists(t, filepath.Join(target, filepath.Base(saved)))
}

func TestSessionImageUpload_ShouldAnswer422_When_UploadsPointsElsewhere(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]string{
		"elsewhere": t.TempDir(),
		"dangling":  filepath.Join(t.TempDir(), "missing"),
	} {
		store, dir := fixtureStore(t)
		require.NoError(t, os.Symlink(target, filepath.Join(dir, "uploads")))

		rr, _ := uploadVia(t, store, "session-123")

		assert.Equal(t, http.StatusUnprocessableEntity, rr.Code, name)
	}
}

func TestFileUpload_ShouldNotUseAPasteDirThatIsALink(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	old := filepath.Join(target, "keep")
	require.NoError(t, os.WriteFile(old, nil, 0o600))
	past := time.Now().Add(-2 * maxPasteFileAge)
	require.NoError(t, os.Chtimes(old, past, past))
	link := filepath.Join(t.TempDir(), "paste")
	require.NoError(t, os.Symlink(target, link))

	rr := postJSON(t, NewFileUploadHandler(link), fileUploadRequest{Data: "aGk=", ContentType: "text/plain"})

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	entries, err := os.ReadDir(target)
	require.NoError(t, err)
	require.Len(t, entries, 1, "nothing added or evicted")
	assert.Equal(t, "keep", entries[0].Name())
}
