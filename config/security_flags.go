package config

// Flags for the approval, push, agent-write and sign-in protections. All default off and are
// read live, except auth_session_token_hashing, which is read at server start.
const (
	FlagApprovalDeliveryCheck  = "approval_delivery_check"
	FlagPushSubscriptionChecks = "push_subscription_checks"
	FlagPaneWriteGate          = "pane_write_gate"
	FlagMCPRulesTightenOnly    = "mcp_rules_tighten_only"
	FlagApprovalOwnerOnly      = "approval_owner_only"
	// FlagApprovalReviewerRestricted runs the autonomous approval reviewer without tools.
	FlagApprovalReviewerRestricted = "approval_reviewer_restricted"
	// FlagPolicyInputProtection keeps tool calls that touch policy inputs or credentials for a person.
	FlagPolicyInputProtection = "policy_input_protection"
	// FlagSessionHookPinning passes launched claude sessions their hook through --settings.
	FlagSessionHookPinning  = "session_hook_pinning"
	FlagSessionTokenHashing = "auth_session_token_hashing"
	FlagSetupTokenBootstrap = "setup_token_bootstrap_only"
)

// FlagOn reads a feature flag from the current config file.
func FlagOn(name string) bool { return LoadConfig().GetFeatureFlag(name) }
