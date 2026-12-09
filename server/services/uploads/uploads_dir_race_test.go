package uploads

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A concurrent upload creates uploads between the first lookup and the Lstat;
// the re-check must then resolve the new directory rather than report it missing.
func TestUploadsDirWith_should_ResolveAgain_When_DirCreatedBetweenLookups(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	calls := 0
	eval := func(p string) (string, error) {
		calls++
		if calls == 1 {
			require.NoError(t, os.Mkdir(p, 0o755)) // the racing creator wins here
			return "", os.ErrNotExist
		}
		return filepath.EvalSymlinks(p)
	}

	rel, err := uploadsDirWith(dir, eval)

	require.NoError(t, err)
	assert.Equal(t, "uploads", rel)
	assert.Equal(t, 2, calls, "must re-resolve after the racing create")
}
