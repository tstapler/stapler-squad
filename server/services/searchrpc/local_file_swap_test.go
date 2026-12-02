//go:build !windows

package searchrpc

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/fsops"
)

// swapDir flips path between a real directory and a link to elsewhere until stop is set,
// the way a writer inside an allowed area could while a request is in flight.
func swapDir(t *testing.T, path, real, elsewhere string, stop *atomic.Bool, done chan<- struct{}) {
	defer close(done)
	tmpLink := path + ".lnk"
	for !stop.Load() {
		if os.Rename(path, real) != nil {
			continue
		}
		if os.Symlink(elsewhere, tmpLink) == nil {
			_ = os.Rename(tmpLink, path) // replaces nothing: path is free now
		}
		for i := 0; i < 50 && !stop.Load(); i++ {
			runtimeYield()
		}
		_ = os.Remove(path)
		_ = os.Rename(real, path)
	}
}

func runtimeYield() { _ = os.Getpid() }

// A directory inside an allowed root that is swapped for a link to somewhere secret,
// after the request was judged, must never be read through.
func TestLocalFileService_ShouldNeverReadThroughADirectorySwappedForALink(t *testing.T) {
	root, secret := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(secret, "f.txt"), []byte("SECRET"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(secret, "secret-entry"), nil, 0o600))
	dir := filepath.Join(root, "dir")
	require.NoError(t, os.Mkdir(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "f.txt"), []byte("public"), 0o600))
	svc, _ := confinedService(t, root)

	var stop atomic.Bool
	done := make(chan struct{})
	go swapDir(t, dir, dir+".real", secret, &stop, done)
	defer func() { stop.Store(true); <-done }()

	for i := 0; i < 4000; i++ {
		if w := serve(svc, dir+"/f.txt"); w.Code == http.StatusOK {
			require.NotContains(t, w.Body.String(), "SECRET", "iteration %d", i)
		}
		if w, names := list(svc, dir); w.Code == http.StatusOK {
			require.NotContains(t, strings.Join(names, ","), "secret-entry", "iteration %d", i)
		}
	}
	_ = fsops.ErrNotBrowsable // the policy under test lives in fsops
}

// A FIFO inside an allowed root is neither listed nor served, and asking never waits on it.
func TestLocalFileService_ShouldAnswerAtOnceForAFifo(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	require.NoError(t, syscall.Mkfifo(pipe, 0o600))
	svc, _ := confinedService(t, root)

	codes := make(chan [2]int, 1)
	go func() {
		listed, _ := list(svc, pipe)
		codes <- [2]int{listed.Code, serve(svc, pipe).Code}
	}()
	select {
	case got := <-codes:
		require.Equal(t, http.StatusBadRequest, got[0], "list")
		require.Equal(t, http.StatusForbidden, got[1], "serve")
	case <-time.After(3 * time.Second):
		t.Fatal("the request waited on the FIFO")
	}
}
