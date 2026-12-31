package classifier

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
)

// Recognising file-tool writes to policy inputs, shared by the restricted approval reviewer
// (WritesPolicyInput) and the classifier guard (policy_guard.go).

// fileWriteTools name their target in a structured argument.
var fileWriteTools = []string{"write", "edit", "multiedit", "notebookedit", "update"}

const maxLinks = 40

// WritesPolicyInput reports whether a tool call is a file-tool write to Claude settings,
// .mcp.json or app config and rules, or a change that loosens approval rules.
//
// Shell commands are NOT checked, nor are other tools' arguments: a command or script that
// writes a policy input is not recognised here.
func WritesPolicyInput(toolName string, toolInput map[string]interface{}, cwd string) bool {
	tool := strings.ToLower(toolName)
	if strings.HasPrefix(tool, "mcp__") {
		switch {
		case strings.HasSuffix(tool, "__delete_approval_rule"):
			return true
		case strings.HasSuffix(tool, "__upsert_approval_rule"):
			return loosensRules(toolInput)
		}
		return false
	}
	if !slices.Contains(fileWriteTools, tool) {
		return false
	}
	targets := 0
	for _, key := range []string{"file_path", "notebook_path", "path"} {
		p, _ := toolInput[key].(string)
		if p == "" {
			continue
		}
		targets++
		if isPolicyPath(p, cwd) {
			return true
		}
	}
	return targets == 0 // an unknown target is not one a reviewer may approve
}

// loosensRules is false only for a new deny rule. An update can relax the rule it replaces,
// and a new escalate rule can outrank a deny.
func loosensRules(input map[string]interface{}) bool {
	id, _ := input["id"].(string)
	decision, _ := input["decision"].(string)
	return id != "" || decision != "auto_deny"
}

// isPolicyPath checks p, and where its symlinks lead, against the policy locations. A path
// that cannot be followed counts as policy.
func isPolicyPath(p, cwd string) bool {
	candidates, ok := pathCandidates(p, cwd)
	if !ok {
		return true
	}
	appDir, _ := config.GetConfigDir() // on error the name checks still apply
	return slices.ContainsFunc(candidates, func(c string) bool {
		return policyComponents(c) || underPolicyRoot(c, appDir, appExempt) ||
			underPolicyRoot(c, os.Getenv("CLAUDE_CONFIG_DIR"), claudeExempt)
	})
}

// pathCandidates is p as written and where its symlinks lead. ok is false when p cannot be
// followed; candidates then holds only what is known from the text.
func pathCandidates(p, cwd string) (candidates []string, ok bool) {
	p = strings.TrimSpace(p) // Claude Code trims a path and expands "~" before using it
	if rest, cut := strings.CutPrefix(p, "~"); cut && (rest == "" || rest[0] == '/') {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, rest)
		}
	}
	if !filepath.IsAbs(p) {
		if !filepath.IsAbs(cwd) {
			return []string{filepath.Clean(p)}, false
		}
		p = cwd + string(filepath.Separator) + p // not Join: ".." must apply after symlinks
	}
	real, ok := resolvePath(p)
	if !ok {
		return []string{filepath.Clean(p)}, false
	}
	return []string{filepath.Clean(p), real}, true
}

// resolvePath follows every symlink in the absolute path p, including one whose target does
// not exist yet. ok is false for a loop or an entry that cannot be inspected.
func resolvePath(p string) (resolved string, ok bool) {
	root := filepath.VolumeName(p) + string(filepath.Separator)
	pending := strings.Split(filepath.ToSlash(p[len(filepath.VolumeName(p)):]), "/")
	resolved, links := root, 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		next := filepath.Join(resolved, part) // also applies "", "." and ".."
		if part == "" || part == "." || part == ".." {
			resolved = next
			continue
		}
		info, err := os.Lstat(next)
		switch {
		case os.IsNotExist(err) || (err == nil && info.Mode()&os.ModeSymlink == 0):
			resolved = next
			continue
		case err != nil:
			return "", false
		}
		target, err := os.Readlink(next)
		if links++; err != nil || links > maxLinks {
			return "", false
		}
		if filepath.IsAbs(target) {
			resolved, target = root, target[len(filepath.VolumeName(target)):]
		}
		pending = append(strings.Split(filepath.ToSlash(target), "/"), pending...)
	}
	return resolved, true
}

// isCheckout reports whether parts enters a worktree checkout.
func isCheckout(parts []string) bool {
	i := slices.Index(parts, "worktrees")
	return i >= 0 && i+1 < len(parts)
}

// claudeExempt: parts below a .claude directory that are not settings. Only its own
// worktrees directory holds checkouts.
func claudeExempt(parts []string) bool {
	switch {
	case len(parts) == 0:
		return false
	case parts[0] == "rules":
		return true
	case parts[0] == "worktrees":
		return len(parts) > 1
	}
	return len(parts) > 2 && parts[0] == "projects" && parts[2] == "memory"
}

// appExempt: parts below the app directory that are not config or rules. Clones live at
// repos/<host>/<owner>/<repo>; a .claude or .mcp.json inside one is still matched by name.
func appExempt(parts []string) bool {
	switch {
	case isCheckout(parts):
		return true
	case len(parts) == 0:
		return false
	case parts[0] == "manual-builds" || parts[0] == "logs":
		return true
	case parts[0] == "repos":
		return len(parts) > 4
	}
	// Named instances and workspaces keep their own logs.
	return len(parts) > 2 && (parts[0] == "instances" || parts[0] == "workspaces") && parts[2] == "logs"
}

func policyComponents(p string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(p)), "/")
	for i, part := range parts {
		rest := parts[i+1:]
		switch part {
		case ".mcp.json", ".claude.json", "shared_rules.yaml":
			return true
		case "etc":
			if len(rest) > 0 && rest[0] == "claude-code" {
				return true
			}
		case ".claude":
			if !claudeExempt(rest) {
				return true
			}
		case ".stapler-squad":
			if !appExempt(rest) {
				return true
			}
		case ".config":
			if len(rest) > 0 && rest[0] == "stapler-squad" {
				return true
			}
		}
	}
	return false
}

// underPolicyRoot covers a config directory relocated by an environment variable.
func underPolicyRoot(p, root string, exempt func([]string) bool) bool {
	if root == "" {
		return false
	}
	real, ok := resolvePath(root)
	if !ok {
		return false
	}
	rel, err := filepath.Rel(real, p)
	return err == nil && filepath.IsLocal(rel) && !exempt(strings.Split(filepath.ToSlash(rel), "/"))
}
