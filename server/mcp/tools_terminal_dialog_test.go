package mcp

import (
	"context"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

const (
	dialogScreen = " Bash command\n\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n"
	promptScreen = "⏺ Done.\n\n>\n? for shortcuts\n"
)

// screenPM is recordingPM showing a fixed Claude pane.
type screenPM struct {
	recordingPM
	screen string
}

func (s *screenPM) CapturePaneContent() (string, error) { return s.screen, nil }

type waitingApprovals struct{ sessionID string }

func (w waitingApprovals) GetApprovalMetadataBySession(id string) []domain.ApprovalMetadata {
	if id != w.sessionID {
		return nil
	}
	return []domain.ApprovalMetadata{{ApprovalID: "a1", ToolName: "Bash"}}
}

func newDialogHarness(t *testing.T, screen string, approvalPending bool) (*terminalHandlers, *screenPM) {
	t.Helper()
	th, _ := newSubmitHarness(t)
	pm := &screenPM{screen: screen}
	inst := instance.NewStartedInstanceForTest(t, "submit-s1", pm)
	inst.Program = "claude"
	inst.SetDialogGate(func() bool { return true })
	if approvalPending {
		mgr := statusmgr.NewInstanceStatusManager()
		mgr.SetApprovalProvider(waitingApprovals{sessionID: "submit-s1"})
		inst.SetStatusManager(mgr)
	}
	th.store = &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	return th, pm
}

type toolCall func(*terminalHandlers, context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)

var freeformTools = map[string]struct {
	call toolCall
	args map[string]interface{}
}{
	"write_to_session":          {(*terminalHandlers).writeToSession, map[string]interface{}{"input": "1"}},
	"write_to_session no enter": {(*terminalHandlers).writeToSession, map[string]interface{}{"input": "1", "press_enter": false}},
	"run_command":               {(*terminalHandlers).runCommand, map[string]interface{}{"command": "1", "timeout_seconds": float64(1)}},
	"steer_session":             {(*terminalHandlers).steerSession, map[string]interface{}{"message": "1"}},
	"send_control D":            {(*terminalHandlers).sendControl, map[string]interface{}{"key": "D"}},
}

func TestAgentWrites_should_TypeNothing_When_APermissionDialogMayBeWaiting(t *testing.T) {
	t.Parallel()
	for state, c := range map[string]struct {
		screen  string
		pending bool
	}{
		"dialog on screen":          {screen: dialogScreen},
		"hook approval pending":     {screen: promptScreen, pending: true},
		"unrecognised claude panel": {screen: "Apply this change?\n  Yes\n  No\n"},
	} {
		for name, tool := range freeformTools {
			t.Run(state+"/"+name, func(t *testing.T) {
				t.Parallel()
				th, pm := newDialogHarness(t, c.screen, c.pending)
				args := map[string]interface{}{"session_id": "submit-s1"}
				for k, v := range tool.args {
					args[k] = v
				}

				res, err := tool.call(th, context.Background(), mcptest.MakeToolReq(args))

				require.NoError(t, err)
				assert.Contains(t, mcptest.ToolText(t, res), "DIALOG_PENDING")
				assert.Empty(t, pm.writes())
			})
		}
	}
}

func TestSendControl_should_StillSendCtrlC_When_ADialogIsWaiting(t *testing.T) {
	t.Parallel()
	th, pm := newDialogHarness(t, dialogScreen, true)

	res, err := th.sendControl(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "submit-s1", "key": "C",
	}))

	require.NoError(t, err)
	assert.Equal(t, true, mcptest.ParseResult(t, res)["success"])
	assert.Equal(t, []string{"\x03"}, pm.writes())
}

func TestAgentWrites_should_TypeAsBefore_When_TheGateIsOff(t *testing.T) {
	t.Parallel()
	th, pm := newDialogHarness(t, dialogScreen, true)
	inst, refused := th.findInstance("submit-s1")
	require.Nil(t, refused)
	inst.SetDialogGate(func() bool { return false })

	res, err := th.writeToSession(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "submit-s1", "input": "1", "press_enter": false,
	}))

	require.NoError(t, err)
	assert.Equal(t, true, mcptest.ParseResult(t, res)["success"])
	assert.Equal(t, []string{"1"}, pm.writes())
}
