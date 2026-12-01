package claudesettings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// File-tool path rules, following https://code.claude.com/docs/en/permissions#read-and-edit:
// "//p" is absolute, "~/p" is under home, "/p" is under the settings source (~/.claude for
// user files, the working directory for project files), anything else is under the
// working directory, and patterns are gitignore-style.

var fileToolNames = []string{"Read", "Edit", "Write", "MultiEdit", "NotebookEdit", "Glob", "Grep", "LS"}

// denyCoverage lists the tools a Read or Edit path deny applies to. Claude Code does not
// match path rules written for the other file tools.
var denyCoverage = map[string][]string{
	"read": {"Read", "Grep", "Glob", "LS", "Edit", "Write", "MultiEdit"},
	"edit": {"Edit", "Write", "MultiEdit", "NotebookEdit"},
}

func isFileTool(name string) bool {
	return slices.ContainsFunc(fileToolNames, func(t string) bool { return strings.EqualFold(t, name) })
}

// applyFileRule turns rule into the path-matching form of "tool(spec)". Where Claude
// Code's behavior and a safe reading differ it never widens what is auto-approved:
//   - path-scoped allow entries approve nothing, so the call is still asked about
//   - "tool(*)" and "tool(**)" allows apply inside the working directory only
//   - deny entries Claude Code would not match (Write, Glob, ... paths) ask instead
//   - "!" carve-outs are ignored, so the earlier deny stays in force
func applyFileRule(rule *classifier.Rule, tool, spec, label string) {
	rule.ToolName = tool
	deny := rule.Decision == classifier.AutoDeny
	starOnly := spec == "*" || spec == "**" || (spec == "" && deny)
	switch {
	case starOnly && deny:
		rule.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return true }}
	case starOnly:
		rule.Path = &classifier.PathRule{Spec: spec, Match: insideWorkingDirectory}
	case !deny || strings.HasPrefix(spec, "!"):
		if deny {
			log.Warn("[ClaudeSettings] deny carve-outs are not supported; the earlier deny stays in force", "tool", tool, "pattern", spec)
		}
		rule.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return false }}
	default:
		applyPathDeny(rule, tool, spec, label)
	}
}

func applyPathDeny(rule *classifier.Rule, tool, spec, label string) {
	covered, matched := denyCoverage[strings.ToLower(tool)]
	if matched {
		rule.ToolName = ""
		rule.ToolPattern = toolsPattern(covered)
	} else {
		rule.Decision = classifier.Escalate
		rule.Reason = "Claude Code does not match this path rule, so confirm the call: " + rule.Name
	}
	p := newPathPattern(spec, label)
	if !doublestar.ValidatePattern(p.glob) {
		log.Warn("[ClaudeSettings] unusable path pattern; asking for every call to the tool", "tool", tool, "pattern", spec)
		rule.Decision = classifier.Escalate
		rule.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return true }}
		return
	}
	rule.Path = &classifier.PathRule{Spec: spec, Match: p.matches}
}

// pathPattern is one parsed deny specifier.
type pathPattern struct {
	// anchor is the fixed directory the glob is relative to; empty means the
	// working directory (and the repository root) of each call.
	anchor   string
	glob     string
	anyDepth bool
}

func newPathPattern(spec, label string) pathPattern {
	home, _ := os.UserHomeDir()
	var p pathPattern
	relative := false
	switch {
	case strings.HasPrefix(spec, "//"):
		p.anchor, p.glob = string(filepath.Separator), spec[2:]
	case strings.HasPrefix(spec, "~/"):
		p.anchor, p.glob = home, spec[2:]
	case strings.HasPrefix(spec, "/"):
		p.glob = spec[1:]
		if strings.HasPrefix(label, "global") {
			p.anchor = filepath.Join(home, ".claude")
		}
	default:
		relative = true
		p.glob = strings.TrimPrefix(spec, "./")
	}
	// gitignore has no brace expansion.
	p.glob = strings.NewReplacer("{", `\{`, "}", `\}`).Replace(strings.TrimSuffix(p.glob, "/"))
	if relative {
		// A bare name, or one directory followed by "/**", matches at any depth in a deny.
		p.anyDepth = !strings.Contains(strings.TrimSuffix(p.glob, "/**"), "/")
	}
	return p
}

// matches applies a deny when either the requested path or its symlink target matches.
func (p pathPattern) matches(target classifier.PathTarget) bool {
	requested, ok := targetPath(target)
	if !ok {
		return false
	}
	anchors := []string{p.anchor}
	if p.anchor == "" {
		anchors = []string{target.Cwd, target.RepoRoot}
	}
	for _, anchor := range anchors {
		if anchor == "" {
			continue
		}
		for _, a := range []string{anchor, resolveExisting(anchor)} {
			if p.matchesUnder(a, requested) || p.matchesUnder(a, resolveExisting(requested)) {
				return true
			}
		}
	}
	return false
}

// matchesUnder reports whether path, or a directory containing it below anchor, matches.
func (p pathPattern) matchesUnder(anchor, path string) bool {
	rel, ok := relativeTo(anchor, path)
	if !ok || rel == "." {
		return false
	}
	glob := p.glob
	if p.anyDepth {
		glob = "**/" + glob
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	for i := range segments {
		if ok, _ := doublestar.Match(glob, strings.Join(segments[:i+1], "/")); ok {
			return true
		}
	}
	return false
}

// insideWorkingDirectory requires both the requested path and its target to be inside.
func insideWorkingDirectory(target classifier.PathTarget) bool {
	requested, ok := targetPath(target)
	if !ok || target.Cwd == "" {
		return false
	}
	_, lexical := relativeTo(target.Cwd, requested)
	_, real := relativeTo(resolveExisting(target.Cwd), resolveExisting(requested))
	return lexical && real
}

// targetPath is the absolute, cleaned path a file tool call names. Search tools
// without a path search the working directory.
func targetPath(target classifier.PathTarget) (string, bool) {
	var path string
	for _, key := range []string{"file_path", "notebook_path", "path"} {
		if v, _ := target.ToolInput[key].(string); v != "" {
			path = v
			break
		}
	}
	if path == "" {
		search := strings.EqualFold(target.ToolName, "Grep") || strings.EqualFold(target.ToolName, "Glob") || strings.EqualFold(target.ToolName, "LS")
		return target.Cwd, search && target.Cwd != ""
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(target.Cwd, path)
	}
	return filepath.Clean(path), true
}

func relativeTo(anchor, path string) (string, bool) {
	rel, err := filepath.Rel(anchor, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// resolveExisting resolves symlinks in the longest existing prefix of path, so a file
// that does not exist yet is still located through a linked directory.
func resolveExisting(path string) string {
	rest := ""
	for dir := path; ; {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}
