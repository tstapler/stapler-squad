package claudesettings

import (
	"os"
	"path/filepath"
	"runtime"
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

var fileToolNames = []string{"Read", "Edit", "Write", "MultiEdit", "NotebookEdit", "NotebookRead", "Update", "Glob", "Grep", "LS"}

// denyCoverage lists the tools a Read or Edit deny applies to. Claude Code does not
// match path rules written for the other file tools.
var denyCoverage = map[string][]string{
	"read": {"Read", "NotebookRead", "Grep", "Glob", "LS", "Edit", "Write", "MultiEdit", "Update"},
	"edit": {"Edit", "Write", "MultiEdit", "NotebookEdit", "Update"},
}

// accessKind maps the other file tools to the kind of access they perform.
var accessKind = map[string]string{
	"write": "edit", "multiedit": "edit", "notebookedit": "edit", "update": "edit",
	"grep": "read", "glob": "read", "ls": "read", "notebookread": "read",
}

// askPriority ranks "ask" rules derived from deny entries above every allow and below
// every deny from a settings file, so an ask never takes the place of a deny.
const askPriority = 899

func isFileTool(name string) bool {
	return slices.ContainsFunc(fileToolNames, func(t string) bool { return strings.EqualFold(t, name) })
}

// fileRules builds the rules for "tool(spec)". Where Claude Code's behavior and a safe
// reading differ it never widens what is auto-approved:
//   - path-scoped allow entries approve nothing of their own
//   - all-star allows apply inside the working directory only
//   - deny entries Claude Code would not match (Write, Glob, ... paths) ask instead
//   - "!" carve-outs are ignored, so the earlier deny stays in force
//   - a search that could reach a Read-denied path is asked about
func fileRules(base classifier.Rule, tool, spec, label string) []classifier.Rule {
	base.ToolName = tool
	deny := base.Decision == classifier.AutoDeny
	allStars := spec != "" && strings.Trim(spec, "*") == ""
	switch {
	case deny && (allStars || spec == ""):
		coverTools(&base, tool, true)
		base.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return true }}
	case allStars:
		base.Path = &classifier.PathRule{Spec: spec, Match: insideWorkingDirectory}
	case !deny || strings.HasPrefix(spec, "!"):
		if deny {
			log.Warn("[ClaudeSettings] deny carve-outs are not supported; the earlier deny stays in force", "tool", tool, "pattern", spec)
		}
		base.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return false }}
	default:
		return pathDenyRules(base, tool, spec, label)
	}
	return []classifier.Rule{base}
}

// coverTools widens a Read or Edit deny to every tool it applies to. A deny of every
// path (all stars) on any other file tool is read as the same ban on its kind of access.
func coverTools(rule *classifier.Rule, tool string, everyPath bool) bool {
	kind := strings.ToLower(tool)
	if everyPath {
		if as, ok := accessKind[kind]; ok {
			kind = as
		}
	}
	covered, ok := denyCoverage[kind]
	if ok {
		rule.ToolName = ""
		rule.ToolPattern = toolsPattern(covered)
	}
	return ok
}

func asAsk(rule *classifier.Rule, why string) {
	rule.Decision = classifier.Escalate
	rule.Priority = askPriority
	rule.Reason = why + ": " + rule.Name
}

func pathDenyRules(rule classifier.Rule, tool, spec, label string) []classifier.Rule {
	if !coverTools(&rule, tool, false) {
		asAsk(&rule, "Claude Code does not match this path rule, so confirm the call")
	}
	p := newPathPattern(spec, label)
	if !doublestar.ValidatePattern(p.glob) {
		log.Warn("[ClaudeSettings] unusable path pattern; asking for every call to the tool", "tool", tool, "pattern", spec)
		asAsk(&rule, "This path rule cannot be read, so confirm the call")
		rule.Path = &classifier.PathRule{Spec: spec, Match: func(classifier.PathTarget) bool { return true }}
		return []classifier.Rule{rule}
	}
	rule.Path = &classifier.PathRule{Spec: spec, Match: p.matches}
	if !strings.EqualFold(tool, "Read") {
		return []classifier.Rule{rule}
	}
	search := rule
	search.ID += "-search"
	search.ToolName, search.ToolPattern = "", toolsPattern([]string{"Grep", "Glob"})
	asAsk(&search, "This search could reach a path denied by Claude settings")
	search.Path = &classifier.PathRule{Spec: spec, Match: p.searchMayReach}
	return []classifier.Rule{rule, search}
}

