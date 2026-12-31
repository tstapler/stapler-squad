package backlog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/driver"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// ResumeFromCrash needs the driver hook; init, so no parallel test races the write.
func init() { driver.Register() }

type exitRecorder struct {
	mu      sync.Mutex
	reasons []string
}

func (r *exitRecorder) OnLifecycleEvent(event domain.LifecycleEvent, reason string) {
	if event == domain.EventStarted {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reasons = append(r.reasons, reason)
}

func (r *exitRecorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reasons...)
}

// tmuxExit is a real instance on a private tmux server, with a live controller,
// linked to an item session and wired to the lifecycle listener. Its program
// exits with the code written to release.
type tmuxExit struct {
	inst    *instance.Instance
	storage *session.Storage
	exits   *exitRecorder
	itemID  string
	release string
	socket  string
}

func newTmuxExit(t *testing.T) *tmuxExit {
	t.Helper()
	return newTmuxExitAs(t, "triage")
}

func newTmuxExitAs(t *testing.T, role string) *tmuxExit {
	t.Helper()
	return newTmuxExitIn(t, role, domain.BacklogStatusIdea)
}

func newTmuxExitIn(t *testing.T, role string, status domain.BacklogStatus) *tmuxExit {
	t.Helper()
	return newTmuxExitRunning(t, role, status, "")
}

// newTmuxExitRunning is newTmuxExitIn with a shell line run before the program waits.
func newTmuxExitRunning(t *testing.T, role string, status domain.BacklogStatus, prelude string) *tmuxExit {
	t.Helper()
	if testing.Short() {
		t.Skip("starts real tmux sessions")
	}
	server := testutil.CreateIsolatedTmuxServer(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "program.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n"+prelude+"\nn=0\nwhile [ -e \"$0\" ] && [ ! -s \"$1\" ] && [ $n -lt 2400 ]; do n=$((n+1)); sleep 0.05; done\nexit \"$(cat \"$1\")\"\n"), 0o755))
	release := filepath.Join(dir, "release")

	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	inst, err := instance.NewInstance(instance.InstanceOptions{
		Title:            "exit-" + uuid.NewString()[:8],
		Path:             dir,
		Program:          script + " " + release,
		SessionType:      domain.SessionTypeDirectory,
		TmuxPrefix:       "test_exit_",
		TmuxServerSocket: server.GetSocketName(),
	})
	require.NoError(t, err)

	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "exit reason", AcceptanceCriteria: `[]`, Priority: 1, Status: string(status),
	})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: inst.UUID, SessionRole: role})
	require.NoError(t, err)

	f := &tmuxExit{inst: inst, storage: storage, exits: &exitRecorder{}, itemID: item.ID, release: release, socket: server.GetSocketName()}
	require.NoError(t, inst.Start(true))
	t.Cleanup(func() { _ = inst.Destroy() })
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	require.NoError(t, inst.StartController())
	require.NotNil(t, inst.GetController())
	listener := NewBacklogLifecycleListener(storage)
	listener.SetEnabled(true)
	listener.WireToInstance(inst)
	inst.RegisterLifecycleListener(f.exits)
	return f
}

func (f *tmuxExit) exitProgram(t *testing.T, code string) {
	t.Helper()
	require.NoError(t, os.WriteFile(f.release, []byte(code), 0o600))
	require.NoError(t, wait.WaitForCondition(f.inst.Terminal().PaneProcessDead,
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "pane dead"}))
}

func (f *tmuxExit) row(t *testing.T) backlogdto.ItemSessionSummary {
	t.Helper()
	is, err := f.storage.GetItemSessionBySessionUUID(context.Background(), f.inst.UUID)
	require.NoError(t, err)
	return is
}

func (f *tmuxExit) waitRow(t *testing.T, description string, ok func(backlogdto.ItemSessionSummary) bool) {
	t.Helper()
	require.NoError(t, wait.WaitForCondition(func() bool { return ok(f.row(t)) },
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: description}))
}

