package retrypolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSource struct {
	history, initial string
	attempt          int
}

func (f fakeSource) Title() string           { return "t" }
func (f fakeSource) HistoryFilePath() string { return f.history }
func (f fakeSource) InitialPrompt() string   { return f.initial }
func (f fakeSource) RetryAttempt() int       { return f.attempt }

func TestBuildRetryContinuationPrompt_should_UseSourceValues_When_NoHistory(t *testing.T) {
	t.Parallel()
	got := BuildRetryContinuationPrompt(fakeSource{initial: " do\x00 it ", attempt: 3}, "crashed")
	assert.Contains(t, got, "Previous attempt failed due to crashed.")
	assert.Contains(t, got, "retry attempt 3")
	assert.True(t, strings.HasSuffix(got, "do it"), got)
}

func TestBuildRetryContinuationPrompt_should_QuoteLastAssistantTurn_When_HistoryReadable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	line := `{"type":"assistant","message":{"role":"assistant","content":"halfway there"}}`
	require.NoError(t, os.WriteFile(path, []byte(line+"\n"), 0o600))

	got := BuildRetryContinuationPrompt(fakeSource{history: path, initial: "ignored"}, "")

	assert.Contains(t, got, "halfway there")
	assert.NotContains(t, got, "ignored")
	assert.NotContains(t, got, "Previous attempt failed")
}
