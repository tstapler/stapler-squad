package flagsvc

import (
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
)

func awayLoopFlagSpecs() []featureflags.Spec {
	return []featureflags.Spec{
		{
			Name:        config.ApprovalSheetFlag,
			Description: "Approval sheet: show the whole tool call in an in-app sheet that an approval push opens. Scopes: push:deny (a Deny button on the push; needs the flag on) and enforce_hash (an allow must name the content that was shown; switch on by name, the global value never turns it on). Applies at once. Default: off.",
			Scopes:      config.ApprovalSheetScopes(),
		},
		{
			Name:        config.PushPolicyFlag,
			Description: "Push policy: per-device choice of when to push, and a count on the installed app icon. Applies at once; global only. Default: off.",
		},
		{
			Name:        config.ComposerFlag,
			Description: "Composer: message a busy session through an editable queue. Stages: stage:ui, then stage:dispatch (queued messages are typed at an idle prompt), then stage:send_now and stage:interrupt (switch on by name, the global value never turns them on). Off stops releases; queued messages stay listed and can be cancelled. Applies at once. Default: off.",
			Scopes:      config.ComposerScopes(),
		},
		{
			Name:        config.SessionChatFlag,
			Description: "Session chat: a Chat tab showing a Claude session's conversation, including tool calls. Applies at once; global only. Default: off.",
		},
	}
}

func interactionExtrasFlagSpecs() []featureflags.Spec {
	return []featureflags.Spec{
		{
			Name:        config.ComposerExtrasFlag,
			Description: "Composer extras. Scopes: recall, attach, files, commands, meter, and switches (model and mode changes; switch on by name, the global value never turns it on). Applies at once. Default: off.",
			Scopes:      config.ComposerExtrasScopes(),
		},
		{
			Name:        config.NotificationPrefsFlag,
			Description: "Notification preferences. Scopes: events, quiet, mute, brief. Off ignores saved preferences. Applies at once. Default: off.",
			Scopes:      config.NotificationPrefsScopes(),
		},
		{
			Name:        config.ReviewToolsFlag,
			Description: "Review tools. Scopes: journal, replay, and batch (decide several read-only approvals at once; switch on by name, the global value never turns it on). Applies at once. Default: off.",
			Scopes:      config.ReviewToolsScopes(),
		},
		{
			Name:        config.ScheduleControlsFlag,
			Description: "Schedule controls. Scopes: policies, upcoming, loop. Off ignores saved policies. Applies at once. Default: off.",
			Scopes:      config.ScheduleControlsScopes(),
		},
	}
}

// AwayLoopFlagAuditPolicies audits the away-loop and interaction-extras flags like the
// notification-actions flags: turning one on is audit-fsynced and refused while the sink is down.
func AwayLoopFlagAuditPolicies() map[string]featureflags.FlagAuditPolicy {
	policies := map[string]featureflags.FlagAuditPolicy{}
	for _, spec := range append(awayLoopFlagSpecs(), interactionExtrasFlagSpecs()...) {
		policies[spec.Name] = notificationActionsFlagAuditPolicy
	}
	return policies
}
