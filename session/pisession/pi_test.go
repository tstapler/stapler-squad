package pisession

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type fakeHost struct {
	program, path string
	manager       *statusmgr.InstanceStatusManager
}

func (h fakeHost) Title() string     { return "pi-host" }
func (h fakeHost) Program() string   { return h.program }
func (h fakeHost) Path() string      { return h.path }
func (h fakeHost) MayRun() bool      { return true }
func (h fakeHost) SessionIDChanged() {}

func (h fakeHost) StatusRegistrar() Registrar {
	if h.manager != nil {
		return h.manager
	}
	return nil
}

func (h fakeHost) GetTitle() string { return h.Title() }
func (h fakeHost) Snapshot() *domain.InstanceSnapshot {
	return &domain.InstanceSnapshot{Title: h.Title()}
}

// argsRecorder writes a stand-in for pi that records its arguments and working directory.
func argsRecorder(t *testing.T) (program, record string) {
	t.Helper()
	dir := t.TempDir()
	program, record = filepath.Join(dir, "pi"), filepath.Join(dir, "args")
	script := "#!/bin/sh\n{ echo \"$@\"; pwd -P; } > '" + record + ".tmp'\nmv '" + record + ".tmp' '" + record + "'\nexec sleep 100\n"
	require.NoError(t, os.WriteFile(program, []byte(script), 0o755))
	return program, record
}

func readWhenWritten(t *testing.T, path string) string {
	t.Helper()
	var data []byte
	wait.RequireEventually(t, func() bool {
		var err error
		data, err = os.ReadFile(path)
		return err == nil
	}, 15*time.Second, 10*time.Millisecond, "subprocess never recorded its arguments")
	return string(data)
}

// Not parallel: it execs a script it just wrote, and a concurrent fork elsewhere can make that ETXTBSY.
// The status-only run is not the interactive session, so it is never given the session's ID:
// `pi --session <id>` exits 1 for an ID with no file, which would leave it relaunching to StatusError.
func TestStart_should_RunProgramInPathWithoutASessionFlag_When_SessionIDKnown(t *testing.T) {
	program, record := argsRecorder(t)
	workDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	host := fakeHost{program: program, path: workDir, manager: statusmgr.NewInstanceStatusManager()}
	var state State
	state.SetSessionID("abc123")

	require.NoError(t, state.Start(host))
	t.Cleanup(func() { state.Stop(host) })

	assert.Equal(t, "--mode json\n"+workDir+"\n", readWhenWritten(t, record))
	assert.True(t, state.Running())
	info := host.manager.GetStatus(host)
	assert.True(t, info.IsControllerActive, "the source must be registered under the host title")
	assert.Equal(t, detection.StatusReady, info.ClaudeStatus)

	state.Stop(host)

	assert.False(t, state.Running())
	_, registered := host.manager.GetPiStatusSource(host.Title())
	assert.False(t, registered)
}

// The header names the status run's own throwaway session, not the interactive one, so it is
// not recorded. Not parallel: it execs a script it just wrote, and a concurrent fork elsewhere
// can make that ETXTBSY.
func TestStart_should_NotRecordTheSessionID_When_SubprocessSendsItsHeader(t *testing.T) {
	program := filepath.Join(t.TempDir(), "pi")
	script := "#!/bin/sh\necho '{\"type\":\"session\",\"id\":\"from-header\"}'\necho '{\"type\":\"agent_start\"}'\nexec sleep 100\n"
	require.NoError(t, os.WriteFile(program, []byte(script), 0o755))
	host := fakeHost{program: program, manager: statusmgr.NewInstanceStatusManager()}
	var state State

	require.NoError(t, state.Start(host))
	t.Cleanup(func() { state.Stop(host) })

	// The event after the header has been handled, so the header has been too.
	wait.RequireEventually(t, func() bool {
		return host.manager.GetStatus(host).ClaudeStatus == detection.StatusProcessing
	}, 15*time.Second, 10*time.Millisecond, "the status run never reported an event")
	assert.Empty(t, state.SessionID())
}

func TestEnsureSessionID_should_ChooseOnceAndKeepIt(t *testing.T) {
	t.Parallel()
	var state State

	first, created := state.EnsureSessionID()
	second, createdAgain := state.EnsureSessionID()

	assert.True(t, created)
	assert.NotEmpty(t, first)
	assert.False(t, createdAgain)
	assert.Equal(t, first, second)
	assert.Equal(t, first, state.Data().SessionID)
}

// pi rejects an ID it would not accept (assertValidSessionId), and a UUID shape keeps IDs distinct.
func TestNewSessionID_should_BeAValidUniqueUUIDShapedID(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 50 {
		id := newSessionID()
		assert.True(t, validSessionID(id), id)
		assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, id)
		assert.False(t, seen[id])
		seen[id] = true
	}
}

func TestEnsureSessionID_should_KeepARestoredID(t *testing.T) {
	t.Parallel()
	var state State
	state.Restore(domain.PiSessionData{SessionID: "restored-1"})

	id, created := state.EnsureSessionID()

	assert.Equal(t, "restored-1", id)
	assert.False(t, created)
}

func TestEnsureSessionID_should_ChooseANewID_When_TheSessionWasForgotten(t *testing.T) {
	t.Parallel()
	var state State
	old, _ := state.EnsureSessionID()

	state.Forget()
	fresh, created := state.EnsureSessionID()

	assert.True(t, created)
	assert.NotEqual(t, old, fresh)
}

