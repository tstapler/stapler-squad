package services

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func autonomousInstance(ctrl *claudectl.ClaudeController, title string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{Title: title, AutonomousMode: true, CreatedAt: time.Now()})
	inst.SetControllerForTest(ctrl)
	return inst
}

// newWedgedWriteControllerForTest builds a controller whose pane is a socket
// nobody reads, so a large write blocks until cleanup closes the peer.
func newWedgedWriteControllerForTest(t *testing.T, title string) *claudectl.ClaudeController {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	require.NoError(t, err)
	peer := os.NewFile(uintptr(fds[1]), "peer")
	t.Cleanup(func() { _ = peer.Close() })
	ctrl, err := claudectl.NewClaudeController(&fakeControllerInstance{title: title, ptyReader: os.NewFile(uintptr(fds[0]), "pane")})
	require.NoError(t, err)
	require.NoError(t, ctrl.Start(context.Background()))
	return ctrl
}

// The turn never finishes, but the prompt is already in the PTY.
func TestSteerInternal_should_ReportDelivered_When_TheAutonomousTurnOutlastsTheWriteBound(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	inst := autonomousInstance(newRealControllerForTest(t, "autonomous-long-turn", false), "autonomous-long-turn")

	require.NoError(t, fix.svc.steerInternal(context.Background(), inst, "fix the conflict"))
}

func TestSteerInternal_should_Fail_When_TheAutonomousWriteFails(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	// The read end of a pipe: every write fails, and reads block.
	readEnd, writeEnd, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = writeEnd.Close() })
	ctrl, err := claudectl.NewClaudeController(&fakeControllerInstance{title: "autonomous-failing-write", ptyReader: readEnd})
	require.NoError(t, err)
	require.NoError(t, ctrl.Start(context.Background()))
	inst := autonomousInstance(ctrl, "autonomous-failing-write")

	steerErr := fix.svc.steerInternal(context.Background(), inst, "fix the conflict")

	require.Error(t, steerErr)
	assert.Contains(t, steerErr.Error(), "failed to write command to PTY")
}
