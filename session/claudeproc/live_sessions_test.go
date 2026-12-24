package claudeproc

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/procinfo"
)

const (
	liveA = "aaaaaaaa-1111-0000-0000-000000000000"
	liveB = "bbbbbbbb-1111-0000-0000-000000000000"
)

// fakeTree is a process table: each pid's parent, start token ("" = no procfs) and creation time.
type fakeTree struct {
	parents map[int32]int32
	tokens  map[int32]string
	created map[int32]int64
}

func (f fakeTree) OpenFiles(int32) ([]string, error) { return nil, nil }
func (f fakeTree) IsAlive(int32, int64) bool         { return true }

func (f fakeTree) ParentPID(pid int32) (int32, error) {
	if parent, ok := f.parents[pid]; ok {
		return parent, nil
	}
	return 0, errors.New("no such process")
}

func (f fakeTree) StartToken(pid int32) (string, bool) {
	token := f.tokens[pid]
	return token, token != ""
}

func (f fakeTree) CreateTime(pid int32) (int64, error) {
	if created, ok := f.created[pid]; ok {
		return created, nil
	}
	return 0, errors.New("no such process")
}

func TestMatchPane(t *testing.T) {
	t.Parallel()
	// 100 is the pane shell, 200 its claude, 300 a claude started by that claude; 900 is unrelated.
	tree := fakeTree{
		parents: map[int32]int32{100: 1, 200: 100, 201: 100, 300: 200, 900: 1},
		tokens:  map[int32]string{100: "4", 200: "5", 201: "6", 300: "7", 900: "8"},
		created: map[int32]int64{200: 1000, 201: 1000, 300: 1000, 900: 1000},
	}
	rec := func(pid int32, start, id string) LiveSession {
		return LiveSession{PID: pid, ProcStart: start, SessionID: id, Tmux: "squad_x:@1.%2", StartedAt: 1500}
	}
	tests := []struct {
		name    string
		tree    fakeTree
		records []LiveSession
		tmux    string
		want    string // "" = no match
	}{
		{"child of the pane", tree, []LiveSession{rec(200, "5", liveA)}, "squad_x", liveA},
		{"pane process itself", tree, []LiveSession{rec(100, "4", liveA)}, "squad_x", liveA},
		{"headless run as the pane process", tree,
			[]LiveSession{{PID: 100, ProcStart: "4", SessionID: liveB, Entrypoint: "sdk-cli"}}, "squad_x", liveB},
		{"no procfs, record without startedAt", fakeTree{parents: tree.parents, created: tree.created},
			[]LiveSession{{PID: 200, SessionID: liveA}}, "squad_x", ""},
		{"nearest wins over nested claude", tree, []LiveSession{rec(300, "7", liveB), rec(200, "5", liveA)}, "squad_x", liveA},
		{"headless run under the pane, parent record missing", tree,
			[]LiveSession{{PID: 300, ProcStart: "7", SessionID: liveB, Entrypoint: "sdk-cli"}}, "squad_x", ""},
		{"two equally near is a guess", tree, []LiveSession{rec(200, "5", liveA), rec(201, "6", liveB)}, "squad_x", ""},
		{"not under the pane", tree, []LiveSession{rec(900, "8", liveA)}, "squad_x", ""},
		{"reused pid", tree, []LiveSession{rec(200, "4", liveA)}, "squad_x", ""},
		{"dead pid", tree, []LiveSession{rec(555, "5", liveA)}, "squad_x", ""},
		{"other tmux session", tree, []LiveSession{rec(200, "5", liveA)}, "squad_y", ""},
		{"pane without tmux name", tree, []LiveSession{rec(200, "5", liveA)}, "", liveA},
		{"no procfs, process older than record", fakeTree{parents: tree.parents, created: tree.created},
			[]LiveSession{rec(200, "Thu Jan 1", liveA)}, "squad_x", liveA},
		{"no procfs, process newer than record", fakeTree{parents: tree.parents, created: map[int32]int64{200: 60000}},
			[]LiveSession{rec(200, "Thu Jan 1", liveA)}, "squad_x", ""},
		{"unrecognised procStart", tree, []LiveSession{rec(200, "v2:5", liveA)}, "squad_x", liveA},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := NewHistoryFileDetector(tc.tree).MatchPane(tc.records, 100, tc.tmux)
			assert.Equal(t, tc.want != "", ok)
			assert.Equal(t, tc.want, got.SessionID)
		})
	}
}

