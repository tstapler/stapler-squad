package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(n int) *int { return &n }

func TestTriageSplit_DefaultsAndAccessors(t *testing.T) {
	t.Parallel()
	var nilCfg *Config
	assert.Equal(t, 300, nilCfg.TriageSplitMaxLinesOrDefault())
	assert.Equal(t, 8, nilCfg.TriageSplitMaxFilesOrDefault())

	c := &Config{TriageSplitMaxLines: intPtr(150), TriageSplitMaxFiles: intPtr(4)}
	assert.Equal(t, 150, c.TriageSplitMaxLinesOrDefault())
	assert.Equal(t, 4, c.TriageSplitMaxFilesOrDefault())
}

func TestValidateTriageSplit_RejectsZeroAndNegative(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]*Config{
		"zero lines":     {TriageSplitMaxLines: intPtr(0)},
		"negative lines": {TriageSplitMaxLines: intPtr(-1)},
		"zero files":     {TriageSplitMaxFiles: intPtr(0)},
		"negative files": {TriageSplitMaxFiles: intPtr(-5)},
	} {
		assert.Error(t, c.ValidateTriageSplit(), name)
	}
	assert.NoError(t, (&Config{}).ValidateTriageSplit())
	assert.NoError(t, (&Config{TriageSplitMaxLines: intPtr(1), TriageSplitMaxFiles: intPtr(1)}).ValidateTriageSplit())
}

func TestLoadConfigFromPath_ResetsInvalidTriageSplit(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"triage_split_max_lines":0,"triage_split_max_files":12}`), 0o600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, DefaultTriageSplitMaxLines, cfg.TriageSplitMaxLinesOrDefault())
	assert.Nil(t, cfg.TriageSplitMaxLines)
	require.NotNil(t, cfg.TriageSplitMaxFiles)
	assert.Equal(t, 12, cfg.TriageSplitMaxFilesOrDefault(), "only the invalid field is reset")
}
