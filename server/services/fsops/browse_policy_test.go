package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func browseFixture(t *testing.T) (base, home string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(base, "home", "u")
	for _, d := range []string{
		"home/u/code", "home/u/.ssh", "home/u/.claude", "home/u/dotfiles/aws",
		"home/u/.stapler-squad/attachments", "outside/repo", "state/attach",
	} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"home/u/escape":      filepath.Join(base, "outside"),
		"home/u/code/keys":   filepath.Join(home, ".ssh"),
		"home/u/.aws":        filepath.Join(home, "dotfiles", "aws"),
		"home/u/code/inside": filepath.Join(home, "dotfiles"),
		"home/u/code/ghost":  filepath.Join(base, "outside", "not-yet"),
	} {
		if err := os.Symlink(target, filepath.Join(base, link)); err != nil {
			t.Fatal(err)
		}
	}
	return base, home
}

func TestBrowsePolicyResolve(t *testing.T) {
	t.Parallel()
	base, home := browseFixture(t)
	policy := BrowsePolicy{
		Home:        home,
		PrivateDirs: []string{filepath.Join(base, "state")},
		Roots: func() []string {
			// The last three are ignored: they would open home or state wholesale.
			return []string{
				filepath.Join(base, "outside", "repo"), filepath.Join(base, "state", "attach"),
				filepath.Join(home, ".stapler-squad", "attachments"),
				"/", home, filepath.Join(base, "state"),
			}
		},
	}
	allowed := []string{
		home, "home/u/code", "home/u/code/missing.txt", "home/u/code/inside", "home/u/.claude/settings.json",
		"outside/repo/a.go", "state/attach/x.png", "home/u/.stapler-squad/attachments/x.png",
	}
	refused := []string{
		"/", "/etc/passwd", "home", "outside", "outside/other", "home/u/escape/repo-not", "home/u/code/../../..",
		"home/u/.ssh/id_rsa", "home/u/.SSH/id_rsa", "home/u/code/ghost", "home/u/code/keys/id_rsa", "home/u/dotfiles/aws/credentials",
		"home/u/.claude/.credentials.json", "home/u/.claude.json", "home/u/.stapler-squad/config.json",
		"state/config.json", "relative/path",
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) || p == "relative/path" {
			return p
		}
		return base + "/" + p
	}
	for _, p := range allowed {
		if _, err := policy.Resolve(abs(p)); err != nil {
			t.Errorf("Resolve(%q) = %v, want allowed", p, err)
		}
	}
	for _, p := range refused {
		if got, err := policy.Resolve(abs(p)); !errors.Is(err, ErrNotBrowsable) {
			t.Errorf("Resolve(%q) = %q, %v; want ErrNotBrowsable", p, got.Abs(), err)
		}
	}
}

func TestBrowsePolicyListing_ShouldShowOnlyTheWayIn_When_DirectoryIsAboveAllowedAreas(t *testing.T) {
	t.Parallel()
	base, home := browseFixture(t)
	policy := BrowsePolicy{Home: home}

	_, show, err := policy.Listing(base)
	if err != nil {
		t.Fatal(err)
	}
	if !show("home") || show("outside") || show("state") {
		t.Errorf("show: home=%v outside=%v state=%v, want true false false", show("home"), show("outside"), show("state"))
	}
	if _, _, err := policy.Listing(filepath.Join(base, "outside")); !errors.Is(err, ErrNotBrowsable) {
		t.Errorf("Listing(outside) = %v, want ErrNotBrowsable", err)
	}
}
