package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// browseTree is  <base>/home/u  (the home directory) plus places around it.
type browseTree struct{ base, home string }

func (b browseTree) at(rel string) string { return filepath.Join(b.base, rel) }

func newBrowseTree(t *testing.T) browseTree {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	b := browseTree{base: base, home: filepath.Join(base, "home", "u")}
	for _, d := range []string{
		"home/u/code", "home/u/.ssh", "home/u/.claude", "home/u/dotfiles/aws/sso/cache", "home/u/.config/nvim", "home/u/.config/other",
		"home/u/.dotfiles", "home/u/.stapler-squad/attachments", "home/u/Library", "outside/repo", "outside/layout/proj", "state/attach",
	} {
		require.NoError(t, os.MkdirAll(b.at(d), 0o750))
	}
	for _, f := range []string{
		"home/u/.ssh/id_rsa", "home/u/.claude/settings.json", "home/u/.bash_history", "home/u/code/.env",
		"home/u/code/app.env", "home/u/.config/other/x", "home/u/.dotfiles/rc", "home/u/.config/nvim/init.lua",
		"home/u/code/ok.txt", "home/u/Library/x", "home/u/.stapler-squad/config.json", "state/config.json",
		"outside/repo/a.go", "outside/layout/proj/p.go", "outside/secret.txt", "home/u/dotfiles/aws/sso/cache/token.json",
	} {
		require.NoError(t, os.WriteFile(b.at(f), []byte("x"), 0o600))
	}
	links := map[string]string{
		"home/u/code/escape": b.at("outside"), // not directly under home, so no layout link
		"home/u/code/keys":   b.at("home/u/.ssh"),
		"home/u/.aws":        b.at("home/u/dotfiles/aws"),
		"home/u/code/inside": b.at("home/u/dotfiles"),
		"home/u/code/ghost":  b.at("outside/not-yet"),
		"home/u/code/idrsa":  b.at("home/u/.ssh/id_rsa"),
		"home/u/layout":      b.at("outside/layout"), // like ~/code kept on another disk
	}
	for link, target := range links {
		require.NoError(t, os.Symlink(target, b.at(link)))
	}
	require.NoError(t, os.Link(b.at("home/u/.ssh/id_rsa"), b.at("home/u/code/hard-copy")))
	require.NoError(t, os.Link(b.at("home/u/dotfiles/aws/sso/cache/token.json"), b.at("home/u/code/token-copy")))
	return b
}

func (b browseTree) policy() BrowsePolicy {
	return BrowsePolicy{
		Home:        b.home,
		PrivateDirs: []string{b.at("state")},
		Roots: func() []string {
			return []string{
				b.at("outside/repo"), b.at("state/attach"), b.at("home/u/.stapler-squad/attachments"),
				"/", "/etc", "/tmp", b.home, b.at("state"), b.at("home/u/.ssh"), b.at("home/u/.config/other"),
			}
		},
	}
}

func TestBrowsePolicyResolve_Allowed(t *testing.T) {
	t.Parallel()
	b := newBrowseTree(t)
	for _, rel := range []string{
		"home/u", "home/u/code", "home/u/code/missing.txt", "home/u/code/ok.txt", "home/u/code/inside", "home/u/.dotfiles/rc",
		"outside/repo/a.go", "state/attach/x.png", "home/u/.stapler-squad/attachments/x.png",
		"home/u/layout/proj/p.go", "home/u/.config/other/x", // a root of its own, so a session there is browsable
	} {
		_, err := b.policy().Resolve(b.at(rel))
		assert.NoErrorf(t, err, "%s", rel)
	}
}

