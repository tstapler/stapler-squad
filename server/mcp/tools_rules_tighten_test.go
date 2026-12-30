package mcp

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
)

// ownerRule seeds a rule the way the web UI does.
func ownerRule(t *testing.T, h *rulesHandlers, id string, decision sessionv1.AutoDecision) {
	t.Helper()
	_, err := h.svc.UpsertApprovalRule(context.Background(), connect.NewRequest(&sessionv1.UpsertApprovalRuleRequest{
		Rule: &sessionv1.ApprovalRuleProto{Id: id, Name: id, ToolName: "Bash", Decision: decision, Priority: 5, Enabled: true},
	}))
	require.NoError(t, err)
}

func rulesByID(t *testing.T, h *rulesHandlers) map[string]*sessionv1.ApprovalRuleProto {
	t.Helper()
	resp, err := h.svc.ListApprovalRules(context.Background(), connect.NewRequest(&sessionv1.ListApprovalRulesRequest{}))
	require.NoError(t, err)
	out := map[string]*sessionv1.ApprovalRuleProto{}
	for _, r := range resp.Msg.GetRules() {
		out[r.GetId()] = r
	}
	return out
}

func TestMCPRuleTools_should_Refuse_When_TheCallWouldLoosenProtections(t *testing.T) {
	t.Parallel()
	h := newTestRulesHandlers(t)
	h.tightening = func() bool { return true }
	ownerRule(t, h, "owner-deny", sessionv1.AutoDecision_AUTO_DECISION_DENY)
	before := len(rulesByID(t, h))

	for name, args := range map[string]map[string]interface{}{
		"new allow rule":                {"name": "allow all", "tool_pattern": ".*", "decision": "auto_allow"},
		"new allow rule with chosen id": {"id": "mine", "name": "allow all", "decision": "auto_allow"},
		"turn a deny into an allow":     {"id": "owner-deny", "name": "x", "tool_name": "Bash", "decision": "auto_allow"},
		"disable a deny":                {"id": "owner-deny", "name": "x", "decision": "auto_deny", "enabled": false},
		"replace a seed rule":           {"id": "seed-deny-env-write", "name": "x", "decision": "escalate"},
	} {
		res, err := h.upsertApprovalRule(context.Background(), mcptest.MakeToolReq(args))
		require.NoError(t, err)
		assert.Equal(t, false, mcptest.ParseResult(t, res)["success"], name)
	}
	res, err := h.deleteApprovalRule(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"id": "owner-deny"}))
	require.NoError(t, err)
	assert.Equal(t, false, mcptest.ParseResult(t, res)["success"], "delete")

	after := rulesByID(t, h)
	assert.Len(t, after, before)
	require.Contains(t, after, "owner-deny")
	assert.Equal(t, sessionv1.AutoDecision_AUTO_DECISION_DENY, after["owner-deny"].GetDecision())
	assert.True(t, after["owner-deny"].GetEnabled())
}

func TestMCPRuleTools_should_AddARule_When_ItOnlyTightens(t *testing.T) {
	t.Parallel()
	h := newTestRulesHandlers(t)
	h.tightening = func() bool { return true }

	for _, decision := range []string{"auto_deny", "escalate"} {
		res, err := h.upsertApprovalRule(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
			"name": "stricter " + decision, "tool_name": "Bash", "decision": decision,
		}))
		require.NoError(t, err)
		m := mcptest.ParseResult(t, res)
		assert.Equal(t, true, m["success"], decision)
		assert.Equal(t, true, m["created"], decision)
	}
}

func TestMCPRuleTools_should_BehaveAsBefore_When_TighteningIsOff(t *testing.T) {
	t.Parallel()
	h := newTestRulesHandlers(t)
	h.tightening = func() bool { return false }

	res, err := h.upsertApprovalRule(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"id": "mine", "name": "allow git", "tool_name": "Bash", "decision": "auto_allow",
	}))
	require.NoError(t, err)
	assert.Equal(t, true, mcptest.ParseResult(t, res)["success"])

	res, err = h.deleteApprovalRule(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"id": "mine"}))
	require.NoError(t, err)
	assert.Equal(t, true, mcptest.ParseResult(t, res)["success"])
}
