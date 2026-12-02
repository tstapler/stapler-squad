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
		"pem.md":    "keys/server.pem",
		"bak.md":    "keys/id_rsa.bak",
		"work.md":   "keys/id_rsa_work",
		"kube.md":   "keys/kubeconfig",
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
	if err := os.WriteFile(filepath.Join(home, "notes.md"), []byte("fine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "notes.md"), filepath.Join(dir, "notes.md")); err != nil {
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