func ended(is backlogdto.ItemSessionSummary) bool { return is.EndedAt != nil }

func TestRealTmux_should_RecordClean_When_ExitedProgramIsReaped(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	f.exitProgram(t, "0")

	require.NoError(t, f.inst.MarkExitedNormally())

	f.waitRow(t, "row ended", ended)
	assert.Equal(t, domain.EndReasonClean, f.row(t).EndReason)
	assert.Equal(t, []string{"dead-pane-exited-normally"}, f.exits.seen())
}

func TestRealTmux_should_EndCrashedAndReopen_When_CrashedSessionIsResumed(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	f.exitProgram(t, "3")

	require.NoError(t, f.inst.MarkCrashed("exit code 3"))

	f.waitRow(t, "row ended", ended)
	assert.Equal(t, domain.EndReasonCrash, f.row(t).EndReason)
	assert.Equal(t, domain.Crashed, f.inst.GetLifecycleStatus())

	require.NoError(t, os.Remove(f.release))
	require.NoError(t, f.inst.ResumeFromCrash(context.Background()))
	f.waitRow(t, "row reopened by the relaunch", func(is backlogdto.ItemSessionSummary) bool {
		return is.EndedAt == nil && is.EndReason == ""
	})
	require.NoError(t, wait.WaitForCondition(
		func() bool { return f.inst.Snapshot().Status == domain.Active && f.inst.GetController() != nil },
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "resumed"}))

	f.exitProgram(t, "0")
	require.NoError(t, f.inst.MarkExitedNormally())
	f.waitRow(t, "second exit recorded", ended)
	assert.Equal(t, domain.EndReasonClean, f.row(t).EndReason)
}

func TestRealTmux_should_ReopenTheRow_When_ExitedSessionIsRestartedInPlace(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	require.NoError(t, f.storage.UpdateItemSessionEndedWithReason(context.Background(), f.row(t).ID, time.Now(), domain.EndReasonCrash)) //nolint:silenttransition test

	require.NoError(t, f.inst.Restart(false, ""))

	f.waitRow(t, "row reopened", func(is backlogdto.ItemSessionSummary) bool { return is.EndedAt == nil })
}

func TestRealTmux_should_StaySilent_When_RecordedSessionIsKilled(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	require.NoError(t, f.storage.UpdateItemSessionEnded(context.Background(), f.row(t).ID, time.Now())) //nolint:silenttransition test

	require.NoError(t, f.inst.KillSession())

	assert.Never(t, func() bool { return len(f.exits.seen()) > 0 }, time.Second, 20*time.Millisecond, "our own kill is not an exit")
	assert.Equal(t, domain.EndReasonUnknown, f.row(t).EndReason)
}

func TestRealTmux_should_RecordKilled_When_PaneIsKilledOnPurpose(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)

	require.NoError(t, f.inst.KillSessionAs(domain.ExitReasonPaneKilled))

	f.waitRow(t, "row ended", ended)
	assert.Equal(t, domain.EndReasonKilled, f.row(t).EndReason)
	assert.Equal(t, domain.Stopped, f.inst.GetLifecycleStatus())
	assert.Equal(t, []string{domain.ExitReasonPaneKilled}, f.exits.seen())
}

// A finished agent that never reported is only picked up when hibernation ends its row.
func TestRealTmux_should_MoveTheItemToReview_When_WorkSessionHibernates(t *testing.T) {
	t.Parallel()
	f := newTmuxExitIn(t, instance.SessionRoleWork, domain.BacklogStatusInProgress)

	require.NoError(t, f.inst.Hibernate(context.Background()))

	require.NoError(t, wait.WaitForCondition(func() bool {
		item, err := f.storage.GetBacklogItem(context.Background(), f.itemID)
		return err == nil && item.Status == string(domain.BacklogStatusReview)
	}, wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "item in review"}))
	assert.Equal(t, domain.EndReasonKilled, f.row(t).EndReason)
	assert.Equal(t, []string{domain.ExitReasonHibernated}, f.exits.seen())
	assert.Equal(t, domain.Hibernated, f.inst.GetLifecycleStatus())
}

