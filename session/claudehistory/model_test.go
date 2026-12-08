package claudehistory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func assistantLine(model string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","model":%q,"content":"ok"}}`, model) + "\n"
}

func TestReload_should_SetModelFromLatestAssistantTurn_When_ConversationFileExists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	projects := filepath.Join(dir, "projects")
	writeHistoryJSONL(t, path, []string{
		historyLine("hi", "/p", "switched", 1000),
		historyLine("hi", "/p", "buried", 2000),
		historyLine("hi", "/p", "no-file", 3000),
	})
	writeConversationFixture(t, projects, "-p", "switched.jsonl",
		assistantLine("claude-old")+assistantLine("claude-new")+assistantLine("<synthetic>")+
			`{"type":"user","message":{"role":"user","content":"\"model\":\"claude-fake\""}}`+"\n")
	// The only assistant turn sits further from the end than the first tail read.
	filler := `{"type":"user","message":{"role":"user","content":"` + strings.Repeat("x", 40*1024) + `"}}` + "\n"
	buried := writeConversationFixture(t, projects, "-p", "buried.jsonl", assistantLine("claude-buried")+filler)

	sh, err := NewClaudeSessionHistory(path)
	require.NoError(t, err)
	models := func(h *ClaudeSessionHistory) map[string]string {
		got := map[string]string{}
		for _, e := range h.GetAll() {
			got[e.ID] = e.Model
		}
		return got
	}
	assert.Equal(t, map[string]string{"switched": "claude-new", "buried": "claude-buried", "no-file": ""}, models(sh))

	// A conversation that grew since the last load is read again.
	f, err := os.OpenFile(buried, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(assistantLine("claude-later"))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	require.NoError(t, sh.Reload())
	assert.Equal(t, "claude-later", models(sh)["buried"])
}