func TestLiveSessions_should_SkipUnusableFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	d := NewHistoryFileDetectorWithHomeDir(fakeTree{}, home)
	assert.Empty(t, d.LiveSessions(), "no sessions directory")

	dir := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	for name, body := range map[string]string{
		"1.json":  `{"pid":1,"sessionId":"` + liveA + `","cwd":"/r","newField":{"x":1}}`,
		"2.json":  `{"pid":2,"sessionId":"../../etc/passwd"}`,
		"3.json":  `{"sessionId":"` + liveB + `"}`,
		"4.json":  `{"pid":"four"`,
		"1.x.key": `secret`,
		"5.json":  `{"pid":5,"sessionId":"` + liveB + `","pad":"` + strings.Repeat("x", liveMaxRecordBytes) + `"}`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}

	require.NoError(t, os.Symlink("/dev/zero", filepath.Join(dir, "6.json")))
	target := filepath.Join(home, "elsewhere.json")
	require.NoError(t, os.WriteFile(target, []byte(`{"pid":7,"sessionId":"`+liveB+`"}`), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "7.json")), "only regular files are read")

	got := d.LiveSessions()
	require.Len(t, got, 1)
	assert.Equal(t, liveA, got[0].SessionID)
}

func TestTranscript_should_FindTheConversation_When_ItLivesUnderAnotherProject(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	d := NewHistoryFileDetectorWithHomeDir(fakeTree{}, home)
	rec := LiveSession{SessionID: liveA, CWD: "/repo/here"}
	_, ok := d.Transcript(rec)
	assert.False(t, ok, "nothing written yet")

	write := func(project string) string {
		dir := filepath.Join(home, ".claude", "projects", ClaudeProjectDirName(project))
		require.NoError(t, os.MkdirAll(dir, 0o755))
		path := filepath.Join(dir, liveA+".jsonl")
		require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
		return path
	}
	elsewhere := write("/repo/elsewhere")
	info, ok := d.Transcript(rec)
	require.True(t, ok)
	assert.Equal(t, elsewhere, info.HistoryFilePath)

	own := write("/repo/here")
	info, ok = d.Transcript(rec)
	require.True(t, ok)
	assert.Equal(t, own, info.HistoryFilePath, "the working directory's copy wins")
}

// The real process table: a record for a live child matches its parent, and only with the right start token.
func TestMatchPane_should_VerifyARealChildProcess(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	child := safeexec.CommandContext(t.Context(), "sleep", "30")
	require.NoError(t, child.Start())
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	inspector := procinfo.NewProcessInspector()
	pid := int32(child.Process.Pid)
	token, ok := inspector.StartToken(pid)
	require.True(t, ok)
	ticks, err := strconv.ParseUint(token, 10, 64)
	require.NoError(t, err)

	d := NewHistoryFileDetector(inspector)
	rec := LiveSession{PID: pid, ProcStart: token, SessionID: liveA}
	_, matched := d.MatchPane([]LiveSession{rec}, int32(os.Getpid()), "")
	assert.True(t, matched)

	rec.ProcStart = strconv.FormatUint(ticks+1, 10)
	_, matched = d.MatchPane([]LiveSession{rec}, int32(os.Getpid()), "")
	assert.False(t, matched, "a leftover record must not speak for the pid's new owner")
}
