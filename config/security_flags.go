package config

// Flags for the approval, push and agent-write protections. All default off and are read live.
const (
	FlagApprovalDeliveryCheck  = "approval_delivery_check"
	FlagPushSubscriptionChecks = "push_subscription_checks"
	FlagPaneWriteGate          = "pane_write_gate"
	FlagMCPRulesTightenOnly    = "mcp_rules_tighten_only"
	FlagApprovalOwnerOnly      = "approval_owner_only"
	// FlagApprovalReviewerRestricted runs the autonomous approval reviewer without tools.
	FlagApprovalReviewerRestricted = "approval_reviewer_restricted"
)

// FlagOn reads a feature flag from the current config file.
func FlagOn(name string) bool { return LoadConfig().GetFeatureFlag(name) }
