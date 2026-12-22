package main

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// maxComparedPackages bounds the per-package base/head query pairs; a wider fan-out (a .bzl loaded everywhere)
// selects the whole packages instead, which is what Bazel would build anyway.
const maxComparedPackages = 60

// riskyKind matches rule kinds that configure the build itself: nothing in //... depends on them, so their
// rdeps are empty even though a change reconfigures every target.
var riskyKind = regexp.MustCompile(`toolchain|platform|constraint_|config_setting`)

// opaqueTop lists BUILD statements that `bazel query --output=build //pkg:all` does not print.
var opaqueTop = map[string]bool{"exports_files": true, "package_group": true, "package": true, "licenses": true}

// starlarkRuleDef matches definitions whose implementation `--output=build` cannot show (a changed _impl prints the
// same rule text), so a .bzl that has one, or is loaded by one, is never narrowed.
var starlarkRuleDef = regexp.MustCompile(`(rule|aspect|transition|module_extension)\(|analysistest\.make|toolchain`)

var (
	ruleStart  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\($`)
	nameAttr   = regexp.MustCompile(`^\s*name = "([^"]+)",?$`)
	volatileAt = regexp.MustCompile(`^\s*generator_location = `)
)

// ruleDigests parses `bazel query --output=build` text into name -> normalized definition. Location comments and
// generator_location (a line number that shifts when anything above the rule is edited) are dropped.
func ruleDigests(out string) (map[string]string, map[string]string) {
	digests, kinds := map[string]string{}, map[string]string{}
	var cur []string
	var kind, name string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if cur == nil {
			if m := ruleStart.FindStringSubmatch(line); m != nil {
				kind, name, cur = m[1], "", []string{line}
			}
			continue
		}
		if volatileAt.MatchString(line) {
			continue
		}
		if m := nameAttr.FindStringSubmatch(line); m != nil && name == "" {
			name = m[1]
		}
		cur = append(cur, line)
		if line == ")" {
			if name != "" {
				digests[name], kinds[name] = strings.Join(cur, "\n"), kind
			}
			cur = nil
		}
	}
	return digests, kinds
}

