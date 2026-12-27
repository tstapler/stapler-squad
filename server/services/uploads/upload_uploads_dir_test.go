package uploads

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uploads must be a directory of its own inside the session: not the session directory
// itself, and not anything under .git.
func TestSessionImageUpload_ShouldRefuseAnUploadsLinkToTheSessionRootOrGit(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(dir string) string{
		"the session root": func(dir string) string { return dir },
		"dot git":          func(dir string) string { return mustMkdir(t, filepath.Join(dir, ".git")) },
		"inside dot git":   func(dir string) string { return mustMkdir(t, filepath.Join(dir, ".git", "hooks")) },
	} {
		store, dir := fixtureStore(t)
		require.NoError(t, os.Symlink(prepare(dir), filepath.Join(dir, "uploads")))

		rr, _ := uploadVia(t, store, "session-123")

		assert.Equal(t, http.StatusUnprocessableEntity, rr.Code, name)
		files := 0
		require.NoError(t, filepath.WalkDir(dir, func(_ string, d os.DirEntry, _ error) error {
			if d != nil && d.Type().IsRegular() {
				files++
			}
			return nil
		}))
		assert.Zero(t, files, name)
	}
}

func mustMkdir(t *testing.T, path string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(path, 0o750))
	return path
}
