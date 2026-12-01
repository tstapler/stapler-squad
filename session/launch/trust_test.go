package launch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileTrustStore_CreatesEntryPreservingOtherKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	configPath := filepath.Join(home, ".claude.json")

	seed := map[string]any{
		"numStartups": 42,
		"projects": map[string]any{
			"/some/other/project": map[string]any{
				"hasTrustDialogAccepted": true,
				"lastCost":               1.23,
			},
		},
	}
	seedBytes, err := json.Marshal(seed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(configPath, seedBytes, 0o600))

	targetDir := filepath.Join(t.TempDir(), "workdir")
	require.NoError(t, os.MkdirAll(targetDir, 0o755))

	require.NoError(t, fileTrustStore{}.MarkTrusted(targetDir))

	raw, err := os.ReadFile(configPath)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))

	require.InDelta(t, 42, got["numStartups"], 0)

	projects, ok := got["projects"].(map[string]any)
	require.True(t, ok)

	other, ok := projects["/some/other/project"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, other["hasTrustDialogAccepted"])
	require.InDelta(t, 1.23, other["lastCost"], 0.0001)

	entry, ok := projects[targetDir].(map[string]any)
	require.True(t, ok, "expected an entry for %s", targetDir)
	require.Equal(t, true, entry["hasTrustDialogAccepted"])
}

func TestFileTrustStore_NoExistingConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	targetDir := t.TempDir()
	require.NoError(t, fileTrustStore{}.MarkTrusted(targetDir))

	raw, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))

	projects, ok := got["projects"].(map[string]any)
	require.True(t, ok)
	entry, ok := projects[targetDir].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, entry["hasTrustDialogAccepted"])
}

// Under config.IsIsolatedInstance() (true for every `go test` binary) the lazy default must
// be the in-memory store, so a test starting a claude session never writes ~/.claude.json.
func TestTrustStore_DefaultsToMemoryUnderTestIsolation(t *testing.T) {
	t.Parallel()
	var s State
	_, ok := s.trustStore().(*memoryTrustStore)
	require.True(t, ok, "expected trustStore() to default to *memoryTrustStore under test isolation")
}

func TestMarkWorkingDirTrusted_RecordsIntoInjectedStore(t *testing.T) {
	t.Parallel()
	store := newMemoryTrustStore()
	workDir := t.TempDir()
	var s State
	s.SetTrustStore(store)

	s.MarkWorkingDirTrusted("test-session", "claude", func() string { return workDir })

	require.True(t, store.IsTrusted(workDir))
}

// Only claude reads ~/.claude.json: an aider session must not even resolve its directory.
func TestMarkWorkingDirTrusted_NonClaudeAgentIsNoop(t *testing.T) {
	t.Parallel()
	store := newMemoryTrustStore()
	var s State
	s.SetTrustStore(store)

	s.MarkWorkingDirTrusted("test-session", "aider", func() string {
		t.Fatal("working directory must not be resolved for a non-claude program")
		return ""
	})

	require.Empty(t, store.trusted)
}