// changedRules returns the head rules that are new or differ from base, and an error when one of them is a
// build-configuring kind that rdeps cannot see. A rule removed at head selects nothing itself: whoever depended
// on it must have been edited too, and the graph-wide analysis in pr-guards catches a dangling label.
func changedRules(base, head string) ([]string, error) {
	bd, bk := ruleDigests(base)
	hd, hk := ruleDigests(head)
	var out []string
	for name, d := range hd {
		if bd[name] == d {
			continue
		}
		if riskyKind.MatchString(hk[name]) {
			return nil, fmt.Errorf("rule %s (%s) configures the build", name, hk[name])
		}
		out = append(out, name)
	}
	for name, k := range bk {
		if _, kept := hd[name]; !kept && riskyKind.MatchString(k) {
			return nil, fmt.Errorf("removed rule %s (%s) configured the build", name, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

// opaqueStatements returns the normalized text of every top-level opaque statement (callee in opaqueTop), whole
// statements even when they span lines. Comments and whitespace outside strings are dropped.
func opaqueStatements(src string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	flush := func() {
		if t := cur.String(); t != "" {
			if i := strings.IndexByte(t, '('); i > 0 && opaqueTop[t[:i]] {
				out = append(out, t)
			}
		}
		cur.Reset()
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			i--
		case c == '"' || c == '\'':
			q := string(c)
			if strings.HasPrefix(src[i:], strings.Repeat(q, 3)) {
				q = strings.Repeat(q, 3)
			}
			end := strings.Index(src[i+len(q):], q)
			if end < 0 {
				end = len(src) - i - len(q)
			}
			cur.WriteString(src[i : i+len(q)+end+len(q)])
			i += len(q) + end + len(q) - 1
		case c == '(' || c == '[' || c == '{':
			depth++
			cur.WriteByte(c)
		case c == ')' || c == ']' || c == '}':
			depth--
			cur.WriteByte(c)
		case c == '\n' && depth <= 0:
			flush()
			depth = 0
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	sort.Strings(out)
	return out
}

// opaqueChanged reports whether the opaque statements differ between two versions of a BUILD file.
func opaqueChanged(base, head string) bool {
	return !reflect.DeepEqual(opaqueStatements(base), opaqueStatements(head))
}

// bzlRisky reports whether a .bzl is consumed outside the BUILD load graph or defines Starlark rules, aspects,
// transitions or extensions (any version given), or is a label named by MODULE.bazel and the .bazelrc files.
func bzlRisky(rel, moduleText string, versions ...string) bool {
	for _, v := range versions {
		if starlarkRuleDef.MatchString(v) || strings.Contains(v, "repository_rule(") {
			return true
		}
	}
	return strings.Contains(moduleText, path.Base(rel))
}

// DefinitionSeeds narrows each changed BUILD or .bzl to the targets whose definition Bazel prints differently
// at the merge base and at HEAD. The base is queried in a detached git worktree at the merge base, so the working
// tree is never modified and concurrent or killed runs leave nothing to repair.
func (g *bazelGraph) DefinitionSeeds(files []string) ([]string, error) {
	if g.base == "" {
		return nil, fmt.Errorf("no base ref")
	}
	mb, err := g.git("merge-base", g.base, "HEAD")
	if err != nil {
		return nil, err
	}
	mergeBase := strings.TrimSpace(mb)
	moduleText := g.readModuleText()
	pkgs, newPkg := map[string]bool{}, map[string]bool{}
	var bzls []string
	for _, f := range files {
		baseText, absent := g.git("show", mergeBase+":"+f)
		headRaw, err := os.ReadFile(filepath.Join(g.root, f))
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(f, ".bzl") {
			if bzlRisky(f, moduleText, string(headRaw), baseText) {
				return nil, fmt.Errorf("%s defines rules or is consumed outside BUILD loads", f)
			}
			bzls = append(bzls, f)
			continue
		}
		pkg, ok := g.PackageOf(f)
		if !ok {
			return nil, fmt.Errorf("no package for %s", f)
		}
		pkgs[pkg] = true
		if absent != nil {
			newPkg[pkg] = true
		} else if opaqueChanged(baseText, string(headRaw)) {
			return nil, fmt.Errorf("%s edits statements the digest cannot compare", f)
		}
	}
	if len(bzls) > 0 {
		if err := g.addLoaders(bzls, moduleText, pkgs); err != nil {
			return nil, err
		}
	}
	var seeds, compare []string
	for p := range pkgs {
		if newPkg[p] || len(pkgs) > maxComparedPackages {
			seeds = append(seeds, p+":all")
		} else {
			compare = append(compare, p)
		}
	}
	sort.Strings(compare)
	if len(compare) > 0 {
		more, err := g.compareDefinitions(mergeBase, compare)
		if err != nil {
			return nil, err
		}
		seeds = append(seeds, more...)
	}
	sort.Strings(seeds)
	return seeds, nil
}

// rbuildfilesArgs is the real command line for the loaders of changed .bzl files: rbuildfiles takes workspace
// paths and needs a universe, or Bazel rejects it ("unknown function").
func rbuildfilesArgs(bzls []string) []string {
	return []string{"--universe_scope=//...", "--order_output=no", "rbuildfiles(" + strings.Join(bzls, ",") + ")"}
}

// addLoaders adds the packages whose BUILD files load the changed .bzl files, and widens when any loader is
// itself a .bzl that defines rules or when nothing loads them.
func (g *bazelGraph) addLoaders(bzls []string, moduleText string, pkgs map[string]bool) error {
	args := rbuildfilesArgs(bzls)
	lo, err := g.query(args[len(args)-1], args[:len(args)-1]...)
	if err != nil {
		return err
	}
	if len(lo) == 0 {
		return fmt.Errorf("no BUILD file loads %v", bzls)
	}
	for _, l := range lo {
		pkg, name, _ := strings.Cut(l, ":")
		switch {
		case name == "BUILD.bazel" || name == "BUILD":
			pkgs[pkg] = true
		case strings.HasSuffix(name, ".bzl"):
			rel := strings.TrimPrefix(pkg, "//") + "/" + name
			raw, err := os.ReadFile(filepath.Join(g.root, strings.TrimPrefix(rel, "/")))
			if err != nil || bzlRisky(rel, moduleText, string(raw)) {
				return fmt.Errorf("loader %s defines rules or cannot be read", l)
			}
		}
	}
	return nil
}

// compareDefinitions digests the packages at HEAD and at the merge base (detached worktree) and returns the
// seeds that differ.
func (g *bazelGraph) compareDefinitions(mergeBase string, pkgs []string) ([]string, error) {
	head, err := g.buildText(g.root, pkgs)
	if err != nil {
		return nil, err
	}
	dir, cleanup, err := g.baseWorktree(mergeBase)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	base, err := g.buildText(dir, pkgs)
	if err != nil {
		return nil, err
	}
	var seeds []string
	for _, p := range pkgs {
		names, err := changedRules(base[p], head[p])
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			seeds = append(seeds, p+":"+n)
		}
	}
	return seeds, nil
}

// baseWorktree checks the merge base out into a throwaway detached worktree outside the repository. A killed
// run leaves only a worktree that `git worktree prune` removes; the working tree is never touched.
func (g *bazelGraph) baseWorktree(mergeBase string) (string, func(), error) {
	parent := g.scratch
	if parent == "" {
		var err error
		if parent, err = os.UserCacheDir(); err != nil {
			parent = os.TempDir()
		}
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(parent, "affected-base-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		_, _ = g.runIn(dir, g.bazel, "shutdown")
		_, _ = g.git("worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
	}
	if _, err := g.git("worktree", "add", "--detach", "--force", dir, mergeBase); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, cleanup, nil
}

func (g *bazelGraph) buildText(dir string, pkgs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pkgs {
		b, err := g.runIn(dir, g.bazel, g.queryArgs("--output=build", p+":all")...)
		if err != nil {
			return nil, fmt.Errorf("query %s:all: %w", p, err)
		}
		out[p] = string(b)
	}
	return out, nil
}

func (g *bazelGraph) git(args ...string) (string, error) {
	b, err := g.runIn(g.root, "git", append([]string{"-C", g.root}, args...)...)
	return string(b), err
}

// runIn executes a command in dir; tests replace g.exec so they need neither git nor Bazel.
func (g *bazelGraph) runIn(dir, name string, args ...string) ([]byte, error) {
	if g.exec != nil {
		return g.exec(dir, name, args...)
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	return cmd.Output()
}

func (g *bazelGraph) run(name string, args ...string) ([]byte, error) {
	return g.runIn(g.root, name, args...)
}

func (g *bazelGraph) readModuleText() string {
	var sb strings.Builder
	for _, f := range []string{"MODULE.bazel", ".bazelrc", "WORKSPACE", "WORKSPACE.bazel"} {
		if b, err := os.ReadFile(filepath.Join(g.root, f)); err == nil {
			sb.Write(b)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(g.root, ".bazelrc.*"))
	for _, m := range matches {
		if b, err := os.ReadFile(m); err == nil {
			sb.Write(b)
		}
	}
	return sb.String()
}
