package config

import "slices"

// Rollout flags for the away-from-desk loop, the composer and the chat tab. All default off.
const (
	ApprovalSheetFlag = "approval_sheet"
	PushPolicyFlag    = "push_policy"
	ComposerFlag      = "composer"
	SessionChatFlag   = "session_chat"
)

const (
	// ApprovalSheetScopeEnforceHash refuses an allow that does not name the shown content.
	ApprovalSheetScopeEnforceHash = "enforce_hash"
	// ApprovalSheetScopePushDeny offers Deny on an approval push.
	ApprovalSheetScopePushDeny = "push:deny"

	ComposerStageUI        = "stage:ui"
	ComposerStageDispatch  = "stage:dispatch"
	ComposerStageSendNow   = "stage:send_now"
	ComposerStageInterrupt = "stage:interrupt"
)

// ApprovalSheetScopes lists every scope approval_sheet accepts.
func ApprovalSheetScopes() []string {
	return []string{ApprovalSheetScopeEnforceHash, ApprovalSheetScopePushDeny}
}

// ComposerScopes lists every scope composer accepts.
func ComposerScopes() []string {
	return []string{ComposerStageUI, ComposerStageDispatch, ComposerStageSendNow, ComposerStageInterrupt}
}

// ApprovalSheet reports whether a scope of approval_sheet is in effect. push:deny needs the
// flag itself on. enforce_hash is switched on by name only.
func (c *Config) ApprovalSheet(scope string) bool {
	switch scope {
	case ApprovalSheetScopeEnforceHash:
		return c.flagScopeByName(ApprovalSheetFlag, scope)
	case ApprovalSheetScopePushDeny:
		return c.GetFeatureFlag(ApprovalSheetFlag) && c.GetFeatureFlagScoped(ApprovalSheetFlag, scope, false)
	default:
		return false
	}
}

// Composer reports whether a composer stage is in effect. Dispatch needs the UI stage;
// send_now and interrupt need dispatch and are switched on by name only.
func (c *Config) Composer(stage string) bool {
	if !c.GetFeatureFlagScoped(ComposerFlag, ComposerStageUI, false) {
		return false
	}
	if stage == ComposerStageUI {
		return true
	}
	if !slices.Contains(ComposerScopes(), stage) || !c.GetFeatureFlagScoped(ComposerFlag, ComposerStageDispatch, false) {
		return false
	}
	return stage == ComposerStageDispatch || c.flagScopeByName(ComposerFlag, stage)
}

// flagScopeByName ignores the flag's global value: only the scope's own override counts.
func (c *Config) flagScopeByName(name, scope string) bool {
	on, explicit := c.GetFeatureFlagScopedOverride(name, scope)
	return explicit && on
}
