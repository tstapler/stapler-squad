package services

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
)

// Owner checks for allow decisions and loosening, applied at the RPC boundary.

// SlackApprovals resolves approvals for signature-verified Slack clicks, which carry no
// browser sign-in.
func (s *SessionService) SlackApprovals() *approvals.ApprovalService { return s.approvalSvc }

// requireOwnerToLoosen refuses anyone but the signed-in owner while approval_owner_only is on.
func (s *SessionService) requireOwnerToLoosen(ctx context.Context, what string) error {
	enabled := access.OwnerOnlyApprovals
	if s.ownerOnlyApprovals != nil {
		enabled = s.ownerOnlyApprovals
	}
	if !enabled() {
		return nil
	}
	if err := middleware.RequireOwner(ctx); err != nil {
		log.Warn("refused: owner sign-in required", "action", what)
		return err
	}
	return nil
}

// onlyTightens reports whether req adds a new rule that cannot widen what is allowed.
func (s *SessionService) onlyTightens(ctx context.Context, rule *sessionv1.ApprovalRuleProto) bool {
	switch {
	case rule.GetDecision() == sessionv1.AutoDecision_AUTO_DECISION_DENY:
	case rule.GetDecision() == sessionv1.AutoDecision_AUTO_DECISION_ESCALATE &&
		strings.HasPrefix(rule.GetId(), classifier.AgentRuleIDPrefix):
	default:
		return false
	}
	resp, err := s.rulesSvc.ListApprovalRules(ctx, connect.NewRequest(&sessionv1.ListApprovalRulesRequest{}))
	return err == nil && !slices.ContainsFunc(resp.Msg.GetRules(), func(r *sessionv1.ApprovalRuleProto) bool {
		return r.GetId() == rule.GetId()
	})
}

// authorizeFlagChange reserves the owner flag itself for the owner, and with it on, switching
// off any of the other protections.
func (s *SessionService) authorizeFlagChange(ctx context.Context, req *sessionv1.UpdateFeatureFlagRequest) error {
	enabling := req.GetMutation() == sessionv1.FlagMutation_FLAG_MUTATION_SET_ENABLED ||
		(req.GetMutation() == sessionv1.FlagMutation_FLAG_MUTATION_UNSPECIFIED && req.GetEnabled())
	switch req.GetName() {
	case access.OwnerOnlyApprovalsFlag:
		return middleware.RequireOwner(ctx)
	case flagsvc.BlockApprovalOnCIFailureFlagName, config.FlagApprovalDeliveryCheck, config.FlagPushSubscriptionChecks,
		config.FlagPaneWriteGate, config.FlagMCPRulesTightenOnly, config.FlagApprovalReviewerRestricted,
		config.FlagPolicyInputProtection, config.FlagSessionHookPinning, config.FlagSessionTokenHashing, config.FlagSetupTokenBootstrap:
		if !enabling {
			return s.requireOwnerToLoosen(ctx, "disable "+req.GetName())
		}
	case config.ApprovalSheetFlag:
		if !enabling && req.GetScope() == config.ApprovalSheetScopeEnforceHash {
			return s.requireOwnerToLoosen(ctx, "disable approval_sheet enforce_hash")
		}
	}
	return nil
}
