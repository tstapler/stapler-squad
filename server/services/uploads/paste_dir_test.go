//go:build !windows

package uploads

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileUpload_ShouldTightenAPasteDirItOwns(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "paste")
	require.NoError(t, os.Mkdir(dir, 0o755)) // #nosec G301 -- the loose mode is the point of the test
	require.NoError(t, os.Chmod(dir, 0o755)) // #nosec G302 -- same
	h := NewFileUploadHandler(dir)

	rr := postJSON(t, h, fileUploadRequest{Data: "aGk=", ContentType: "text/plain"})

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}

func TestOwnedByCurrentUser(t *testing.T) {
	t.Parallel()
	mine, err := os.Stat(t.TempDir())
	require.NoError(t, err)
	assert.True(t, ownedByCurrentUser(mine))
	if os.Getuid() == 0 {
		t.Skip("root owns /")
	}
	root, err := os.Stat("/")
	require.NoError(t, err)
	assert.False(t, ownedByCurrentUser(root))
}
