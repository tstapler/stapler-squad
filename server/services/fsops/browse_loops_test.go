package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Links that never settle are refused by every entry point instead of recursing.
func TestBrowsePolicy_ShouldRefuseLinkLoops(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	require.NoError(t, os.Symlink("nothing/../loop", filepath.Join(home, "loop")))
	require.NoError(t, os.Symlink("self", filepath.Join(home, "self")))
	require.NoError(t, os.Symlink("pong", filepath.Join(home, "ping")))
	require.NoError(t, os.Symlink("ping", filepath.Join(home, "pong")))
	policy := BrowsePolicy{Home: home}

	for _, name := range []string{"loop", "self", "ping", "loop/deeper"} {
		_, err := policy.Resolve(filepath.Join(home, name))
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "Resolve(%s) = %v", name, err)
		_, _, err = policy.Listing(filepath.Join(home, name))
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "Listing(%s) = %v", name, err)
	}
}
