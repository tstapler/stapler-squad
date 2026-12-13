package services

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// Story 5.2 unary guards: a hidden (background) session is read-only for the UI
// write RPCs; a visible one is unchanged.

func requireReadOnlyRefusal(t *testing.T, err error, what string) {
	t.Helper()
	require.Error(t, err, what)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), what)
	assert.Contains(t, err.Error(), "read-only", what)
}

// T-RO-14
func TestWriteToSession_ShouldReturnFailedPreconditionWhenHiddenAndSucceedWhenVisible(t *testing.T) {
	e := newSteerEnv(t)
	hidden := e.addSession("wts-hidden", true, "")
	visible := e.addSession("wts-visible", false, "")
	ts := newLeaseTerminalService(t, hidden.inst, visible.inst)
	ts.SetGuardsFlag(e.fix.svc.guards)

	_, err := ts.WriteToSession(context.Background(), writeToSessionReq("wts-hidden"))
	requireReadOnlyRefusal(t, err, "hidden")
	assert.Empty(t, hidden.pm.writes())
	writelease.AssertLeaseFree(t, hidden.inst)

	_, err = ts.WriteToSession(context.Background(), writeToSessionReq("wts-visible"))
	require.NoError(t, err)
	assert.Equal(t, []string{"ls", writelease.EnterKeySequence}, visible.pm.writes())
}

// T-RO-13
func TestRestartSessionAndShell_ShouldReturnFailedPrecondition_WhenHiddenAndInternalCallersUnaffected(t *testing.T) {
	fix := setupShellsFixture(t)
	hidden := instance.NewWithData(fields.Data{
		Title: "restart-hidden", Path: "/tmp/test", Status: domain.Paused, Program: "claude",
		Hidden: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	require.NoError(t, fix.storage.AddInstance(hidden))
	loaded, err := fix.storage.LoadInstances()
	require.NoError(t, err)
	for _, li := range loaded {
		if li.Title == "restart-hidden" {
			svctest.AddInstanceToPoller(fix.poller, li)
		}
	}
	require.True(t, fix.svc.FindLiveInstance("restart-hidden").Snapshot().Hidden)

	_, err = fix.svc.RestartSession(context.Background(), connect.NewRequest(&sessionv1.RestartSessionRequest{Id: "restart-hidden"}))
	requireReadOnlyRefusal(t, err, "RestartSession")

	_, err = fix.svc.RestartShell(context.Background(), connect.NewRequest(&sessionv1.RestartShellRequest{SessionId: "restart-hidden", ShellId: "sh-1"}))
	requireReadOnlyRefusal(t, err, "RestartShell")

	_, err = fix.svc.SpawnShell(context.Background(), connect.NewRequest(&sessionv1.SpawnShellRequest{SessionId: "restart-hidden", Command: "id"}))
	requireReadOnlyRefusal(t, err, "SpawnShell")
}

// T-RO-40
func TestSwitchWorkspace_ShouldReturnFailedPreconditionWithZeroWritesZeroCheckpointsAndZeroInFlightEntriesForAHiddenTargetForEveryType_WhenDirectoryRevisionOrWorktreeSwitchIsRequested(t *testing.T) {
	e := newSteerEnv(t)
	hidden := e.addSession("switch-hidden", true, "")
	// Paused, so the visible switch takes no checkpoint through the fake pane.
	e.addSession("switch-visible", false, "", func(i *instance.Instance) { i.Status = domain.Paused })

	types := map[string]sessionv1.WorkspaceSwitchType{
		"directory": sessionv1.WorkspaceSwitchType_WORKSPACE_SWITCH_TYPE_DIRECTORY,
		"revision":  sessionv1.WorkspaceSwitchType_WORKSPACE_SWITCH_TYPE_REVISION,
		"worktree":  sessionv1.WorkspaceSwitchType_WORKSPACE_SWITCH_TYPE_WORKTREE,
	}
	for name, st := range types {
		// A pre-existing in-flight entry would answer Unavailable if the guard ran
		// after the in-flight store; the guard must come first.
		e.fix.svc.workspaceSvc.InFlightSwitchesForTest().Store("switch-hidden", true)
		_, err := e.fix.svc.SwitchWorkspace(context.Background(), connect.NewRequest(&sessionv1.SwitchWorkspaceRequest{
			Id: "switch-hidden", Target: "/elsewhere", SwitchType: st,
		}))
		requireReadOnlyRefusal(t, err, name)
		_, stillThere := e.fix.svc.workspaceSvc.InFlightSwitchesForTest().Load("switch-hidden")
		assert.True(t, stillThere, "%s: the guard must not touch the in-flight map", name)
		e.fix.svc.workspaceSvc.InFlightSwitchesForTest().Delete("switch-hidden")
	}
	assert.Empty(t, hidden.pm.writes(), "no cd marker typed into the pane")
	assert.Empty(t, hidden.inst.Checkpoints, "no pre-switch checkpoint")

	resp, err := e.fix.svc.SwitchWorkspace(context.Background(), connect.NewRequest(&sessionv1.SwitchWorkspaceRequest{
		Id: "switch-visible", Target: "/elsewhere", SwitchType: sessionv1.WorkspaceSwitchType_WORKSPACE_SWITCH_TYPE_DIRECTORY,
	}))
	if err != nil {
		assert.NotContains(t, err.Error(), "read-only", "a visible target is not refused by the guard")
	} else {
		require.NotNil(t, resp)
	}
}

// T-RO-47
func TestUpdateSession_ShouldReturnFailedPreconditionWithZeroRestartsZeroMarkersAndNoMutation_WhenAHiddenActiveTargetChangesAutoApproveOrProgram(t *testing.T) {
	e := newSteerEnv(t)
	hidden := e.addSession("restart-fields", true, "")
	hidden.inst.AutoApprove = false
	title := "renamed"
	yes, no := true, false
	aider := "aider"

	cases := map[string]*sessionv1.UpdateSessionRequest{
		"auto_approve":         {Id: "restart-fields", AutoApprove: &yes},
		"program":              {Id: "restart-fields", Program: &aider},
		"auto_approve + title": {Id: "restart-fields", AutoApprove: &yes, Title: &title},
		"autonomous_mode":      {Id: "restart-fields", AutonomousMode: &yes},
	}
	for name, r := range cases {
		_, err := e.fix.svc.UpdateSession(context.Background(), connect.NewRequest(r))
		require.Error(t, err, name)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), name)
	}
	assert.Equal(t, "restart-fields", hidden.inst.Title, "the whole request is rejected")
	assert.False(t, hidden.inst.AutoApprove)
	assert.Equal(t, "claude", hidden.inst.Program)
	assert.Empty(t, hidden.pm.writes(), "no restart marker typed into the pane")

	// An unchanged value restarts nothing, so it is not refused.
	_, err := e.fix.svc.UpdateSession(context.Background(), connect.NewRequest(&sessionv1.UpdateSessionRequest{
		Id: "restart-fields", AutoApprove: &no,
	}))
	require.NoError(t, err)
}

