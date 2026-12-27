package launch

import (
	"encoding/json"
	"fmt"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

// ResolveEnvVars returns program's custom-program env vars overlaid with own (own wins on a
// key collision). ExtraEnv and claude's --settings override share it, so both injection paths
// always agree on the same resolved set.
func ResolveEnvVars(program string, own map[string]string) map[string]string {
	envVars := make(map[string]string)
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		for k, v := range res.EnvVars {
			envVars[k] = v
		}
	}
	for k, v := range own {
		envVars[k] = v
	}
	return envVars
}

// SessionEnv returns the pair that marks a process as belonging to a session, if it has a UUID.
func SessionEnv(sessionUUID string) []string {
	if sessionUUID == "" {
		return nil
	}
	return []string{"STAPLER_SESSION_UUID=" + sessionUUID}
}

// ExtraEnv returns the KEY=VALUE pairs to inject via tmux new-session -e flags:
// STAPLER_SESSION_UUID plus ResolveEnvVars.
func ExtraEnv(sessionUUID, program string, own map[string]string) []string {
	extraEnv := SessionEnv(sessionUUID)
	for k, v := range ResolveEnvVars(program, own) {
		extraEnv = append(extraEnv, fmt.Sprintf("%s=%s", k, v))
	}
	return extraEnv
}

// claudeSettingsEnvOverrideArgs returns the --settings flag and its
// shell-quoted JSON value carrying the same env vars ExtraEnv injects
// via tmux -e, so they also win over a global ~/.claude/settings.json's own
// `env` block. A plain inherited process env var does NOT do this: Claude
// Code's settings-file `env` block takes precedence over an inherited
// environment variable of the same name, so a custom program's registered
// env (e.g. ANTHROPIC_BASE_URL, routing through a local proxy) was silently
// discarded whenever the user's global settings.json set the same key --
// e.g. via Netflix's wrapper-installed settings.json (GitHub issue #852).
// The CLI --settings flag ranks above project/user settings files (though
// still below org-managed settings), per
// https://code.claude.com/docs/en/settings.md's precedence order, and merges
// by key rather than replacing the file wholesale -- only the specific env
// var keys set here are overridden, everything else in settings.json still
// applies. Returns ok=false when there is nothing to override.
func claudeSettingsEnvOverrideArgs(in Input) (launchcmd.Flag, launchcmd.Literal, bool) {
	envVars := ResolveEnvVars(in.ConfiguredProgram, in.EnvVars)
	if len(envVars) == 0 {
		return launchcmd.Flag{}, "", false
	}
	payload, err := json.Marshal(map[string]map[string]string{"env": envVars})
	if err != nil {
		log.Warn("claudeSettingsEnvOverrideArgs: failed to marshal settings override, custom env vars won't override settings.json", "session", in.Title, "err", err)
		return launchcmd.Flag{}, "", false
	}
	return launchcmd.MustFlag("--settings"), launchcmd.Literal(payload), true
}
