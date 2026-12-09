package claudeproc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func toolUseLine(id, name, input string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"x"},{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, id, name, input)
}

func toolResultLine(id, content string, isErr bool) string {
	return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":%q,"is_error":%v}]}}`, id, content, isErr)
}

func writeJSONL(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadLastNToolUseBlocks_should_pairResultsAndKeepOrder(t *testing.T) {
	t.Parallel()
	p := writeJSONL(t,
		toolUseLine("a", "Read", `{"file":"x"}`),
		toolResultLine("a", "contents", false),
		`{"type":"assistant","message":{"role":"assistant","content":"plain text"}}`,
		toolUseLine("b", "Bash", `{"command":"make"}`),
		toolResultLine("b", "boom", true),
		toolUseLine("c", "Bash", `{"command":"make"}`), // no result yet
	)
	got, err := ReadLastNToolUseBlocks(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "c" {
		t.Fatalf("got %+v, want blocks b,c", got)
	}
	if got[0].Result != "boom" || !got[0].IsError || got[1].Result != "" {
		t.Errorf("pairing wrong: %+v", got)
	}
	all, _ := ReadLastNToolUseBlocks(p, 10)
	if len(all) != 3 || all[0].ID != "a" || all[0].Result != "contents" {
		t.Errorf("all = %+v", all)
	}
}

func TestReadLastNToolUseBlocks_should_handleBigFileAndBounds(t *testing.T) {
	t.Parallel()
	var lines []string
	for i := 0; i < 2000; i++ {
		lines = append(lines, toolUseLine(fmt.Sprintf("t%d", i), "Bash", `{"command":"`+strings.Repeat("y", 100)+`"}`), toolResultLine(fmt.Sprintf("t%d", i), "ok", false))
	}
	got, err := ReadLastNToolUseBlocks(writeJSONL(t, lines...), 20)
	if err != nil || len(got) != 20 || got[19].ID != "t1999" || got[0].ID != "t1980" {
		t.Fatalf("err=%v len=%d first=%v", err, len(got), got)
	}
	if got, _ := ReadLastNToolUseBlocks(writeJSONL(t, lines[0]), 0); got != nil {
		t.Error("n=0 must return nil")
	}
	if _, err := ReadLastNToolUseBlocks(filepath.Join(t.TempDir(), "missing"), 3); err == nil {
		t.Error("missing file must error")
	}
}

func TestReadLastNToolUseBlocks_should_skipOversizeLineAndArrayResults(t *testing.T) {
	t.Parallel()
	huge := fmt.Sprintf(`{"type":"user","message":{"content":[{"type":"text","text":%q}]}}`, strings.Repeat("z", maxLineBytes+10))
	arr := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"hi "},{"type":"text","text":"there"}]}]}}`
	p := writeJSONL(t, toolUseLine("a", "Read", `{}`), arr, "not json", huge, toolUseLine("b", "Bash", `{}`))
	got, err := ReadLastNToolUseBlocks(p, 5)
	if err != nil || len(got) != 2 {
		t.Fatalf("err=%v got=%+v", err, got)
	}
	if got[0].Result != "hi there" || !got[1].Pending {
		t.Errorf("got %+v", got)
	}
}

func TestTruncate_should_KeepValidUTF8_When_CutInsideRune(t *testing.T) {
	t.Parallel()
	got := truncate("aé", 2) // "é" is 2 bytes; cutting at 2 would split it
	if got != "a" {
		t.Fatalf("truncate = %q, want %q", got, "a")
	}
}

func TestReadLastNToolUseBlocks_should_hashImageResultsApart_When_OnlyImagesDiffer(t *testing.T) {
	t.Parallel()
	imgResult := func(id, data string) string {
		return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":%q}}]}]}}`, id, data)
	}
	p := writeJSONL(t,
		toolUseLine("a", "screenshot", `{}`), imgResult("a", "AAAA"),
		toolUseLine("b", "screenshot", `{}`), imgResult("b", "BBBB"),
		toolUseLine("c", "screenshot", `{}`), imgResult("c", "AAAA"),
	)
	got, err := ReadLastNToolUseBlocks(p, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ResultHash == got[1].ResultHash {
		t.Error("different images must hash differently")
	}
	if got[0].ResultHash != got[2].ResultHash {
		t.Error("identical images must hash the same")
	}
}