// pathPattern is one parsed deny specifier.
type pathPattern struct {
	// anchor is the fixed directory the glob is relative to; empty means the
	// working directory (and the repository root) of each call.
	anchor   string
	glob     string
	anyDepth bool
	dotSlash bool // written "./p", so a search is judged against p at the anchor only
	foldCase bool // the platform's file system ignores case
}

func newPathPattern(spec, label string) pathPattern {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Warn("[ClaudeSettings] no home directory; ~ patterns will not match", "err", err)
	}
	p := pathPattern{foldCase: runtime.GOOS == "darwin" || runtime.GOOS == "windows"}
	relative := false
	switch {
	case strings.HasPrefix(spec, "//"):
		p.anchor, p.glob = string(filepath.Separator), spec[2:]
	case spec == "~" || strings.HasPrefix(spec, "~/"):
		p.anchor, p.glob = home, strings.TrimPrefix(spec[1:], "/")
		if p.glob == "" {
			p.glob = "**"
		}
	case strings.HasPrefix(spec, "/"):
		p.glob = spec[1:]
		if strings.HasPrefix(label, "global") {
			p.anchor = filepath.Join(home, ".claude")
		}
	default:
		relative = true
		p.glob, p.dotSlash = strings.CutPrefix(spec, "./")
	}
	// gitignore has no brace expansion.
	p.glob = strings.NewReplacer("{", `\{`, "}", `\}`).Replace(strings.TrimSuffix(p.glob, "/"))
	if relative {
		// A bare name, or one directory followed by "/**", matches at any depth in a deny.
		p.anyDepth = !strings.Contains(strings.TrimSuffix(p.glob, "/**"), "/")
	}
	return p
}

func (p pathPattern) anchors(target classifier.PathTarget) []string {
	roots := []string{p.anchor}
	if p.anchor == "" {
		roots = []string{target.Cwd, target.RepoRoot}
	}
	var out []string
	for _, root := range roots {
		if root == "" {
			continue
		}
		out = append(out, root)
		if real, ok := resolveLinks(root); ok && real != root {
			out = append(out, real)
		}
	}
	return out
}

// matches applies a deny when either the requested path or its symlink target matches.
func (p pathPattern) matches(target classifier.PathTarget) bool {
	for _, path := range targetPaths(target) {
		for _, anchor := range p.anchors(target) {
			if p.matchesUnder(anchor, path) {
				return true
			}
		}
	}
	return false
}