func TestBrowsePolicyResolve_Refused(t *testing.T) {
	t.Parallel()
	b := newBrowseTree(t)
	for _, rel := range []string{
		"home", "outside", "outside/secret.txt", "outside/other", "home/u/code/escape/secret.txt", "home/u/code/../../..",
		"home/u/.ssh/id_rsa", "home/u/.SSH/id_rsa", "home/u/code/keys/id_rsa", "home/u/dotfiles/aws/credentials", "home/u/.aws",
		"home/u/code/idrsa", "home/u/code/hard-copy", "home/u/code/ghost", "home/u/code/.env", "home/u/code/app.env",
		"home/u/.claude/settings.json", "home/u/.bash_history", "home/u/.config/x", "home/u/Library/x", "home/u/.config/nvim/init.lua",
		"home/u/code/token-copy", // a hard link to a file deep in a credential directory
		"home/u/.stapler-squad/config.json", "state/config.json", "relative/path",
	} {
		got, err := b.policy().Resolve(b.at(rel))
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s = %q, %v", rel, got.Abs(), err)
	}
	for _, abs := range []string{"/", "/etc/hostname", "/tmp", "/proc/self/environ"} {
		_, err := b.policy().Resolve(abs)
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s: %v", abs, err)
	}
}

// A root never widens what is closed: system directories and credential locations stay shut.
func TestBrowsePolicy_ShouldIgnoreRootsThatAreSystemDirsOrCredentialLocations(t *testing.T) {
	t.Parallel()
	b := newBrowseTree(t)
	policy := BrowsePolicy{Home: b.home, Roots: func() []string {
		return []string{"/", "/etc", "/proc", "/dev", "/tmp", b.at("home/u/.ssh"), b.at("home/u/.claude")}
	}}
	for _, p := range []string{"/etc/hostname", "/proc/self/environ", "/dev/null", b.at("home/u/.ssh/id_rsa"), b.at("home/u/.claude/settings.json")} {
		_, err := policy.Resolve(p)
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s: %v", p, err)
	}
}

func TestBrowsePolicyListing_ShouldShowOnlyTheWayIn_When_DirectoryIsAboveAllowedAreas(t *testing.T) {
	t.Parallel()
	b := newBrowseTree(t)
	listed, err := b.policy().Listing(b.base)
	require.NoError(t, err)
	show := listed.Show
	assert.True(t, show("home"))
	assert.True(t, show("outside"), "outside/repo is a root")
	assert.True(t, show("state"), "state/attach is a root")
	assert.False(t, show("missing"))

	listed, err = b.policy().Listing(b.at("outside"))
	require.NoError(t, err)
	show = listed.Show
	assert.True(t, show("repo"))
	assert.True(t, show("layout"), "home/u/layout leads there")
	assert.False(t, show("secret.txt"))

	_, err = b.policy().Listing(b.at("outside/layout") + "/..") // ".." is never accepted
	assert.True(t, errors.Is(err, ErrNotBrowsable))
	listed, err = b.policy().Listing(b.at("state"))
	require.NoError(t, err)
	assert.True(t, listed.Show("attach"))
	assert.False(t, listed.Show("config.json"), "private state is not on the way to anything")
}

func TestBrowsePolicyListing_ShouldHideClosedEntriesDirectlyUnderHome(t *testing.T) {
	t.Parallel()
	b := newBrowseTree(t)
	listed, err := b.policy().Listing(b.home)
	require.NoError(t, err)
	assert.Equal(t, b.home, listed.Dir)
	for name, want := range map[string]bool{
		"code": true, "dotfiles": true, ".dotfiles": true, ".vim": true, ".config": false, ".ssh": false, ".claude": false,
		".bash_history": false, "Library": false, ".stapler-squad": false, "\u200b.ssh": false, ".SSH ": false,
	} {
		assert.Equalf(t, want, listed.Show(name), "show(%q)", name)
	}
	listed, err = b.policy().Listing(b.at("home/u/code"))
	require.NoError(t, err)
	assert.True(t, listed.Show(".config"), "only home itself closes dot entries")
	assert.False(t, listed.Show(".env"), "secret names are hidden everywhere, as they are refused everywhere")
}
