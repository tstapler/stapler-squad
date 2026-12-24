package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
)

type aliveInspector struct {
	fixturetest.MockProcessInspector
}

func (*aliveInspector) ParentPID(int32) (int32, error)  { return 1, nil }
func (*aliveInspector) CreateTime(int32) (int64, error) { return 0, nil }
func (*aliveInspector) StartToken(int32) (string, bool) { return "7", true }

func TestTryExtractConversationUUID_should_NotAdopt_When_AnotherProcessIsRunningIt(t *testing.T) {
	t.Parallel()
	const conversation = "550e8400-e29b-41d4-a716-446655440000"
	dir, home := t.TempDir(), t.TempDir()
	writeJSONLFixture(t, home, dir, conversation, time.Now().Add(time.Hour))
	record, err := json.Marshal(claudeproc.LiveSession{PID: 42, ProcStart: "7", SessionID: conversation})
	require.NoError(t, err)
	sessions := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(sessions, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sessions, "42.json"), record, 0o600))
	inst := instance.NewWithData(fields.Data{Title: "a", Path: dir, SessionType: domain.SessionTypeDirectory}).
		WithHistoryDetectorForTest(claudeproc.NewHistoryFileDetectorWithHomeDir(&aliveInspector{}, home))

	inst.TryExtractConversationUUID()

	assert.False(t, inst.HasClaudeSession())
}
