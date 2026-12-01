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
