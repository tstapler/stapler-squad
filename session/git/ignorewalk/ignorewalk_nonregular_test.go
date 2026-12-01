//go:build !windows

package ignorewalk

import (
	"path/filepath"
	"syscall"
	"testing"

	"os"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A FIFO would block the open and git itself does not follow a linked .gitignore.
func TestReadPatterns_ShouldSkipIgnoreFilesThatAreNotRegular(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "linked/rules", "*.log\n")
	require.NoError(t, os.Symlink("rules", filepath.Join(root, "linked", ".gitignore")))
	write(t, root, "piped/keep", "")
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "piped", ".gitignore"), 0o600))

	patterns, err := ReadPatterns(osfs.New(root))

	require.NoError(t, err)
	assert.Empty(t, patterns)
}
