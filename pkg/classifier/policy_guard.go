package classifier

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
)

// The guard behind config.FlagPolicyInputProtection. It applies after rule evaluation rather
// than as a Rule, so no user or settings allow rule of any priority can outrank it.
//
// Only the path argument of file tools is judged. Bash is not covered: command text cannot say
// reliably what a shell will touch.

const (
	policyWriteReason    = "This call changes a policy input: Claude settings, hooks, .mcp.json or app config and rules. Only a person can approve it."
	credentialReadReason = "This call reads or changes a credential file. Only a person can approve it."
)

// policyHit is what a path touches.
type policyHit int

const (
	policyNone policyHit = iota
	policyFile
	credentialFile
)

// guardPolicyInput turns any result short of a deny into a human-only escalation when a file
// tool targets a policy input or credential file.
func (c *RuleBasedClassifier) guardPolicyInput(payload PermissionRequestPayload, ctx ClassificationContext, result ClassificationResult) ClassificationResult {
	if result.Decision == AutoDeny || c.protectPolicyInputs == nil {
		return result
	}
	// The flag is read only for file tools, and before any look at the file system.
	if !isFileTool(payload.ToolName) || !c.protectPolicyInputs() {
		return result
	}
	cwd := ctx.Cwd
	if cwd == "" {
		cwd = payload.Cwd
	}
	hit := touchedByCall(payload, cwd)
	if hit == policyNone {
		return result
	}
	reason := policyWriteReason
	if hit == credentialFile {
		reason = credentialReadReason
	}
	return ClassificationResult{
		Decision:  Escalate,
		RiskLevel: RiskHigh,
		Reason:    reason,
		RuleID:    RuleIDPolicyInput,
		RuleName:  "Protect policy inputs",
		Source:    string(SourceSeed),
	}
}

// PolicyHoldDecision is what a PreToolUse hook answers for a policy-input hit. Claude Code
// (2.1.358) writes .mcp.json and .claude/ despite "ask" under bypassPermissions; "deny" holds.
func PolicyHoldDecision(permissionMode, reason string) (decision, explanation string) {
	if permissionMode == "bypassPermissions" {
		return "deny", reason + " Refused because permission prompts are bypassed."
	}
	return "ask", reason
}

func policyInputProtectionOn() bool { return config.FlagOn(config.FlagPolicyInputProtection) }

func isReadTool(tool string) bool {
	tool = strings.ToLower(tool)
	return tool == "read" || tool == "grep" || tool == "notebookread"
}

func isFileTool(tool string) bool {
	return isReadTool(tool) || slices.Contains(fileWriteTools, strings.ToLower(tool))
}

// touchedByCall judges a file tool's path argument, and what a Grep of a directory would reach.
func touchedByCall(payload PermissionRequestPayload, cwd string) policyHit {
	reads := isReadTool(payload.ToolName)
	if strings.EqualFold(payload.ToolName, "grep") && grepReachesCredential(payload.ToolInput, cwd) {
		return credentialFile
	}
	hit := policyNone
	for _, key := range []string{"file_path", "notebook_path", "path"} {
		if p, _ := payload.ToolInput[key].(string); p != "" {
			hit = max(hit, classifyPath(p, cwd))
		}
	}
	// Reading settings or rules is harmless; only credentials are held.
	if reads && hit != credentialFile {
		return policyNone
	}
	return hit
}

// classifyPath classifies p, and where its symlinks lead. It resolves paths as the reviewer
// does but holds a shorter list of names: isPolicyPath counts the whole app and Claude
// directories, where agents routinely write plans, skills and task artifacts.
func classifyPath(p, cwd string) policyHit {
	candidates, _ := pathCandidates(p, cwd)
	appDir, _ := config.GetConfigDir() // on error the name checks still apply
	hit := policyNone
	for _, c := range candidates {
		hit = max(hit, classifyParts(c),
			classifyUnder(c, appDir, classifyAppDir),
			classifyUnder(c, os.Getenv("CLAUDE_CONFIG_DIR"), classifyClaudeDir))
	}
	return hit
}

// classifyUnder covers a config directory relocated by an environment variable.
func classifyUnder(p, root string, classify func([]string) policyHit) policyHit {
	if root == "" {
		return policyNone
	}
	if real, ok := resolvePath(root); ok {
		root = real
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || !filepath.IsLocal(rel) {
		return policyNone
	}
	return classify(strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/"))
}

// classifyParts classifies one absolute or relative path by its components.
func classifyParts(p string) policyHit {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(p)), "/")
	hit := policyNone
	base := parts[len(parts)-1]
	switch {
	case base == ".mcp.json":
		hit = policyFile
	case base == ".claude.json":
		hit = credentialFile
	case (base == "ssq-hooks" || base == "ssq-hook-handler") && len(parts) > 1 && parts[len(parts)-2] == "bin":
		hit = policyFile
	}
	for i, part := range parts {
		rest := parts[i+1:]
		switch part {
		case "etc":
			if len(rest) > 0 && rest[0] == "claude-code" {
				hit = max(hit, policyFile)
			}
		case ".claude":
			hit = max(hit, classifyClaudeDir(rest))
		case ".stapler-squad":
			hit = max(hit, classifyAppDir(rest))
		case ".config":
			if len(rest) > 0 && rest[0] == "stapler-squad" {
				hit = max(hit, classifyAppDir(rest[1:]))
			}
			if len(rest) > 0 && rest[0] == "opencode" {
				hit = max(hit, policyFile)
			}
		case ".gemini":
			if slices.Contains([]string{"settings.json", "config.json", "hooks.json"}, base) {
				hit = max(hit, policyFile)
			}
		case ".pi":
			if slices.Contains(rest, "extensions") {
				hit = max(hit, policyFile)
			}
		}
	}
	return hit
}

// classifyClaudeDir takes the components below a Claude config directory.
func classifyClaudeDir(rest []string) policyHit {
	if len(rest) == 0 {
		return policyNone
	}
	switch first := rest[0]; {
	case first == ".credentials.json":
		return credentialFile
	case first == "hooks" || first == "plugins":
		return policyFile
	case len(rest) == 1:
		if ok, _ := path.Match("*settings*.json", first); ok {
			return policyFile
		}
	}
	return policyNone
}

// classifyAppDir takes the components below the app's config directory. It lists what holds
// policy or secrets; the rest of that tree (logs, checkouts, repos clones, scratch) is
// ordinary data.
func classifyAppDir(rest []string) policyHit {
	if len(rest) > 2 && (rest[0] == "instances" || rest[0] == "workspaces") {
		rest = rest[2:]
	}
	if len(rest) == 0 {
		return policyNone
	}
	base := rest[len(rest)-1]
	switch {
	case rest[0] == "auth":
		return credentialFile
	case rest[0] == "hooks":
		return policyFile
	case len(rest) > 1:
		return policyNone
	}
	switch base {
	case "config.json", "service.env", "auth-sessions.json", "passkeys.json", "vapid-keys.json", "push-subscriptions.json":
		return credentialFile
	case "shared_rules.yaml", "rules.json", "preferred_workspace":
		return policyFile
	}
	if strings.Contains(base, ".db") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") {
		return credentialFile
	}
	return policyNone
}
