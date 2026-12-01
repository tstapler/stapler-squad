package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
)

// A test binary must not export into $HOME/.config (the developer's real hook rules).
func TestExportRulesLocked_should_NotWriteUnderHome_When_RunningUnderGoTest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())

	s := &RulesStore{specs: []domain.RuleSpec{{ID: "r1"}}}
	s.exportRulesLocked()

	_, err := os.Stat(filepath.Join(home, ".config", "stapler-squad", "rules.json"))
	assert.True(t, os.IsNotExist(err), "export must not land under HOME in test mode, stat err: %v", err)
	_, err = os.Stat(filepath.Join(os.Getenv("STAPLER_SQUAD_TEST_DIR"), "rules.json"))
	require.NoError(t, err)
}