// matchesUnder reports whether path, or a directory containing it below anchor, matches.
func (p pathPattern) matchesUnder(anchor, path string) bool {
	glob := p.glob
	if p.anyDepth {
		glob = "**/" + glob
	}
	if p.foldCase {
		anchor, path, glob = strings.ToLower(anchor), strings.ToLower(path), strings.ToLower(glob)
	}
	rel, ok := relativeTo(anchor, path)
	if !ok {
		return false
	}
	if rel == "." {
		return !p.anyDepth && p.glob == "**" // the anchor itself, e.g. "~"
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	for i := range segments {
		if ok, err := doublestar.Match(glob, strings.Join(segments[:i+1], "/")); err == nil && ok {
			return true
		}
	}
	return false
}

// searchMayReach reports whether a Grep or Glob rooted at the target could read or
// list a denied path below it. It does not walk the tree: a pattern that can match at
// any depth reaches every directory search under its anchor.
func (p pathPattern) searchMayReach(target classifier.PathTarget) bool {
	for _, base := range targetPaths(target) {
		if info, err := os.Stat(base); err == nil && !info.IsDir() {
			continue // a single file: the deny itself decides
		}
		for _, anchor := range p.anchors(target) {
			if p.overlaps(anchor, base) {
				return true
			}
		}
	}
	return false
}

func (p pathPattern) overlaps(anchor, base string) bool {
	root := anchor
	if !p.anyDepth || p.dotSlash {
		root = filepath.Join(anchor, literalPrefix(p.glob))
		if _, err := os.Lstat(root); err != nil {
			return false // nothing there to reach
		}
	}
	_, below := relativeTo(root, base)
	_, above := relativeTo(base, root)
	return below || above
}

// literalPrefix is the leading run of pattern segments that contain no wildcard.
func literalPrefix(glob string) string {
	segments := strings.Split(filepath.ToSlash(glob), "/")
	for i, s := range segments {
		if strings.ContainsAny(s, `*?[{\`) {
			segments = segments[:i]
			break
		}
	}
	return strings.Join(segments, "/")
}

// insideWorkingDirectory requires both the requested path and its target to be inside.
func insideWorkingDirectory(target classifier.PathTarget) bool {
	requested, ok := requestedPath(target)
	if !ok || target.Cwd == "" {
		return false
	}
	real, resolved := resolveLinks(requested)
	cwd, cwdResolved := resolveLinks(target.Cwd)
	if !resolved || !cwdResolved {
		return false
	}
	_, lexical := relativeTo(target.Cwd, filepath.Clean(requested))
	_, physical := relativeTo(cwd, real)
	return lexical && physical
}

// targetPaths is the requested path, cleaned, and where its symlinks lead.
func targetPaths(target classifier.PathTarget) []string {
	requested, ok := requestedPath(target)
	if !ok {
		return nil
	}
	paths := []string{filepath.Clean(requested)}
	if real, ok := resolveLinks(requested); ok && real != paths[0] {
		paths = append(paths, real)
	}
	return paths
}

// requestedPath is the absolute path a file tool call names, not yet cleaned. Search
// tools without a path search the working directory, and a Glob pattern's literal
// directories narrow where it searches.
func requestedPath(target classifier.PathTarget) (string, bool) {
	var path string
	for _, key := range []string{"file_path", "notebook_path", "path"} {
		if v, _ := target.ToolInput[key].(string); v != "" {
			path = v
			break
		}
	}
	isGlob := strings.EqualFold(target.ToolName, "Glob")
	if path == "" && (isGlob || strings.EqualFold(target.ToolName, "Grep") || strings.EqualFold(target.ToolName, "LS")) {
		path = target.Cwd
	}
	if isGlob {
		pattern, _ := target.ToolInput["pattern"].(string)
		switch prefix := literalPrefix(pattern); {
		case filepath.IsAbs(pattern) || pattern == "~" || strings.HasPrefix(pattern, "~/"):
			path = "/" + strings.TrimPrefix(prefix, "/")
			if strings.HasPrefix(pattern, "~") {
				path = prefix
			}
		case prefix != "":
			path += string(filepath.Separator) + prefix
		}
	}
	if path == "" {
		return "", false
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		path = home + path[1:]
	}
	if !filepath.IsAbs(path) {
		if target.Cwd == "" {
			return path, true
		}
		path = target.Cwd + string(filepath.Separator) + path
	}
	return path, true
}

func relativeTo(anchor, path string) (string, bool) {
	rel, err := filepath.Rel(anchor, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// maxLinkHops bounds a symlink chain, as the kernel does.
const maxLinkHops = 40

// resolveLinks follows every symlink in path, including links whose target does not
// exist yet. ok is false when the chain loops or a link cannot be read.
func resolveLinks(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return filepath.Clean(path), true
	}
	root := filepath.VolumeName(path) + string(filepath.Separator)
	split := func(p string) []string { return strings.Split(filepath.ToSlash(p), "/") }
	resolved, pending, hops := root, split(path[len(root):]), 0
	for len(pending) > 0 {
		next := filepath.Join(resolved, pending[0])
		pending = pending[1:]
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			resolved = next // a missing component cannot be a link
			continue
		}
		link, err := os.Readlink(next)
		if hops++; err != nil || hops > maxLinkHops {
			return "", false
		}
		if filepath.IsAbs(link) {
			resolved = filepath.VolumeName(link) + string(filepath.Separator)
			link = link[len(resolved):]
		}
		pending = append(split(link), pending...)
	}
	return resolved, true
}
