//go:build !windows

package fileops

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A FIFO would block the open and git itself does not follow a linked .gitignore.
func TestGitignoreLoaders_ShouldSkipIgnoreFilesThatAreNotRegular(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	linked, piped := filepath.Join(root, "linked"), filepath.Join(root, "piped")
	require.NoError(t, os.Mkdir(linked, 0o750))
	require.NoError(t, os.Mkdir(piped, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(linked, "rules"), []byte("*.log\n"), 0o600))
	require.NoError(t, os.Symlink("rules", filepath.Join(linked, ".gitignore")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(piped, ".gitignore"), 0o600))

	assert.Empty(t, collectAllGitignorePatterns(root))
	assert.Empty(t, loadGitignorePatterns(root, linked))
	assert.Empty(t, loadGitignorePatterns(root, piped))
}
