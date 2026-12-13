package mcp

import (
	"context"
	"errors"
	"fmt"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

var newToolNames = []string{mcpkit.ToolScheduleWake, mcpkit.ToolListWakes, mcpkit.ToolCancelWake, mcpkit.ToolRequestHelp, mcpkit.ToolAnswerHelp, mcpkit.ToolRequestOwnerAction}

// probeArgs satisfies every tool's argument validation, so a call that reaches
// the handler would act.
var probeArgs = map[string]any{
	"trigger_type": "at", "message": "m", "delay_minutes": float64(5), "wake_id": "w1",
	"peer": "human", "question": "q", "request_id": "r1", "answer": "a",
}

// refusesUnverified reports whether name's registered handler refuses a caller
// that only claims an identity (the forged-header case).
func refusesUnverified(t *testing.T, s *mcpserver.MCPServer, name string) bool {
	t.Helper()
	tool := s.GetTool(name)
	require.NotNil(t, tool, "tool %q must be registered", name)
	res, err := tool.Handler(mcpkit.WithSessionUUID(context.Background(), "claimed-b"), mcptest.MakeToolReq(probeArgs))
	require.NoError(t, err)
	return mcptest.ResultCode(mcptest.ParseResult(t, res)) == mcpkit.CodeIdentityUnverified
}

func TestRegistration_should_WrapEveryNewToolInTheIdentityGate(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	for _, name := range newToolNames {
		assert.True(t, refusesUnverified(t, r.server, name), "%s must be registered through withCallerIdentityGate", name)
	}
	assert.Zero(t, len(r.backend.scheduleCalls()), "no write")
	for _, name := range newToolNames {
		assert.EqualValues(t, 1, r.metrics.Value(wakes.MetricIdentityUnverified, name), name)
	}
}

func TestRegistration_should_DetectAToolRegisteredWithoutTheGate(t *testing.T) {
	t.Parallel()
	s := mcpserver.NewMCPServer("test", "0.0.0")
	s.AddTool(mcpgo.NewTool(mcpkit.ToolScheduleWake), func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return mcpkit.OkResult(map[string]any{"success": true}), nil
	})
	assert.False(t, refusesUnverified(t, s, mcpkit.ToolScheduleWake), "the probe must flag an unwrapped tool")
}

func TestRegisterIdentityGatedTools_should_RegisterAllFiveOnTheCoreServer(t *testing.T) {
	t.Parallel()
	storage, err := session.NewStorageWithRepository(session.NewTestEntRepository(t))
	require.NoError(t, err)
	core := NewCore(&mcptest.StubStore{}, nil, nil, storage, nil, nil, nil, nil, nil)
	for _, name := range newToolNames {
		assert.True(t, refusesUnverified(t, core, name), name)
	}
}

func TestIdentityGate_should_DenyRolesOutsideTheAllowlistAndCount(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	r.roles["rev"] = mcpkit.RoleReview
	calls := map[string]map[string]any{
		mcpkit.ToolScheduleWake: probeArgs, mcpkit.ToolCancelWake: probeArgs, mcpkit.ToolAnswerHelp: probeArgs,
		mcpkit.ToolListWakes: probeArgs, mcpkit.ToolRequestHelp: probeArgs,
	}
	for tool, args := range calls {
		m := r.call(as("rev"), tool, args)
		denied := tool == mcpkit.ToolScheduleWake || tool == mcpkit.ToolCancelWake || tool == mcpkit.ToolAnswerHelp
		assert.Equal(t, denied, mcptest.ResultCode(m) == mcpkit.ErrPermissionDenied, tool)
	}
	assert.EqualValues(t, 1, r.metrics.Value(wakes.MetricCallerGateDenied, mcpkit.ToolScheduleWake, "review"))
	for _, c := range r.backend.scheduleCalls() {
		_, answerWake := c.Spec.(domain.GuidanceAnsweredSpec)
		assert.True(t, answerWake, "only the allowed request_help scheduled anything; a denied schedule_wake wrote nothing")
	}
}

func TestRoleOfItemSession_should_MapHiddenRolesAndDefaultToWork(t *testing.T) {
	t.Parallel()
	assert.Equal(t, mcpkit.RoleTriage, mcpkit.RoleOfItemSession(instance.SessionRoleTriage))
	assert.Equal(t, mcpkit.RoleReview, mcpkit.RoleOfItemSession(instance.SessionRoleReview))
	assert.Equal(t, mcpkit.RoleDiagnose, mcpkit.RoleOfItemSession(instance.SessionRoleDiagnose))
	assert.Equal(t, mcpkit.RoleWork, mcpkit.RoleOfItemSession(instance.SessionRoleWork))
	assert.Equal(t, mcpkit.RoleWork, mcpkit.RoleOfItemSession(""))
}

func TestRoleLookupFrom_should_FailClosedOnTransientError_And_DefaultToWorkOnNotFound(t *testing.T) {
	t.Parallel()
	lookup := func(err error, role string) mcpkit.CallerRoleLookup {
		return mcpkit.RoleLookupFrom(func(context.Context, string) (backlogdto.ItemSessionSummary, error) {
			return backlogdto.ItemSessionSummary{Role: role}, err
		})
	}
	ctx := context.Background()
	assert.Equal(t, mcpkit.RoleWork, lookup(fmt.Errorf("%w: no link", domain.ErrNotFound), "")(ctx, "s"))
	assert.Equal(t, mcpkit.RoleReview, lookup(nil, instance.SessionRoleReview)(ctx, "s"))
	assert.Equal(t, mcpkit.RoleUnknown, lookup(errors.New("database is locked"), "")(ctx, "s"))
}

func TestIdentityGate_should_DenyEveryGatedTool_When_RoleIsUnknown(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	r.roles["w1"] = mcpkit.RoleUnknown
	for _, tool := range newToolNames {
		assert.Equal(t, mcpkit.ErrPermissionDenied, mcptest.ResultCode(r.call(as("w1"), tool, probeArgs)), tool)
	}
	assert.Empty(t, r.backend.scheduleCalls(), "a denied schedule_wake wrote nothing")
}

func TestWithCallerIdentityGate_should_PanicAtRegistration_When_ToolHasNoAllowlistRow(t *testing.T) {
	t.Parallel()
	assert.Panics(t, func() {
		mcpkit.WithCallerIdentityGate(&mcpkit.CallerIdentityGate{}, "some_new_tool", nil)
	})
}
