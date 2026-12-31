package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBacklogAutoMergeHold_should_NotFailOpen_When_ConfigIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)
	path := filepath.Join(dir, ConfigFileName)
	write := func(body string) { require.NoError(t, os.WriteFile(path, []byte(body), 0o600)) }
	flag := func(on string) string {
		return `{"feature_flags":{"` + BacklogAutoMergeHoldFeatureFlag + `":` + on + `}}`
	}

	write("{broken")
	assert.True(t, BacklogAutoMergeHold(), "never read means held")
	for _, on := range []bool{false, true} {
		write(flag(map[bool]string{true: "true", false: "false"}[on]))
		assert.Equal(t, on, BacklogAutoMergeHold())
		write("{broken")
		assert.Equal(t, on, BacklogAutoMergeHold(), "the last value stands")
	}
	require.NoError(t, os.Remove(path))
	assert.False(t, BacklogAutoMergeHold(), "no file means off")
}
