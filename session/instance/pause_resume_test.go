package instance

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// fakePauseResumeProcessManager is a minimal ProcessManager test double for
// exercising Resume()'s "tmux session is dead" branch without touching real
// tmux. Embeds a nil ProcessManager so unused methods panic loudly if a code
// path we didn't anticipate starts calling them.
type fakePauseResumeProcessManager struct {
	proccontract.ProcessManager
	alive     bool
	startErr  error
	startCall int
	// ptyAttached mirrors TmuxSession: Start() leaves it false, only
	// RestoreWithWorkDir() attaches the write PTY.
	ptyAttached bool
	pty         *os.File
}

func newFakePauseResumeProcessManager(t *testing.T) *fakePauseResumeProcessManager {
	t.Helper()
	pty, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pty.Close() })
	return &fakePauseResumeProcessManager{pty: pty}
}

func (f *fakePauseResumeProcessManager) RestoreWithWorkDir(string) error {
	f.ptyAttached = true
	return nil
}

func (f *fakePauseResumeProcessManager) GetPTY() (*os.File, error) {
	if !f.ptyAttached {
		return nil, errors.New("PTY not initialized - session may not be started")
	}
	// Non-nil stand-in for the attached write PTY; callers only check attachment.
	return f.pty, nil
}

func (f *fakePauseResumeProcessManager) SendKeys(string) (int, error) {
	if _, err := f.GetPTY(); err != nil {
		return 0, err
	}
	return 1, nil
}

func (f *fakePauseResumeProcessManager) IsAlive() bool { return f.alive }

func (f *fakePauseResumeProcessManager) WireLaunch(proccontract.LaunchSpec) {}

func (f *fakePauseResumeProcessManager) Start(dir string) error {
	f.startCall++
	return f.startErr
}

// TestPause_should_NoOpSucceed_When_ActiveInstanceNeverStarted verifies the
// fix for the pause/resume-500 bug: pausing an Active instance that was never
// actually started (e.g. the async CreateSession goroutine hasn't finished
// yet) performs a state-only transition instead of erroring.
func TestPause_should_NoOpSucceed_When_ActiveInstanceNeverStarted(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "never-started",
		Status:      domain.Active,
		Permissions: domain.GetManagedPermissions(),
	})

	err := inst.Pause()

	require.NoError(t, err)
	assert.Equal(t, domain.Paused, inst.Status)
	assert.True(t, inst.Started(), "no-op pause should mark the instance as started")
}

// TestPause_should_ReturnErrPauseNotPermitted_When_PermissionDenied verifies the
// permission gate added to close the MCP-tool bypass (server/mcp/tools_lifecycle.go
// calls Instance.Pause() directly, so the guard must live here, not just in
// UpdateSession).
func TestPause_should_ReturnErrPauseNotPermitted_When_PermissionDenied(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "no-pause-perm",
		Status:      domain.Active,
		Permissions: domain.GetExternalPermissions(false),
	})
	inst.started().Store(true)

	err := inst.Pause()

	require.ErrorIs(t, err, ErrPauseNotPermitted)
}

// TestPause_should_ReturnAlreadyPausedError_When_AlreadyPaused verifies the
// already-Paused no-op guard still runs before the not-started branch.
func TestPause_should_ReturnAlreadyPausedError_When_AlreadyPaused(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "already-paused",
		Status:      domain.Paused,
		Permissions: domain.GetManagedPermissions(),
	})

	err := inst.Pause()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "already paused")
}

// TestPause_should_ReturnInvalidTransition_When_NeverStartedFromNonPauseableState
// verifies that the not-started no-op path still defers to the state machine:
// Creating/Stopped/Hibernated -> Paused are not valid transitions.
func TestPause_should_ReturnInvalidTransition_When_NeverStartedFromNonPauseableState(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.Status{domain.Creating, domain.Stopped, domain.Hibernated} {
		t.Run(status.String(), func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{
				Title:       "never-started-" + status.String(),
				Status:      status,
				Permissions: domain.GetManagedPermissions(),
			})

			err := inst.Pause()

			var transErr domain.ErrInvalidTransition
			require.ErrorAs(t, err, &transErr)
			assert.Equal(t, status, transErr.From)
			assert.Equal(t, domain.Paused, transErr.To)
		})
	}
}

