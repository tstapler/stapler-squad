//go:build !windows

package searchrpc

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/fsops"
)

func TestLocalFileService_ShouldRefusePaths_When_OutsideBrowsableAreas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(file, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewLocalFileService(fsops.BrowsePolicy{})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = file
	svc.ServeLocalFile(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("serve outside: status = %d, want 403", w.Code)
	}

	w = httptest.NewRecorder()
	svc.ListLocalDirectory(w, httptest.NewRequest(http.MethodGet, "/?path="+dir, nil))
	if w.Code != http.StatusForbidden {
		t.Errorf("list outside: status = %d, want 403", w.Code)
	}
}

func TestLocalFileService_ShouldServeRootsAndRefuseLinksOutOfThem(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	for name, content := range map[string]string{filepath.Join(root, "in.txt"): "in", filepath.Join(outside, "out.txt"): "out"} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "out.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewLocalFileService(fsops.BrowsePolicy{Home: t.TempDir(), Roots: func() []string { return []string{root} }})
	for path, want := range map[string]int{
		filepath.Join(root, "in.txt"):   http.StatusOK,
		filepath.Join(root, "link.txt"): http.StatusForbidden,
		filepath.Join(root, "pipe"):     http.StatusForbidden,
		filepath.Join(root, "missing"):  http.StatusNotFound,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = path
		svc.ServeLocalFile(w, req)
		if w.Code != want {
			t.Errorf("serve %s: status = %d, want %d", filepath.Base(path), w.Code, want)
		}
	}
}

func TestServeLocalFile_ShouldSetDocumentHeadersOnHTML(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{"page.html", "noext"} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("<!DOCTYPE html><p>hi</p>"), 0o600); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = path
		NewLocalFileService(unconfinedBrowsePolicy).ServeLocalFile(w, req)
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") {
			t.Errorf("%s: Content-Security-Policy = %q", name, csp)
		}
	}
}