// A restart in place kills the pane on purpose: no exit, and a live controller after.
func TestRealTmux_should_KeepAControllerAndStaySilent_When_WorkspaceSwitchRestarts(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	before := f.inst.GetController()

	_, err := f.inst.SwitchWorkspace(instance.WorkspaceSwitchRequest{Type: instance.SwitchTypeRevision, Target: "unused"})

	require.NoError(t, err)
	require.NotNil(t, f.inst.GetController())
	assert.NotSame(t, before, f.inst.GetController())
	assert.Never(t, func() bool { return len(f.exits.seen()) > 0 }, 500*time.Millisecond, 20*time.Millisecond)
	assert.Nil(t, f.row(t).EndedAt)
}

// The old program outlives kill-session, so the pane-PID check still says "alive" during the
// restart. That once made the restart reuse the closed tmux handle and lose the controller.
func TestRealTmux_should_KeepAController_When_TheOldProgramOutlivesTheRestart(t *testing.T) {
	t.Parallel()
	f := newTmuxExitRunning(t, "triage", domain.BacklogStatusIdea, "trap '' HUP; : > \"$1.ready\"")
	require.NoError(t, wait.WaitForCondition(func() bool { _, err := os.Stat(f.release + ".ready"); return err == nil },
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "HUP trapped"}))

	_, err := f.inst.SwitchWorkspace(instance.WorkspaceSwitchRequest{Type: instance.SwitchTypeRevision, Target: "unused"})

	require.NoError(t, err)
	require.NotNil(t, f.inst.GetController())
}

// sessionName is the instance's tmux session on its private server.
func (f *tmuxExit) sessionName(t *testing.T) string {
	t.Helper()
	names, err := safeexec.CommandContext(context.Background(), tmux.Binary(), "-L", f.socket, "list-sessions", "-F", "#{session_name}").Output()
	require.NoError(t, err)
	var target string
	for _, name := range strings.Fields(string(names)) {
		if strings.HasPrefix(name, "test_exit_") {
			target = name
		}
	}
	require.NotEmpty(t, target)
	return target
}

// killFromOutside removes the tmux session behind the app's back, so only the PTY EOF reports it.
func (f *tmuxExit) killFromOutside(t *testing.T) {
	t.Helper()
	require.NoError(t, safeexec.CommandContext(context.Background(), tmux.Binary(), "-L", f.socket, "kill-session", "-t", f.sessionName(t)).Run())
}

func TestRealTmux_should_NotCallItACrash_When_OnlyThePTYEnds(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)

	f.killFromOutside(t)

	f.waitRow(t, "row ended", ended)
	assert.Equal(t, domain.EndReasonUnknown, f.row(t).EndReason)
	assert.Equal(t, []string{"pty-eof"}, f.exits.seen())
}

// The EOF leaves the controller registered: a later archive must not replay the exit, which
// would refine the reason to "killed" and run the review exit handling twice.
func TestRealTmux_should_AnnounceOneExit_When_ArchivedAfterThePTYEnded(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"triage", "review"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			f := newTmuxExitAs(t, role)
			f.killFromOutside(t)
			f.waitRow(t, "row ended", ended)
			require.NoError(t, wait.WaitForCondition(func() bool { return f.inst.Snapshot().Status == domain.Stopped },
				wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "stopped"}))

			require.NoError(t, f.inst.ArchiveWithStop(time.Now()))
			for range 2 {
				require.NoError(t, f.inst.KillSessionAs(domain.ExitReasonPaneKilled))
			}

			assert.Equal(t, []string{"pty-eof"}, f.exits.seen())
			assert.Equal(t, domain.EndReasonUnknown, f.row(t).EndReason)
		})
	}
}
