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

func (h fakeHost) Title() string   { return "pi-host" }
func (h fakeHost) Program() string { return h.program }
func (h fakeHost) Path() string    { return h.path }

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
func TestStart_should_RunProgramInPathResumingTheSession_When_SessionIDKnown(t *testing.T) {
	program, record := argsRecorder(t)
	workDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	host := fakeHost{program: program, path: workDir, manager: statusmgr.NewInstanceStatusManager()}
	var state State
	state.SetSessionID("abc123")

	require.NoError(t, state.Start(host))
	t.Cleanup(func() { state.Stop(host) })

	assert.Equal(t, "--mode json --session abc123\n"+workDir+"\n", readWhenWritten(t, record))
	assert.True(t, state.Running())
	info := host.manager.GetStatus(host)
	assert.True(t, info.IsControllerActive, "the source must be registered under the host title")
	assert.Equal(t, detection.StatusReady, info.ClaudeStatus)

	state.Stop(host)

	assert.False(t, state.Running())
	_, registered := host.manager.GetPiStatusSource(host.Title())
	assert.False(t, registered)
}

// Not parallel: it execs a script it just wrote, and a concurrent fork elsewhere can make that ETXTBSY.
func TestStart_should_CaptureTheSessionID_When_SubprocessSendsItsHeader(t *testing.T) {
	program := filepath.Join(t.TempDir(), "pi")
	script := "#!/bin/sh\necho '{\"type\":\"session\",\"id\":\"from-header\"}'\nexec sleep 100\n"
	require.NoError(t, os.WriteFile(program, []byte(script), 0o755))
	host := fakeHost{program: program, manager: statusmgr.NewInstanceStatusManager()}
	var state State

	require.NoError(t, state.Start(host))
	t.Cleanup(func() { state.Stop(host) })

	wait.RequireEventually(t, func() bool { return state.SessionID() == "from-header" },
		15*time.Second, 10*time.Millisecond, "session header never reached the state")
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

func TestSuppress_should_HideAndThenRestore_When_Asked(t *testing.T) {
	t.Parallel()
	var state State
	state.SetSessionID("kept")

	restore := state.Suppress(true)
	assert.Empty(t, state.SessionID())
	state.SetSessionID("arrived-inside-the-window")
	restore()

	assert.Equal(t, "kept", state.SessionID(), "restore overwrites an ID set inside the window")
}

func TestSuppress_should_LeaveDataVisible_When_NotHiding(t *testing.T) {
	t.Parallel()
	var state State
	state.SetSessionID("kept")

	restore := state.Suppress(false)
	assert.Equal(t, "kept", state.SessionID())
	state.SetSessionID("arrived-inside-the-window")
	restore()

	assert.Equal(t, "arrived-inside-the-window", state.SessionID(), "visible data is the same record, updated in place")
}

func TestState_should_BeEmpty_When_Zero(t *testing.T) {
	t.Parallel()
	var state State

	state.SetSessionID("")
	state.Suppress(true)()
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
