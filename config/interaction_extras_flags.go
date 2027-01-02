package config

import "slices"

// Rollout flags for the composer extras, notification preferences, review tools and schedule
// controls. All default off; each scope is one feature.
const (
	ComposerExtrasFlag    = "composer_extras"
	NotificationPrefsFlag = "notification_prefs"
	ReviewToolsFlag       = "review_tools"
	ScheduleControlsFlag  = "schedule_controls"
)

const (
	// ComposerExtrasScopeSwitches changes a running agent's model or mode.
	ComposerExtrasScopeSwitches = "switches"
	// ReviewToolsScopeBatch decides several approvals in one action.
	ReviewToolsScopeBatch = "batch"
)

// ComposerExtrasScopes lists every scope composer_extras accepts.
func ComposerExtrasScopes() []string {
	return []string{"recall", "attach", "files", "commands", "meter", ComposerExtrasScopeSwitches}
}

// NotificationPrefsScopes lists every scope notification_prefs accepts.
func NotificationPrefsScopes() []string {
	return []string{"events", "quiet", "mute", "brief"}
}

// ReviewToolsScopes lists every scope review_tools accepts.
func ReviewToolsScopes() []string {
	return []string{"journal", "replay", ReviewToolsScopeBatch}
}

// ScheduleControlsScopes lists every scope schedule_controls accepts.
func ScheduleControlsScopes() []string {
	return []string{"policies", "upcoming", "loop"}
}

// ExtraFeature reports whether one scope of the four flags above is in effect: its own value,
// else the flag's global value. composer_extras:switches and review_tools:batch are switched on
// by name only. Any other flag or scope is off.
func (c *Config) ExtraFeature(flag, scope string) bool {
	var scopes []string
	switch flag {
	case ComposerExtrasFlag:
		scopes = ComposerExtrasScopes()
	case NotificationPrefsFlag:
		scopes = NotificationPrefsScopes()
	case ReviewToolsFlag:
		scopes = ReviewToolsScopes()
	case ScheduleControlsFlag:
		scopes = ScheduleControlsScopes()
	}
	if !slices.Contains(scopes, scope) {
		return false
	}
	if (flag == ComposerExtrasFlag && scope == ComposerExtrasScopeSwitches) ||
		(flag == ReviewToolsFlag && scope == ReviewToolsScopeBatch) {
		return c.flagScopeByName(flag, scope)
	}
	return c.GetFeatureFlagScoped(flag, scope, false)
}