// writePiSession lays a session file out as pi does: <sessionsDir>/<project dir>/<timestamp>_<id>.jsonl,
// with the ID in the file's first-line header.
func writePiSession(t *testing.T, sessionsDir, project, id string) string {
	t.Helper()
	dir := filepath.Join(sessionsDir, project)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	path := filepath.Join(dir, "2026-09-21T16-50-19-420Z_"+id+".jsonl")
	header := `{"type":"session","version":3,"id":"` + id + `","timestamp":"2026-09-21T16:50:19.420Z","cwd":"/home/u/proj"}` + "\n"
	require.NoError(t, os.WriteFile(path, []byte(header), 0o644))
	return path
}

// These use the real lookup against a directory laid out like pi's. Not parallel: they set env vars.
func TestFindSessionFile_should_FindTheFileInTheDefaultAgentDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	want := writePiSession(t, filepath.Join(home, ".pi", "agent", "sessions"), "--home-u-proj--", "01a0c4e0-269c-77d6-98a4-1a3aa24ac7aa")
	writePiSession(t, filepath.Join(home, ".pi", "agent", "sessions"), "--home-u-other--", "other-id")

	got, found := FindSessionFile("01a0c4e0-269c-77d6-98a4-1a3aa24ac7aa", "")

	assert.True(t, found)
	assert.Equal(t, want, got)
}

func TestFindSessionFile_should_HonourTheAgentDirEnv(t *testing.T) {
	agent := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	want := writePiSession(t, filepath.Join(agent, "sessions"), "--srv-app--", "sess-1")

	got, found := FindSessionFile("sess-1", "")

	assert.True(t, found)
	assert.Equal(t, want, got)
}

func TestFindSessionFile_should_HonourTheSessionDirEnv(t *testing.T) {
	flat := t.TempDir()
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", flat)
	path := filepath.Join(flat, "2026-09-21T16-50-19-420Z_flat-1.jsonl")
	require.NoError(t, os.WriteFile(path, []byte("{}\n"), 0o644))

	got, found := FindSessionFile("flat-1", "")

	assert.True(t, found)
	assert.Equal(t, path, got)
}

// `pi --session-id` looks only in the working directory's project dir, so that copy is the one
// the session resumes; the same ID elsewhere is a different project's file.
func TestFindSessionFile_should_PreferTheWorkingDirectorysProject(t *testing.T) {
	agent := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	sessions := filepath.Join(agent, "sessions")
	writePiSession(t, sessions, "--aaa-first--", "shared-id")
	want := writePiSession(t, sessions, "--home-u-proj--", "shared-id")

	got, found := FindSessionFile("shared-id", "/home/u/proj")

	assert.True(t, found)
	assert.Equal(t, want, got)
}

// Without a project match the newest file wins, not whichever directory sorts first.
func TestFindSessionFile_should_TakeTheNewestMatch_When_NoProjectMatches(t *testing.T) {
	agent := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	sessions := filepath.Join(agent, "sessions")
	old := writePiSession(t, sessions, "--aaa-first--", "shared-id")
	want := writePiSession(t, sessions, "--zzz-last--", "shared-id")
	require.NoError(t, os.Chtimes(old, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)))

	got, found := FindSessionFile("shared-id", "/elsewhere")

	assert.True(t, found)
	assert.Equal(t, want, got)
}

// A file name is <timestamp>_<id>.jsonl and the timestamp has no underscore, so another ID that
// merely ends in "_<id>" is not a match.
func TestFindSessionFile_should_NotMatchAnotherIDsSuffix(t *testing.T) {
	agent := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	sessions := filepath.Join(agent, "sessions")
	writePiSession(t, sessions, "--srv-app--", "a_b")

	_, found := FindSessionFile("b", "")

	assert.False(t, found)
}

func TestFindSessionFile_should_FindNothing_When_PiHasNoFileForTheID(t *testing.T) {
	agent := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	writePiSession(t, filepath.Join(agent, "sessions"), "--srv-app--", "sess-1")

	for _, id := range []string{"", "sess-2", "sess-", "../sess-1", "*"} {
		_, found := FindSessionFile(id, "")
		assert.False(t, found, "id %q", id)
	}
}

func TestStart_should_DoNothing_When_NoStatusRegistrar(t *testing.T) {
	t.Parallel()
	program, record := argsRecorder(t)
	var state State

	require.NoError(t, state.Start(fakeHost{program: program}))
	t.Cleanup(func() { state.Stop(fakeHost{}) })

	assert.False(t, state.Running())
	assert.NoFileExists(t, record)
}

func TestState_should_BeEmpty_When_Zero(t *testing.T) {
	t.Parallel()
	var state State

	assert.False(t, state.SetSessionID(""))
	state.Stop(fakeHost{})

	assert.Empty(t, state.SessionID())
	assert.False(t, state.Running())
	state.WithSession(func(d *domain.PiSessionData) { d.SessionID = "stamped" })
	assert.Equal(t, "stamped", state.SessionID())
}

func TestSupported_should_BeFalse_When_ProgramIsNotPi(t *testing.T) {
	t.Parallel()
	var state State

	assert.False(t, state.Supported("claude"))
}
