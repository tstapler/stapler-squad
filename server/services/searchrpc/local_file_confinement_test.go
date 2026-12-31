//go:build !windows

package searchrpc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/fsops"
)

// confinedService has its own home, so where the test temp dir lives does not matter.
func confinedService(t *testing.T, roots ...string) (svc *LocalFileService, home string) {
	t.Helper()
	home = filepath.Join(t.TempDir(), "home")
	require.NoError(t, os.Mkdir(home, 0o750))
	return NewLocalFileService(fsops.BrowsePolicy{Home: home, Roots: func() []string { return roots }}), home
}

func serve(svc *LocalFileService, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = path
	svc.ServeLocalFile(w, req)
	return w
}

func list(svc *LocalFileService, path string) (*httptest.ResponseRecorder, []string) {
	w := httptest.NewRecorder()
	svc.ListLocalDirectory(w, httptest.NewRequest(http.MethodGet, "/?path="+path, nil))
	var resp listDirectoryResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	names := make([]string, 0, len(resp.Entries))
	for _, e := range resp.Entries {
		names = append(names, e.Name)
	}
	return w, names
}

func TestLocalFileService_ShouldRefusePaths_When_OutsideBrowsableAreas(t *testing.T) {
	t.Parallel()
	svc, _ := confinedService(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "outside.txt")
	require.NoError(t, os.WriteFile(file, []byte("outside"), 0o600))

	assert.Equal(t, http.StatusForbidden, serve(svc, file).Code, "serve")
	w, _ := list(svc, dir)
	assert.Equal(t, http.StatusForbidden, w.Code, "list")
}

func TestLocalFileService_ShouldServeRootsAndRefuseLinksOutOfThem(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "in.txt"), []byte("in"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "out.txt"), []byte("out"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(outside, "out.txt"), filepath.Join(root, "link.txt")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0o750))
	svc, _ := confinedService(t, root)

	for name, want := range map[string]int{
		"in.txt": http.StatusOK, "link.txt": http.StatusForbidden, "pipe": http.StatusForbidden,
		"missing": http.StatusNotFound, "sub": http.StatusBadRequest,
	} {
		assert.Equal(t, want, serve(svc, filepath.Join(root, name)).Code, name)
	}
}

func TestServeLocalFile_ShouldRefuseDotDotInThePath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), nil, 0o600))
	svc, _ := confinedService(t, root)

	assert.Equal(t, http.StatusBadRequest, serve(svc, root+"/sub/../a.txt").Code)
	assert.Equal(t, http.StatusOK, serve(svc, root+"/a.txt").Code)
}

func TestListLocalDirectory_ShouldShowOnlyTheWayIn_AboveTheBrowsableAreas(t *testing.T) {
	t.Parallel()
	svc, home := confinedService(t)
	parent := filepath.Dir(home)
	require.NoError(t, os.Mkdir(filepath.Join(parent, "unrelated"), 0o750))

	w, names := list(svc, parent)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"home"}, names)
}

func TestListLocalDirectory_ShouldHideClosedEntriesUnderHome(t *testing.T) {
	t.Parallel()
	svc, home := confinedService(t)
	for _, d := range []string{"code", ".ssh", ".config"} {
		require.NoError(t, os.Mkdir(filepath.Join(home, d), 0o750))
	}

	w, names := list(svc, home)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"code"}, names)
}

func TestListLocalDirectory_ShouldRefuseDotDotInThePath(t *testing.T) {
	t.Parallel()
	svc, home := confinedService(t)
	require.NoError(t, os.Mkdir(filepath.Join(home, "code"), 0o750))

	w, _ := list(svc, home+"/code/../code")

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestServeLocalFile_ShouldSetDocumentHeadersOnHTML(t *testing.T) {
	t.Parallel()
	svc, home := confinedService(t)
	for _, name := range []string{"page.html", "noext"} {
		path := filepath.Join(home, name)
		require.NoError(t, os.WriteFile(path, []byte("<!DOCTYPE html><p>hi</p>"), 0o600))

		csp := serve(svc, path).Header().Get("Content-Security-Policy")

		assert.Truef(t, strings.HasPrefix(csp, "sandbox") && !strings.Contains(csp, "allow-same-origin"), "%s: %q", name, csp)
	}
}
