package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveConfig_should_KeepBackup_When_ExistingFileDoesNotParse(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	dir, err := GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, ConfigFileName)
	corrupt := []byte(`{"half": `)
	require.NoError(t, os.WriteFile(path, corrupt, 0o644))

	require.NoError(t, SaveConfig(DefaultConfig()))

	backups, err := filepath.Glob(path + ".unparsable-*")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	got, err := os.ReadFile(backups[0])
	require.NoError(t, err)
	assert.Equal(t, corrupt, got)
}

func TestBeginUpdate_should_RefuseAndReleaseLock_When_ConfigDoesNotParse(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	dir, err := GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.WriteFile(path, []byte(`{"half": `), 0o644))

	_, _, err = BeginUpdate()
	require.Error(t, err)

	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0o644))
	txn, _, err := BeginUpdate()
	require.NoError(t, err, "a refused BeginUpdate must not leave the per-path lock held")
	txn.Close()
}
