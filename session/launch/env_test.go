package launch

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
)

// A plain claude launch with no custom program or session env vars must not grow --settings.
func TestClaudeSettingsEnvOverrideArgs_EmptyWhenNoEnvVars(t *testing.T) {
	envtest.NewIsolatedStateDir(t)

	_, _, ok := claudeSettingsEnvOverrideArgs(Input{ConfiguredProgram: "claude"})

	assert.False(t, ok)
}

// Regression for GitHub issue #852: a custom program's env vars must also be injected via
// --settings, because ~/.claude/settings.json's `env` block overrides an inherited env var.
func TestClaudeSettingsEnvOverrideArgs_CarriesResolvedEnvVars(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	cfg := config.LoadConfig()
	cfg.SessionDefaults.Programs = []config.ProgramConfig{{
		ID:      "netflix-model-gateway",
		Command: "claude",
		Env:     map[string]string{"ANTHROPIC_BASE_URL": "http://127.0.0.1:47000"},
	}}
	require.NoError(t, config.SaveConfig(cfg))

	flag, val, ok := claudeSettingsEnvOverrideArgs(Input{ConfiguredProgram: "netflix-model-gateway"})

	require.True(t, ok)
	require.Equal(t, "--settings", flag.Name())
	var payload struct {
		Env map[string]string `json:"env"`
	}
	require.NoError(t, json.Unmarshal([]byte(val), &payload))
	assert.Equal(t, "http://127.0.0.1:47000", payload.Env["ANTHROPIC_BASE_URL"])
}
