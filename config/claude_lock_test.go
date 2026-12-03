package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingLocker struct{ calls []string }

func (l *recordingLocker) Lock()    { l.calls = append(l.calls, "Lock") }
func (l *recordingLocker) Unlock()  { l.calls = append(l.calls, "Unlock") }
func (l *recordingLocker) RLock()   { l.calls = append(l.calls, "RLock") }
func (l *recordingLocker) RUnlock() { l.calls = append(l.calls, "RUnlock") }

func TestClaudeConfigManager_ShouldHoldTheLockInEveryFileOperation(t *testing.T) {
	t.Parallel()
	read := []string{"RLock", "RUnlock"}
	for name, c := range map[string]struct {
		run  func(*ClaudeConfigManager) error
		want []string
	}{
		"get":    {func(m *ClaudeConfigManager) error { _, err := m.GetConfig("a.md"); return err }, read},
		"list":   {func(m *ClaudeConfigManager) error { _, err := m.ListConfigs(); return err }, read},
		"update": {func(m *ClaudeConfigManager) error { return m.UpdateConfig("a.md", "x") }, []string{"Lock", "Unlock"}},
	} {
		f := newEditorFixture(t)
		writeFile(t, f.claude+"/a.md", "a")
		locker := &recordingLocker{}
		f.mgr.locker = locker

		require.NoError(t, c.run(f.mgr), name)

		assert.Equal(t, c.want, locker.calls, name)
	}
}
