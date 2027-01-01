package services

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/approvalkit"
)

func ownerGateService(t *testing.T) *SessionService {
	t.Helper()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	fix.svc.ownerOnlyApprovals = func() bool { return true }
	return fix.svc
}

func pendingApproval(t *testing.T, svc *SessionService, id string) {
	t.Helper()
	// No rule matches "Probe", so reconciliation leaves the approval alone.
	require.NoError(t, svc.GetApprovalStore().Create(&approvalkit.PendingApproval{
		ID: id, SessionID: "s1", ToolName: "Probe", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute),
	}))
}

func upsert(ctx context.Context, svc *SessionService, id string, d sessionv1.AutoDecision) error {
	_, err := svc.UpsertApprovalRule(ctx, connect.NewRequest(&sessionv1.UpsertApprovalRuleRequest{
		Rule: &sessionv1.ApprovalRuleProto{Id: id, Name: id, ToolName: "Bash", Decision: d, Enabled: true},
	}))
	return err
}

func TestOwnerGate_should_RefuseAllowAndLoosening_When_TheCallerIsNotSignedIn(t *testing.T) {
	t.Parallel()
	svc := ownerGateService(t)
	ctx := context.Background()
	pendingApproval(t, svc, "a1")
	owner := middleware.ContextWithOwnerSession(ctx)
	require.NoError(t, upsert(owner, svc, "owner-rule", sessionv1.AutoDecision_AUTO_DECISION_DENY))

	refused := map[string]func() error{
		"allow": func() error {
			_, err := svc.ResolveApproval(ctx, connect.NewRequest(&sessionv1.ResolveApprovalRequest{ApprovalId: "a1", Decision: "allow"}))
			return err
		},
		"approve from a notification": func() error {
			_, err := svc.InvokeNotificationAction(ctx, connect.NewRequest(&sessionv1.InvokeNotificationActionRequest{
				ActionKind: sessionv1.ActionKind_ACTION_KIND_APPROVE, TargetKey: "a1",
			}))
			return err
		},
		"add an allow rule": func() error { return upsert(ctx, svc, "new", sessionv1.AutoDecision_AUTO_DECISION_ALLOW) },
		"change an existing rule": func() error {
			return upsert(ctx, svc, "owner-rule", sessionv1.AutoDecision_AUTO_DECISION_DENY)
		},
		"delete a rule": func() error {
			_, err := svc.DeleteApprovalRule(ctx, connect.NewRequest(&sessionv1.DeleteApprovalRuleRequest{Id: "owner-rule"}))
			return err
		},
		"import rules": func() error {
			_, err := svc.BulkUpsertRules(ctx, connect.NewRequest(&sessionv1.BulkUpsertRulesRequest{}))
			return err
		},
		"save rules to the config file": func() error {
			_, err := svc.SaveRulesToConfigFile(ctx, connect.NewRequest(&sessionv1.SaveRulesToConfigFileRequest{}))
			return err
		},
		"turn the flag off": func() error {
			_, err := svc.UpdateFeatureFlag(ctx, connect.NewRequest(&sessionv1.UpdateFeatureFlagRequest{Name: access.OwnerOnlyApprovalsFlag}))
			return err
		},
		"turn the CI guard off": func() error {
			_, err := svc.UpdateFeatureFlag(ctx, connect.NewRequest(&sessionv1.UpdateFeatureFlagRequest{Name: "review:block-approval-on-ci-failure"}))
			return err
		},
		"turn the hash check off": func() error {
			_, err := svc.UpdateFeatureFlag(ctx, connect.NewRequest(&sessionv1.UpdateFeatureFlagRequest{
				Name: "approval_sheet", Scope: "enforce_hash", Mutation: sessionv1.FlagMutation_FLAG_MUTATION_CLEAR_SCOPE,
			}))
			return err
		},
	}
	for _, name := range []string{"approval_delivery_check", "push_subscription_checks", "pane_write_gate", "mcp_rules_tighten_only",
		"approval_reviewer_restricted", "policy_input_protection", "session_hook_pinning", "auth_session_token_hashing", "setup_token_bootstrap_only"} {
		refused["turn off "+name] = func() error {
			_, err := svc.UpdateFeatureFlag(ctx, connect.NewRequest(&sessionv1.UpdateFeatureFlagRequest{Name: name}))
			return err
		}
	}
	for name, call := range refused {
		err := call()
		assert.True(t, middleware.IsOwnerSignInRequired(err), "%s: %v", name, err)
	}
	_, stillPending := svc.GetApprovalStore().Get("a1")
	assert.True(t, stillPending, "nothing was decided")
}

func TestOwnerGate_should_KeepDenyAndTighteningWorking_When_TheCallerIsNotSignedIn(t *testing.T) {
	t.Parallel()
	svc := ownerGateService(t)
	ctx := context.Background()
	pendingApproval(t, svc, "a1")

	_, err := svc.ResolveApproval(ctx, connect.NewRequest(&sessionv1.ResolveApprovalRequest{ApprovalId: "a1", Decision: "deny"}))

	require.NoError(t, err)
	require.NoError(t, upsert(ctx, svc, "stricter", sessionv1.AutoDecision_AUTO_DECISION_DENY))
	require.NoError(t, upsert(ctx, svc, "agent-1", sessionv1.AutoDecision_AUTO_DECISION_ESCALATE))
}

func TestOwnerGate_should_Allow_When_TheOwnerIsSignedInOrSlackVerifiedTheClick(t *testing.T) {
	t.Parallel()
	svc := ownerGateService(t)
	pendingApproval(t, svc, "a1")
	pendingApproval(t, svc, "a2")
	allow := func(id string) *connect.Request[sessionv1.ResolveApprovalRequest] {
		return connect.NewRequest(&sessionv1.ResolveApprovalRequest{ApprovalId: id, Decision: "allow"})
	}

	_, err := svc.ResolveApproval(middleware.ContextWithOwnerSession(context.Background()), allow("a1"))
	require.NoError(t, err)
	_, err = svc.SlackApprovals().ResolveApproval(context.Background(), allow("a2"))
	require.NoError(t, err)
}
