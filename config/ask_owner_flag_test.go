package config

import "testing"

func TestAskOwner_ShouldBeOffByDefaultAndRequireStages(t *testing.T) {
	t.Parallel()
	stages := []string{AskOwnerStageUI, AskOwnerStageEffects, AskOwnerStageTool, "stage:nope"}
	check := func(c *Config, want ...bool) {
		t.Helper()
		for i, s := range stages {
			if got := c.AskOwner(s); got != want[i] {
				t.Errorf("AskOwner(%s) = %v, want %v", s, got, want[i])
			}
		}
	}
	check(&Config{}, false, false, false, false)

	global := &Config{}
	global.ApplyFeatureFlag(AskOwnerFlag, true)
	check(global, true, false, true, false)

	scoped := &Config{}
	scoped.ApplyFeatureFlagScope(AskOwnerFlag, AskOwnerStageEffects, true)
	check(scoped, false, false, false, false)
	scoped.ApplyFeatureFlagScope(AskOwnerFlag, AskOwnerStageUI, true)
	check(scoped, true, true, false, false)
}
