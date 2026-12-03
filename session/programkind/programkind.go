// Package programkind classifies a session program command (claude, pi, opencode, agy, gemini, aider).
package programkind

import (
	"path/filepath"
	"strings"

	"github.com/tstapler/stapler-squad/config"
)

// IsOpencode reports whether the program command invokes the opencode binary.
func IsOpencode(program string) bool {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	return strings.Contains(strings.ToLower(program), "opencode")
}

// IsAgy reports whether the program command invokes the agy / antigravity binary.
func IsAgy(program string) bool {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	p := strings.ToLower(program)
	return strings.Contains(p, "agy") || strings.Contains(p, "antigravity")
}

// IsGemini reports whether the program command invokes the gemini binary (excluding agy/antigravity).
func IsGemini(program string) bool {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	p := strings.ToLower(program)
	return strings.Contains(p, "gemini") && !strings.Contains(p, "agy") && !strings.Contains(p, "antigravity")
}

// IsClaude reports whether the program command invokes the claude binary.
// It checks each whitespace-delimited token's basename to avoid false positives
// from env wrappers (e.g. "env -u VAR claude") and to reject similar names
// like "claude-squad" or "myclaudeapp". Custom program IDs are resolved first.
func IsClaude(program string) bool {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	for _, token := range strings.Fields(program) {
		if filepath.Base(token) == "claude" {
			return true
		}
	}
	return false
}

// IsPi reports whether the program command invokes the pi binary. Mirrors
// IsClaude: it checks each whitespace-delimited token's basename, so it
// matches bare ("pi") and path-qualified ("/usr/local/bin/pi") invocations
// while rejecting lookalikes like "pipenv" or "mypi" whose basename isn't
// exactly "pi". Custom program IDs are resolved first.
func IsPi(program string) bool {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	for _, token := range strings.Fields(program) {
		if filepath.Base(token) == "pi" {
			return true
		}
	}
	return false
}

// yoloFlagByAgent maps a supported agent's basename to the CLI flag that
// bypasses its tool/permission-approval prompts entirely. This is a separate
// mechanism from AutoYes's --permission-mode injection in buildClaudeCommand
// -- see Instance.AutoApprove's doc comment.
var yoloFlagByAgent = map[string]string{
	"claude": "--dangerously-skip-permissions",
	"aider":  "--yes-always", // NOT "--yes" -- verified against the installed
	// aider binary's --help (v0.78.0): --yes-always is the current flag.
}

// YoloFlagFor returns the yolo/auto-approve flag for the agent detected in
// program's whitespace-delimited tokens (basename match, mirroring IsClaude),
// or "" if the agent has no known flag. Custom program IDs are resolved first.
func YoloFlagFor(program string) string {
	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
	}
	for _, token := range strings.Fields(program) {
		if flag, ok := yoloFlagByAgent[filepath.Base(token)]; ok {
			return flag
		}
	}
	return ""
}

// AutoApproveSupported reports whether program is a recognized agent that
// AutoApprove can inject a bypass flag for.
func AutoApproveSupported(program string) bool {
	return YoloFlagFor(program) != ""
}
