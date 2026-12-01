//go:build !windows

package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func refused(t *testing.T, policy BrowsePolicy, path string) {
	t.Helper()
	got, err := policy.Resolve(path)
	assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s = %q, %v", path, got.Abs(), err)
}

func allowed(t *testing.T, policy BrowsePolicy, path string) {
	t.Helper()
	_, err := policy.Resolve(path)
	assert.NoErrorf(t, err, "%s", path)
}

// Where the link under home leads decides, not the link's own name.
func TestBrowsePolicy_ShouldAcceptLayoutLinksOnlyToOwnDirsOutsideOtherHomesAndSystemDirs(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	for _, d := range []string{"home", "users/other/project", "disk/code", "foreign/code"} {
		require.NoError(t, os.MkdirAll(filepath.Join(base, d), 0o750))
	}
	links := map[string]string{
		"friend": filepath.Join(base, "users", "other", "project"),
		"logs":   "/var/log",
		"varlib": "/var/lib",
		"code":   filepath.Join(base, "disk", "code"),
		"theirs": filepath.Join(base, "foreign", "code"),
	}
	for name, target := range links {
		if _, statErr := os.Stat(target); statErr != nil {
			delete(links, name) // not on this system
			continue
		}
		require.NoError(t, os.Symlink(target, filepath.Join(home, name)))
	}
	policy := BrowsePolicy{
		Home:      home,
		userTrees: []string{filepath.Join(base, "users")},
		owned: func(fi os.FileInfo) bool {
			// everything here is ours except what sits in "foreign"
			foreign, _ := os.Stat(filepath.Join(base, "foreign", "code"))
			return !os.SameFile(fi, foreign)
		},
	}

	allowed(t, policy, filepath.Join(home, "code", "main.go"))
	refused(t, policy, filepath.Join(home, "friend", "secret.txt"))
	refused(t, policy, filepath.Join(home, "theirs", "x.go"))
	for _, name := range []string{"logs", "varlib"} {
		if _, ok := links[name]; ok {
			refused(t, policy, filepath.Join(home, name, "x"))
			refused(t, policy, filepath.Join(links[name], "x"))
		}
	}
}

// A session in a system directory is not browsable, whatever its name.
func TestBrowsePolicy_ShouldRefuseSystemSubtreesAsRoots(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, dir := range []string{"/var/log", "/var/lib", "/var/spool", "/Volumes"} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{dir} }}
		refused(t, policy, filepath.Join(dir, "anything"))
	}
}

func TestBrowsePolicy_ShouldRefuseSecretNamesWhateverTheSpelling(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := t.TempDir()
	policy := BrowsePolicy{Home: filepath.Join(home), Roots: func() []string { return []string{root} }}
	for _, name := range []string{
		".env", ".env.local", "prod.env", ".ENV", ".env ", ".env.", ".env::$DATA", ".e\u200bnv", ".env.local.",
		".npmrc", ".pypirc", ".netrc", ".git-credentials", ".envrc", "credentials", "CREDENTIALS", "Credentials.", "id_ed25519",
	} {
		refused(t, policy, filepath.Join(root, name))
	}
	allowed(t, policy, filepath.Join(root, "environment.go"))
	allowed(t, policy, filepath.Join(root, "credentials", "store.go")) // only a file of that name is secret
}

// A hard link to a file deep inside a credential directory is still that file.
func TestBrowsePolicy_ShouldFindHardLinksDeepInCredentialDirs(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	deep := filepath.Join(home, ".aws", "sso", "cache")
	require.NoError(t, os.MkdirAll(deep, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(deep, "token.json"), []byte("t"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(home, "code"), 0o750))
	require.NoError(t, os.Link(filepath.Join(deep, "token.json"), filepath.Join(home, "code", "copy.json")))

	refused(t, BrowsePolicy{Home: home}, filepath.Join(home, "code", "copy.json"))
}

// What is learned about home is reused briefly, and dropped when home changes.
func TestBrowsePolicy_ShouldNoticeANewLayoutLinkAtOnce(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, disk := filepath.Join(base, "home"), filepath.Join(base, "disk")
	require.NoError(t, os.MkdirAll(home, 0o750))
	require.NoError(t, os.MkdirAll(disk, 0o750))
	policy := BrowsePolicy{Home: home}
	past := time.Now().Add(-time.Hour) // so the link's creation is a visible change whatever the clock's grain
	require.NoError(t, os.Chtimes(home, past, past))
	refused(t, policy, filepath.Join(disk, "f.txt")) // the first request fills the cache

	require.NoError(t, os.Symlink(disk, filepath.Join(home, "code")))

	allowed(t, policy, filepath.Join(disk, "f.txt"))
}
