package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

// The generate-on-first-use helpers must not wait on the update lock their caller holds.
func TestBeginUpdate_should_NotHang_When_FirstUseKeyAndHostIDAreCreatedUnderTheLock(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())

	type result struct {
		key    []byte
		hostID string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		txn, cfg, err := BeginUpdate()
		if err != nil {
			done <- result{err: err}
			return
		}
		defer txn.Close()
		key, err := cfg.GetOrCreateEncryptionKey()
		if err != nil {
			done <- result{err: err}
			return
		}
		id, err := cfg.GetOrCreateClaimantHostID()
		if err != nil {
			done <- result{err: err}
			return
		}
		done <- result{key: key, hostID: id, err: txn.Commit()}
	}()

	var res result
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("GetOrCreate* under BeginUpdate deadlocked on the update lock")
	}
	require.NoError(t, res.err)

	reloaded := LoadConfig()
	got, err := reloaded.GetOrCreateEncryptionKey()
	require.NoError(t, err)
	assert.Equal(t, res.key, got, "Commit must have persisted the key generated under the lock")
	assert.Equal(t, res.hostID, reloaded.ClaimantHostID)
}