// T-RO-32
func TestGuardsFlag_ShouldBeAnInjectedInterfaceNotABoolAndFailClosed_WhenConfigUnreadable(t *testing.T) {
	hidden := instance.NewStartedInstanceForTest(t, "flag-hidden", &steerRecordingPM{})
	hidden.Hidden = true
	visible := instance.NewStartedInstanceForTest(t, "flag-visible", &steerRecordingPM{})

	assert.Equal(t, access.TerminalReadOnly, access.AccessForUnary(nil, nil))
	assert.Equal(t, access.TerminalReadOnly, access.AccessForUnary(hidden, nil), "no flag injected: guards on")
	var typedNil *access.UnaryGuardsFlag
	assert.Equal(t, access.TerminalReadOnly, access.AccessForUnary(hidden, typedNil), "a nil flag value is on")
	assert.Equal(t, access.TerminalReadWrite, access.AccessForUnary(visible, nil))

	flag := &access.UnaryGuardsFlag{}
	assert.True(t, flag.GuardsEnabled(), "the zero value is on")
	assert.Equal(t, access.TerminalReadOnly, access.AccessForUnary(hidden, flag))
	flag.SetEnabled(false)
	assert.Equal(t, access.TerminalReadWrite, access.AccessForUnary(hidden, flag), "off lets a hidden target through")
	flag.SetEnabled(true)
	assert.Equal(t, access.TerminalReadOnly, access.AccessForUnary(hidden, flag))
}

// ClearTerminalStatusIfLive guard row (same guard as RestartSession, T-RO-13).
func TestClearTerminalStatusIfLive_ShouldRefuseHiddenAndReviveVisible(t *testing.T) {
	t.Parallel()
	hidden := instance.NewHotRestorableInstanceForTest(t, "clear-hidden", domain.Failed)
	instance.SetHiddenForTest(t, hidden, true)
	visible := instance.NewHotRestorableInstanceForTest(t, "clear-visible", domain.Failed)
	svc := newClearTerminalService(hidden, visible)

	_, err := svc.ClearTerminalStatusIfLive(context.Background(), connect.NewRequest(&sessionv1.ClearTerminalStatusIfLiveRequest{SessionIds: []string{"clear-hidden"}}))
	requireReadOnlyRefusal(t, err, "ClearTerminalStatusIfLive")
	assert.Equal(t, domain.Failed, hidden.GetLifecycleStatus())

	_, err = svc.ClearTerminalStatusIfLive(context.Background(), connect.NewRequest(&sessionv1.ClearTerminalStatusIfLiveRequest{SessionIds: []string{"clear-visible"}}))
	require.NoError(t, err)
	assert.Equal(t, domain.Active, visible.GetLifecycleStatus())
}
