//go:build !windows

package fsops

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rootedFixture is a session root with dir/f.txt, and a secret directory elsewhere.
func rootedFixture(t *testing.T) (policy BrowsePolicy, root, secret string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root, secret = filepath.Join(base, "root"), filepath.Join(base, "secret")
	for _, d := range []string{"home", "root/dir", "root/other", "secret"} {
		require.NoError(t, os.MkdirAll(filepath.Join(base, d), 0o750))
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "dir", "f.txt"), []byte("public"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(secret, "f.txt"), []byte("SECRET"), 0o600))
	return BrowsePolicy{Home: filepath.Join(base, "home"), Roots: func() []string { return []string{root} }}, root, secret
}

func TestBrowsedPathOpenFile_ShouldRefuseWhatChangedAfterTheDecision(t *testing.T) {
	t.Parallel()
	for name, swap := range map[string]func(t *testing.T, root, secret string){
		"a directory becomes a link out of the root": func(t *testing.T, root, secret string) {
			require.NoError(t, os.Rename(filepath.Join(root, "dir"), filepath.Join(root, "dir.real")))
			require.NoError(t, os.Symlink(secret, filepath.Join(root, "dir")))
		},
		"a directory becomes a link inside the root": func(t *testing.T, root, _ string) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "other", "f.txt"), []byte("other"), 0o600))
			require.NoError(t, os.Rename(filepath.Join(root, "dir"), filepath.Join(root, "dir.real")))
			require.NoError(t, os.Symlink(filepath.Join(root, "other"), filepath.Join(root, "dir")))
		},
		"the file is replaced": func(t *testing.T, root, _ string) {
			// The old file stays alive under another name while the new one is made, so the
			// two cannot share an inode (file systems reuse a freed one at once). A same-inode
			// replacement cannot be told apart by identity; that is not claimed.
			require.NoError(t, os.Link(filepath.Join(root, "dir", "f.txt"), filepath.Join(root, "dir", "f.txt.kept")))
			require.NoError(t, os.Remove(filepath.Join(root, "dir", "f.txt")))
			require.NoError(t, os.WriteFile(filepath.Join(root, "dir", "f.txt"), []byte("replaced"), 0o600))
		},
		"the file becomes a link": func(t *testing.T, root, secret string) {
			require.NoError(t, os.Remove(filepath.Join(root, "dir", "f.txt")))
			require.NoError(t, os.Symlink(filepath.Join(secret, "f.txt"), filepath.Join(root, "dir", "f.txt")))
		},
		"the root is replaced": func(t *testing.T, root, secret string) {
			require.NoError(t, os.Rename(root, root+".real"))
			require.NoError(t, os.Symlink(secret, root))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			policy, root, secret := rootedFixture(t)
			decided, err := policy.Resolve(filepath.Join(root, "dir", "f.txt"))
			require.NoError(t, err)

			swap(t, root, secret)

			f, _, err := decided.OpenFile()
			if err == nil {
				body, _ := io.ReadAll(f)
				_ = f.Close()
				t.Fatalf("opened %q after the change", body)
			}
		})
	}
}

func TestBrowsedPathOpenFile_ShouldOpenWhatWasDecided(t *testing.T) {
	t.Parallel()
	policy, root, _ := rootedFixture(t)
	decided, err := policy.Resolve(filepath.Join(root, "dir", "f.txt"))
	require.NoError(t, err)

	f, info, err := decided.OpenFile()

	require.NoError(t, err)
	defer f.Close()
	body, _ := io.ReadAll(f)
	assert.Equal(t, "public", string(body))
	assert.Equal(t, int64(6), info.Size())

	_, err = policy.Resolve(filepath.Join(root, "missing.txt"))
	require.NoError(t, err)
	missing, _ := policy.Resolve(filepath.Join(root, "missing.txt"))
	_, _, err = missing.OpenFile()
	assert.True(t, errors.Is(err, os.ErrNotExist), "%v", err)
}

func TestListedDirOpen_ShouldRefuseWhatChangedAfterTheDecision(t *testing.T) {
	t.Parallel()
	policy, root, secret := rootedFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(secret, "secret-entry"), nil, 0o600))
	listed, err := policy.Listing(filepath.Join(root, "dir"))
	require.NoError(t, err)

	require.NoError(t, os.Rename(filepath.Join(root, "dir"), filepath.Join(root, "dir.real")))
	require.NoError(t, os.Symlink(secret, filepath.Join(root, "dir")))

	f, err := listed.Open()
	if err == nil {
		_ = f.Close()
		t.Fatal("listed a directory that was swapped for a link")
	}
}

func TestListedDirOpen_ShouldRefuseALinkWhereAnAncestorWasDecided(t *testing.T) {
	t.Parallel()
	policy, root, secret := rootedFixture(t)
	parent := filepath.Dir(root) // above the allowed areas: only the way in is listed
	listed, err := policy.Listing(parent)
	require.NoError(t, err)

	require.NoError(t, os.Rename(parent, parent+".real"))
	require.NoError(t, os.Symlink(secret, parent))

	f, err := listed.Open()
	if err == nil {
		_ = f.Close()
		t.Fatal("listed a directory that was swapped for a link")
	}
}

// OpenRegularIn is the only protection against a link where a caller has no judged file (the
// ignore-file loaders): it refuses a link at the name, and a file that is not the one the name
// showed. Each guard has a case only it catches.
func TestOpenRegularIn_ShouldRefuseALinkAndAFileThatIsNotTheOneTheNameShowed(t *testing.T) {
	t.Parallel()
	t.Run("a link at the name", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "real"), []byte("x"), 0o600))
		require.NoError(t, os.Symlink("real", filepath.Join(dir, "link")))
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		defer root.Close()

		_, err = OpenRegularIn(root, "link")

		assert.ErrorIs(t, err, ErrNotRegular)
	})
	t.Run("another file by the time it is opened", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), []byte("one"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "g"), []byte("two"), 0o600))
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		defer root.Close()

		f, err := openRegularIn(root, "f", func() {
			require.NoError(t, os.Rename(filepath.Join(dir, "f"), filepath.Join(dir, "f.kept")))
			require.NoError(t, os.Rename(filepath.Join(dir, "g"), filepath.Join(dir, "f")))
		})
		if f != nil {
			_ = f.Close()
		}

		assert.ErrorIs(t, err, ErrNotRegular)
	})
}
