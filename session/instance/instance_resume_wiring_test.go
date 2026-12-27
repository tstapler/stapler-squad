package instance

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/restartguard"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type pipePM struct {
	noopProcessManager
	pty *os.File
}

func (p pipePM) GetPTY() (*os.File, error) { return p.pty, nil }

// The EOF callback must hand the controller's real exit tail to the stale-resume detector: only
// then is the dead --resume UUID cleared.
func TestStartController_should_ClearConversation_When_PTYExitTailReportsStaleResume(t *testing.T) {
	t.Parallel()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })

	inst := NewWithData(fields.Data{Title: "stale-resume-eof", Program: "claude"})
	inst.SetProcessManagerForTest(pipePM{pty: reader})
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	inst.started().Store(true)
	*inst.claudeSessionRef() = &domain.ClaudeSessionData{ConversationUUID: "dead-uuid"}
	// The recovery's restart is refused at once, so the test never launches anything.
	for range restartguard.Threshold {
		inst.restartGuard.Track(func() string { return inst.Title })
	}
	require.NoError(t, inst.StartController())
	t.Cleanup(inst.StopController)

	_, err = writer.WriteString("No conversation found with session ID: dead-uuid\n")
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	require.NoError(t, wait.WaitForCondition(
		func() bool { return inst.GetClaudeConversationUUID() == "" },
		wait.WaitConfig{Timeout: 10 * time.Second, PollInterval: 5 * time.Millisecond, Description: "stale conversation cleared"}))
}

func TestRunWithResume_should_ReturnTheResultField_When_CLIPrintsJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	cli := filepath.Join(dir, "claude")
	script := "#!/bin/sh\necho \"$@\" > '" + argsFile + "'\n" +
		`echo '{"type":"result","result":"all done"}'` + "\n"
	// No fork while the script is open for writing: a parallel test's child would inherit the
	// descriptor and the exec below would fail with "text file busy".
	syscall.ForkLock.RLock()
	err := os.WriteFile(cli, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	require.NoError(t, err)
	inst := NewWithData(fields.Data{Title: "run-with-resume", Program: cli, Path: dir})
	*inst.claudeSessionRef() = &domain.ClaudeSessionData{ConversationUUID: "uuid-1"}

	got, err := inst.RunWithResume(context.Background(), "hello")

	require.NoError(t, err)
	assert.Equal(t, "all done", got)
	args, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Equal(t, "-p --resume uuid-1 --output-format json hello\n", string(args))
}
