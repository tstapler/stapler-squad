package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The editor offers the non-hidden top-level files; the other operations must match that list.
func TestClaudeConfigManager_ShouldOnlyReadAndWriteTheFilesItLists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"settings.json", ".credentials.json", "nested/inner.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(".credentials.json", filepath.Join(dir, "alias.json")); err != nil {
		t.Fatal(err)
	}
	mgr := &ClaudeConfigManager{claudeDir: dir}

	for _, name := range []string{".credentials.json", "alias.json", "nested/inner.json", "./nested/../.credentials.json", "", "."} {
		if _, err := mgr.GetConfig(name); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("GetConfig(%q) = %v, want ErrInvalidConfig", name, err)
		}
		if err := mgr.UpdateConfig(name, `{"a":1}`); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("UpdateConfig(%q) = %v, want ErrInvalidConfig", name, err)
		}
	}
	listed, err := mgr.ListConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Name != "settings.json" {
		t.Errorf("ListConfigs() = %d entries, want only settings.json", len(listed))
	}
	if err := mgr.UpdateConfig("settings.json", `{"hooks":{}}`); err != nil {
		t.Errorf("UpdateConfig(settings.json) = %v", err)
	}
}

func TestClaudeConfigManagers_ShouldShareOneLock(t *testing.T) {
	t.Parallel()
	first, second := &ClaudeConfigManager{claudeDir: t.TempDir()}, &ClaudeConfigManager{claudeDir: t.TempDir()}
	if first.lock() != second.lock() {
		t.Error("managers built per request must serialize on one lock")
	}
}

// A link from the editor's directory may not name any file of a credential location, nor a
// file with a credential name, wherever the location sits and however deep the file is.
func TestClaudeConfigManager_ShouldRefuseLinksToCredentialFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{
		"sso.md":    ".aws/sso/cache/token.json",
		"gh.md":     ".config/gh/hosts.yml",
		"codex.md":  ".codex/auth.json",
		"gemini.md": ".gemini/oauth_creds.json",
		"gcloud.md": ".config/gcloud/legacy/deep/creds.db",
		"op.md":     ".config/op/config",
		"pass.md":   ".password-store/a/b.gpg",
		"moz.md":    ".mozilla/firefox/p/logins.json",
		"cargo.md":  ".cargo/credentials.toml",
		"m2.md":     ".m2/settings.xml",
		"pem.md":    "dotfiles/keys/server.pem",
		"bak.md":    "dotfiles/keys/id_rsa.bak",
		"work.md":   "dotfiles/keys/id_rsa_work",
		"kube.md":   "dotfiles/keys/kubeconfig",
	}
	for link, rel := range targets {
		target := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "dotfiles"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "dotfiles", "notes.md"), []byte("fine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "dotfiles", "notes.md"), filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	mgr := &ClaudeConfigManager{claudeDir: dir, home: home}

	for link := range targets {
		if _, err := mgr.GetConfig(link); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("GetConfig(%q) = %v, want ErrInvalidConfig", link, err)
		}
	}
	if _, err := mgr.GetConfig("notes.md"); err != nil {
		t.Errorf("GetConfig(notes.md) = %v, want success", err)
	}
}

// A link may lead only where saving through it may: claudeDir or a dotfiles root that
// really is inside home. Anything else readable (process files, the application's state,
// other users' files, a file of home) is refused for reads too.
func TestClaudeConfigManager_ShouldReadThroughLinksOnlyWhereItWritesThroughThem(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	home, outside := filepath.Join(base, "home"), filepath.Join(base, "elsewhere")
	dir := filepath.Join(home, ".claude")
	for _, d := range []string{dir, filepath.Join(home, ".stapler-squad"), outside, filepath.Join(home, "dotfiles")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string) string {
		if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	link := func(name, target string) {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	// A dangling link reads as "not found", not "invalid", so the process-file target must exist:
	// /proc/self/environ on Linux, a device file elsewhere (macOS has no /proc).
	processFile := "/proc/self/environ"
	if _, err := os.Stat(processFile); err != nil {
		processFile = "/dev/null"
	}
	link("env.md", processFile)
	link("passwd.md", "/etc/passwd")
	link("state.md", write(filepath.Join(home, ".stapler-squad", "config.json")))
	link("other.md", write(filepath.Join(home, "other.txt")))
	link("outside.md", write(filepath.Join(outside, "x.md")))
	link("ok.md", write(filepath.Join(home, "dotfiles", "ok.md")))
	// a dotfiles root that leads out of home is no root
	if err := os.Symlink(outside, filepath.Join(home, ".dots")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(outside, "b.md"))
	link("b.md", filepath.Join(home, ".dots", "b.md"))
	mgr := &ClaudeConfigManager{claudeDir: dir, home: home}

	for _, name := range []string{"env.md", "passwd.md", "state.md", "other.md", "outside.md", "b.md"} {
		if _, err := mgr.GetConfig(name); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("GetConfig(%q) = %v, want ErrInvalidConfig", name, err)
		}
		if err := mgr.UpdateConfig(name, "x"); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("UpdateConfig(%q) = %v, want ErrInvalidConfig", name, err)
		}
	}
	if _, err := mgr.GetConfig("ok.md"); err != nil {
		t.Errorf("GetConfig(ok.md) = %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "b.md")); string(got) != "content" {
		t.Errorf("a file outside home was written: %q", got)
	}
	listed, err := mgr.ListConfigs()
	if err != nil || len(listed) != 1 || listed[0].Name != "ok.md" {
		t.Errorf("ListConfigs() = %d entries, %v; want only ok.md", len(listed), err)
	}
}

// A credential directory kept inside a dotfiles root stays closed, whatever the name of the link to it,
// and so does a hard link to one of its files.
func TestClaudeConfigManager_ShouldRefuseCredentialFilesKeptInADotfilesRoot(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	store := filepath.Join(home, "dotfiles", "aws", "sso")
	for _, d := range []string{dir, store} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, "dotfiles", "aws"), filepath.Join(home, ".aws")); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(store, "t.md")
	if err := os.WriteFile(token, []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	single := filepath.Join(store, "single.md") // one name only: found by where it lies
	if err := os.WriteFile(single, []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(single, filepath.Join(dir, "sym.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(token, filepath.Join(dir, "hard.md")); err != nil {
		t.Skip("hard links unavailable:", err)
	}
	mgr := &ClaudeConfigManager{claudeDir: dir, home: home}

	for _, name := range []string{"sym.md", "hard.md"} {
		if _, err := mgr.GetConfig(name); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("GetConfig(%q) = %v, want ErrInvalidConfig", name, err)
		}
	}
}