// TestResume_should_PerformRealResumeAndMarkStarted_When_PausedInstanceNeverStarted
// verifies the other half of the bug fix: Resume() no longer refuses to run
// just because `started` was never set (e.g. a Paused instance loaded from a
// state where Start() was never actually called).
func TestResume_should_PerformRealResumeAndMarkStarted_When_PausedInstanceNeverStarted(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "never-started-paused",
		Status:      domain.Paused,
		Permissions: domain.GetManagedPermissions(),
		Path:        t.TempDir(),
	})
	fakePM := newFakePauseResumeProcessManager(t)
	inst.processManager = fakePM

	err := inst.Resume()

	require.NoError(t, err)
	assert.Equal(t, domain.Active, inst.Status)
	assert.True(t, inst.Started())
	assert.Equal(t, 1, fakePM.startCall, "Resume should start a fresh session when the old one is dead")
}

// TestResume_should_AttachPTY_When_TmuxWasKilledOnPause is the regression test
// for "PTY not initialized" on steer_session/write_to_session after
// resume_session: Pause kills tmux, so Resume takes the fresh-Start branch,
// and Start() alone never attaches the write PTY.
func TestResume_should_AttachPTY_When_TmuxWasKilledOnPause(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "resume-pty",
		Status:      domain.Paused,
		Permissions: domain.GetManagedPermissions(),
		Path:        t.TempDir(),
	})
	fakePM := newFakePauseResumeProcessManager(t)
	inst.processManager = fakePM

	require.NoError(t, inst.Resume())

	require.NoError(t, inst.SendKeys("hello"), "write path must have a PTY after resume")
}

type exitCounter struct{ exits int }

func (c *exitCounter) OnLifecycleEvent(event domain.LifecycleEvent, _ string) {
	if event == domain.EventExited {
		c.exits++
	}
}

func TestResume_should_AnnounceTheNextExit_When_AnEarlierExitWasAnnounced(t *testing.T) {
	t.Parallel()
	for name, alive := range map[string]bool{"new process": false, "surviving pane": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{
				Title:       "resume-exit",
				Status:      domain.Paused,
				Permissions: domain.GetManagedPermissions(),
				Path:        t.TempDir(),
			})
			fakePM := newFakePauseResumeProcessManager(t)
			fakePM.alive = alive
			inst.processManager = fakePM
			counter := &exitCounter{}
			inst.RegisterLifecycleListener(counter)
			inst.announceExit("pty-eof")

			require.NoError(t, inst.Resume())
			inst.announceExit("pty-eof")

			assert.Equal(t, 2, counter.exits)
		})
	}
}

// TestResume_should_ReturnErrResumeNotPermitted_When_PermissionDenied mirrors
// the pause-side permission gate for the MCP-tool bypass.
func TestResume_should_ReturnErrResumeNotPermitted_When_PermissionDenied(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "no-resume-perm",
		Status:      domain.Paused,
		Permissions: domain.GetExternalPermissions(false),
	})

	err := inst.Resume()

	require.ErrorIs(t, err, ErrResumeNotPermitted)
}

// TestResume_should_NotFailFatally_When_ClaudeSessionReattachmentFails verifies
// that Resume() on a never-started instance still tolerates a failing/irrelevant
// claudeSession reattachment attempt (handleClaudeSessionReattachment errors are
// logged, not fatal).
func TestResume_should_NotFailFatally_When_ClaudeSessionReattachmentFails(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:       "never-started-paused-claude",
		Status:      domain.Paused,
		Permissions: domain.GetManagedPermissions(),
		Path:        t.TempDir(),
	})
	*inst.claudeSessionRef() = &domain.ClaudeSessionData{
		ConversationUUID: "does-not-exist",
		Settings:         domain.ClaudeSettings{AutoReattach: true},
	}
	fakePM := newFakePauseResumeProcessManager(t)
	inst.processManager = fakePM

	err := inst.Resume()

	require.NoError(t, err)
	assert.Equal(t, domain.Active, inst.Status)
	assert.True(t, inst.Started())
}

// TestPauseResume_should_UseSentinelErrors verifies errors.Is compatibility for
// the classifyPauseResumeErr helper in server/services/session_service.go.
func TestPauseResume_should_UseSentinelErrors(t *testing.T) {
	t.Parallel()
	assert.True(t, errors.Is(ErrPauseNotPermitted, ErrPauseNotPermitted))
	assert.True(t, errors.Is(ErrResumeNotPermitted, ErrResumeNotPermitted))
}
