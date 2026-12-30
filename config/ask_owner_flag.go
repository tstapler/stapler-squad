package config

// AskOwnerFlag rolls out batched questions (ask_owner). Scopes are the stages.
const AskOwnerFlag = "ask_owner"

const (
	// AskOwnerStageUI shows the Review Queue's "Needs you" group.
	AskOwnerStageUI = "stage:ui"
	// AskOwnerStageEffects applies waive, approve and close answers.
	AskOwnerStageEffects = "stage:effects"
	// AskOwnerStageTool offers the agent tool and its prompt text.
	AskOwnerStageTool = "stage:tool"
)

// AskOwnerScopes lists every scope the flag accepts.
func AskOwnerScopes() []string {
	return []string{AskOwnerStageUI, AskOwnerStageEffects, AskOwnerStageTool}
}

// AskOwner reports whether a stage is effective. Every stage needs stage:ui.
// stage:effects is never inherited from the global value: it applies owner-only
// actions, so it has to be switched on by name.
func (c *Config) AskOwner(stage string) bool {
	if !c.GetFeatureFlagScoped(AskOwnerFlag, AskOwnerStageUI, false) {
		return false
	}
	switch stage {
	case AskOwnerStageUI:
		return true
	case AskOwnerStageTool:
		return c.GetFeatureFlagScoped(AskOwnerFlag, stage, false)
	case AskOwnerStageEffects:
		on, explicit := c.GetFeatureFlagScopedOverride(AskOwnerFlag, stage)
		return explicit && on
	default:
		return false
	}
}

// AskOwner is Config.AskOwner over the live config.
func AskOwner(stage string) bool { return LoadConfig().AskOwner(stage) }
