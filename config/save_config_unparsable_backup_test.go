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

func TestSaveConfig_should_KeepOnlyNewestFiveBackups(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	dir, err := GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, ConfigFileName)

	for i := 0; i < 8; i++ {
		require.NoError(t, os.WriteFile(path, []byte(`{"half": `), 0o644))
		require.NoError(t, SaveConfig(DefaultConfig()))
	}

	backups, err := filepath.Glob(path + ".unparsable-*")
	require.NoError(t, err)
	assert.Len(t, backups, maxUnparsableBackups)
}

func TestBeginUpdate_should_NameFileAndRecovery_When_ConfigIsUnparsable(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	dir, err := GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.WriteFile(path, []byte(`{"half": `), 0o644))

	_, _, err = BeginUpdate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), path)
	assert.Contains(t, err.Error(), "move the file aside")
}

func TestBeginUpdate_should_StartFromDefaults_When_ConfigIsZeroBytes(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	dir, err := GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, ConfigFileName)
	require.NoError(t, os.WriteFile(path, nil, 0o644))

	require.NoError(t, UpdateConfig(func(c *Config) error {
		c.ApplyFeatureFlag("zero_byte_probe", true)
		return nil
	}))
	require.True(t, LoadConfig().GetFeatureFlag("zero_byte_probe"))
}
