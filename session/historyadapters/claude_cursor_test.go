package historyadapters

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/canonical"
)

func textLine(id, text string) string {
	return fmt.Sprintf(`{"type":"user","uuid":%q,"timestamp":"2026-12-01T09:00:00Z","message":{"role":"user","content":%q}}`, id, text) + "\n"
}

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600))
	return path
}

func readPage(t *testing.T, path string, dir TranscriptDirection, cursor int64, limit int) TranscriptPage {
	t.Helper()
	page, err := ReadTranscriptPage(path, dir, cursor, limit)
	require.NoError(t, err)
	return page
}

func ids(page TranscriptPage) []string {
	out := make([]string, 0, len(page.Entries))
	for _, e := range page.Entries {
		out = append(out, e.UUID)
	}
	return out
}

func TestCursor_should_PageTypedBlocks_When_TranscriptHasTools(t *testing.T) {
	t.Parallel()
	path := writeTranscript(t,
		textLine("u1", "run it"),
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`+"\n",
		`{"type":"user","uuid":"r1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"boom","is_error":true}]}}`+"\n",
		`{"type":"user","uuid":"r2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"a"},{"type":"image"}]}]}}`+"\n",
		`{"type":"assistant","uuid":"side","isSidechain":true,"message":{"role":"assistant","content":"no"}}`+"\n",
		`{"type":"user","uuid":"meta","isMeta":true,"message":{"role":"user","content":"no"}}`+"\n",
		`{"type":"summary","summary":"no"}`+"\n",
		`{"type":"assistant","uuid":"empty","message":{"role":"assistant","content":[{"type":"thinking","thinking":"only"}]}}`+"\n",
		`not json`+"\n",
	)

	page := readPage(t, path, TranscriptNewest, 0, 0)

	require.Equal(t, []string{"u1", "a1", "r1", "r2"}, ids(page))
	assert.False(t, page.HasOlder)
	assert.Zero(t, page.OlderCursor)
	assert.Equal(t, canonical.RoleAssistant, page.Entries[1].Role)
	require.Len(t, page.Entries[1].Blocks, 1)
	assert.Equal(t, "Bash", page.Entries[1].Blocks[0].ToolName)
	assert.JSONEq(t, `{"command":"ls"}`, string(page.Entries[1].Blocks[0].ToolArgs))
	result := page.Entries[2].Blocks[0]
	assert.Equal(t, canonical.BlockKindToolResult, result.Kind)
	assert.Equal(t, "boom", result.ToolResultContent)
	assert.True(t, result.ToolResultIsError)
	assert.Equal(t, "a\n[image]", page.Entries[3].Blocks[0].ToolResultContent)
	assert.False(t, page.Entries[0].Timestamp.IsZero())
	assert.True(t, page.Entries[1].Timestamp.IsZero())
}

func TestCursor_should_WalkOlderAndNewer_When_PagedByOffset(t *testing.T) {
	t.Parallel()
	lines := make([]string, 0, 7)
	for i := range 7 {
		lines = append(lines, textLine(fmt.Sprint(i), "m"))
	}
	path := writeTranscript(t, lines...)

	newest := readPage(t, path, TranscriptNewest, 0, 3)
	assert.Equal(t, []string{"4", "5", "6"}, ids(newest))
	assert.True(t, newest.HasOlder)
	older := readPage(t, path, TranscriptOlder, newest.OlderCursor, 3)
	assert.Equal(t, []string{"1", "2", "3"}, ids(older))
	assert.Equal(t, newest.OlderCursor, older.NewerCursor)
	oldest := readPage(t, path, TranscriptOlder, older.OlderCursor, 3)
	assert.Equal(t, []string{"0"}, ids(oldest))
	assert.False(t, oldest.HasOlder)

	forward := readPage(t, path, TranscriptNewer, older.OlderCursor, 2)
	assert.Equal(t, []string{"1", "2"}, ids(forward))
	assert.Equal(t, []string{"3", "4"}, ids(readPage(t, path, TranscriptNewer, forward.NewerCursor, 2)))
	assert.Empty(t, readPage(t, path, TranscriptNewer, newest.NewerCursor, 0).Entries)

	past := readPage(t, path, TranscriptNewer, 1<<40, 3)
	assert.True(t, past.Reset)
	assert.Equal(t, []string{"4", "5", "6"}, ids(past))
}

func TestCursor_should_Reset_When_CursorIsNotALineBoundary(t *testing.T) {
	t.Parallel()
	path := writeTranscript(t, textLine("1", "one"), textLine("2", "two"))
	boundary := int64(len(textLine("1", "one")))
	for _, dir := range []TranscriptDirection{TranscriptNewer, TranscriptOlder} {
		page := readPage(t, path, dir, boundary+3, 0)
		assert.True(t, page.Reset)
		assert.Equal(t, []string{"1", "2"}, ids(page))
		assert.False(t, readPage(t, path, dir, boundary, 0).Reset)
	}

	// Rewritten under the same path: the old boundary now falls mid-line.
	require.NoError(t, os.WriteFile(path, []byte(textLine("3", strings.Repeat("z", 200))), 0o600))
	rewritten := readPage(t, path, TranscriptNewer, boundary, 0)
	assert.True(t, rewritten.Reset)
	assert.Equal(t, []string{"3"}, ids(rewritten))
}

func TestCursor_should_SayWhetherNewerLinesExist(t *testing.T) {
	t.Parallel()
	path := writeTranscript(t, textLine("1", "one"), textLine("2", "two"), `{"unfinished`)

	newest := readPage(t, path, TranscriptNewest, 0, 1)
	assert.False(t, newest.HasNewer)
	assert.True(t, readPage(t, path, TranscriptOlder, newest.OlderCursor, 0).HasNewer)
	first := readPage(t, path, TranscriptNewer, 0, 1)
	assert.True(t, first.HasNewer)
	assert.False(t, readPage(t, path, TranscriptNewer, first.NewerCursor, 1).HasNewer)
}

func TestCursor_should_LeaveAnUnfinishedLine_When_WriterIsMidLine(t *testing.T) {
	t.Parallel()
	whole := textLine("2", "second")
	path := writeTranscript(t, textLine("1", "first"), whole[:20])

	first := readPage(t, path, TranscriptNewest, 0, 0)
	assert.Equal(t, []string{"1"}, ids(first))
	assert.Empty(t, readPage(t, path, TranscriptNewer, first.NewerCursor, 0).Entries)

	require.NoError(t, os.WriteFile(path, []byte(textLine("1", "first")+whole), 0o600))
	assert.Equal(t, []string{"2"}, ids(readPage(t, path, TranscriptNewer, first.NewerCursor, 0)))

	onlyPartial := readPage(t, writeTranscript(t, whole[:20]), TranscriptNewest, 0, 0)
	assert.Empty(t, onlyPartial.Entries)
	assert.False(t, onlyPartial.HasOlder)
}

func TestCursor_should_ReturnPlaceholder_When_LineIs5MB(t *testing.T) {
	t.Parallel()
	huge := textLine("big", strings.Repeat("x", 5<<20))
	path := writeTranscript(t, textLine("1", "before"), huge, textLine("3", "after"))

	for _, page := range []TranscriptPage{
		readPage(t, path, TranscriptNewest, 0, 0),
		readPage(t, path, TranscriptNewer, 0, 0),
	} {
		require.Len(t, page.Entries, 3)
		assert.Equal(t, "1", page.Entries[0].UUID)
		assert.True(t, page.Entries[1].Omitted)
		assert.Equal(t, int64(len(huge)), page.Entries[1].OmittedBytes)
		assert.Empty(t, page.Entries[1].Blocks)
		assert.Equal(t, "3", page.Entries[2].UUID)
	}
}

func TestCursor_should_ServeTheTail_When_FileIs200MB(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "sparse.jsonl")
	f, err := os.Create(path) //nolint:gosec // a file under t.TempDir()
	require.NoError(t, err)
	// A hole reads as one enormous line; only the tail after it is real.
	_, err = f.WriteAt([]byte("\n"+textLine("tail", "end")), 200<<20)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	page := readPage(t, path, TranscriptNewest, 0, 1)
	require.Equal(t, []string{"tail"}, ids(page))
	assert.True(t, page.HasOlder)

	before := readPage(t, path, TranscriptOlder, page.OlderCursor, 0)
	require.Len(t, before.Entries, 1)
	assert.True(t, before.Entries[0].Omitted)
	assert.False(t, before.HasOlder)
}

func TestCursor_should_StopAtTheByteBudget_When_EntriesAreLarge(t *testing.T) {
	t.Parallel()
	lines := make([]string, 0, 12)
	for i := range 12 {
		lines = append(lines, textLine(fmt.Sprint(i), strings.Repeat("y", 1<<20)))
	}
	page := readPage(t, writeTranscript(t, lines...), TranscriptNewest, 0, 0)
	assert.Len(t, page.Entries, 8)
	assert.True(t, page.HasOlder)
}
