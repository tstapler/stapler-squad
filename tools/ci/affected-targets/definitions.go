package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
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
var starlarkRuleDef = regexp.MustCompile(`\b(rule|aspect|transition|repository_rule|module_extension|exec_transition)\b|\bimplementation\s*=|analysistest\.make|toolchain`)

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
// on it must have been edited too, and the bazel job's graph-wide analysis catches a dangling label.
func changedRules(base, head string) ([]string, error) {
	bd, bk := ruleDigests(base)
	hd, hk := ruleDigests(head)
	var out []string
	for name, d := range hd {
		if bd[name] == d {
			continue
		}
		if riskyKind.MatchString(hk[name]) {
			return nil, fmt.Errorf("%w: rule %s (%s) configures the build", errWiden, name, hk[name])
		}
		out = append(out, name)
	}
	for name, k := range bk {
		if _, kept := hd[name]; !kept && riskyKind.MatchString(k) {
			return nil, fmt.Errorf("%w: removed rule %s (%s) configured the build", errWiden, name, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

// opaqueChanged reports whether the opaque statements differ between two versions of a BUILD file.
func opaqueChanged(base, head string) bool {
	return !reflect.DeepEqual(statementsCalling(base, opaqueTop), statementsCalling(head, opaqueTop))
}

// loadsChanged returns the .bzl paths named by load() statements that differ between two versions of a BUILD file
// in pkgDir (workspace-relative), or ok=false when a loaded label cannot be mapped to a workspace path.
func loadsChanged(base, head, pkgDir string) (paths []string, ok bool) {
	bl, hl := statementsCalling(base, map[string]bool{"load": true}), statementsCalling(head, map[string]bool{"load": true})
	if reflect.DeepEqual(bl, hl) {
		return nil, true
	}
	seen := map[string]bool{}
	for _, st := range append(bl, hl...) {
		lbl := firstString(st)
		var p string
		switch {
		case strings.HasPrefix(lbl, "//"):
			pkg, name, found := strings.Cut(strings.TrimPrefix(lbl, "//"), ":")
			if !found {
				return nil, false
			}
			p = path.Join(pkg, name)
		case strings.HasPrefix(lbl, ":"):
			p = path.Join(pkgDir, lbl[1:])
		default:
			return nil, false // external repository or unparsable
		}
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, true
}

// bzlRisky reports whether a .bzl defines Starlark rules, aspects, transitions or extensions (any version
// given, judged on code with comments and strings removed so a bare `_r = rule` alias is seen), or is named by
// MODULE.bazel or the .bazelrc files as a whole path or label.
func bzlRisky(rel, moduleText string, versions ...string) bool {
	for _, v := range versions {
		if starlarkRuleDef.MatchString(stripStarlark(v)) {
			return true
		}
	}
	label := bzlLabel(rel)
	return strings.Contains(moduleText, label) || strings.Contains(moduleText, rel)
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
	g.reapStale()
	moduleText := g.readModuleText()
	pkgs, newPkg := map[string]bool{}, map[string]bool{}
	var bzls, forward []string
	for _, f := range files {
		baseText, exists, err := g.baseFile(mergeBase, f)
		if err != nil {
			return nil, err
		}
		headRaw, err := os.ReadFile(filepath.Join(g.root, f))
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(f, ".bzl") {
			if bzlRisky(f, moduleText, string(headRaw), baseText) {
				return nil, fmt.Errorf("%w: %s defines rules or is consumed outside BUILD loads", errWiden, f)
			}
			bzls = append(bzls, f)
			fwd, ok := loadsChanged(baseText, string(headRaw), path.Dir(f))
			if !ok {
				return nil, fmt.Errorf("%w: %s changes a load() that cannot be mapped to a workspace file", errWiden, f)
			}
			forward = append(forward, fwd...)
			continue
		}
		pkg, ok := g.PackageOf(f)
		if !ok {
			return nil, fmt.Errorf("%w: no package for %s", errWiden, f)
		}
		pkgs[pkg] = true
		fwd, ok := loadsChanged(baseText, string(headRaw), strings.TrimPrefix(pkg, "//"))
		if !ok {
			return nil, fmt.Errorf("%w: %s changes a load() that cannot be mapped to a workspace file", errWiden, f)
		}
		forward = append(forward, fwd...)
		if !exists {
			newPkg[pkg] = true
			continue
		}
		if opaqueChanged(baseText, string(headRaw)) {
			return nil, fmt.Errorf("%w: %s edits statements the digest cannot compare", errWiden, f)
		}
	}
	if len(bzls) > 0 || len(forward) > 0 {
		if err := g.checkLoadClosure(bzls, forward, moduleText); err != nil {
			return nil, err
		}
	}
	if len(bzls) > 0 {
		if err := g.addLoaders(bzls, pkgs); err != nil {
			return nil, err
		}
	}
	var seeds, compare []string
	for _, f := range bzls {
		if lbl := bzlLabel(f); g.InGraph(lbl) {
			seeds = append(seeds, lbl) // also an input (bzl_library srcs, data) of some target
		}
	}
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

// addLoaders adds the packages whose BUILD files load the changed .bzl files (rbuildfiles reports BUILD files
// only, transitively through intermediate .bzl files) and widens when nothing loads them.
func (g *bazelGraph) addLoaders(bzls []string, pkgs map[string]bool) error {
	args := rbuildfilesArgs(bzls)
	lo, err := g.query(args[len(args)-1], args[:len(args)-1]...)
	if err != nil {
		return err
	}
	if len(lo) == 0 {
		return fmt.Errorf("%w: no BUILD file loads %v", errWiden, bzls)
	}
	for _, l := range lo {
		if pkg, name, _ := strings.Cut(l, ":"); name == "BUILD.bazel" || name == "BUILD" {
			pkgs[pkg] = true
		}
	}
	return nil
}

// checkLoadClosure widens when any .bzl a change can reach defines rules: the changed .bzl files' loaders (a
// changed helper reaches the rule that calls it) and everything newly loaded or no longer loaded, followed
// through their own loads. `--output=build` cannot show a changed implementation, so none of these may narrow.
func (g *bazelGraph) checkLoadClosure(reverse, forward []string, moduleText string) error {
	lg, err := g.buildLoadGraph()
	if err != nil {
		return err
	}
	for _, f := range lg.closure(reverse, forward) {
		raw, err := os.ReadFile(filepath.Join(g.root, f))
		if err != nil {
			return fmt.Errorf("%s is in the load closure but unreadable: %w", f, err)
		}
		if bzlRisky(f, moduleText, string(raw)) {
			return fmt.Errorf("%w: %s defines rules and is reachable from the change", errWiden, f)
		}
	}
	return nil
}

// compareDefinitions digests the packages at HEAD and at the merge base (detached worktree) and returns the
// seeds that differ.
func (g *bazelGraph) compareDefinitions(mergeBase string, pkgs []string) ([]string, error) {
	head, err := g.buildText(func(args ...string) ([]byte, error) { return g.runIn(g.root, g.bazel, args...) }, pkgs)
	if err != nil {
		return nil, err
	}
	inBase, cleanup, err := g.baseWorktree(mergeBase)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	base, err := g.buildText(inBase, pkgs)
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

// baseFile returns f's text at the merge base. A file absent there is (_, false, nil); any git failure is an
// error, so it widens instead of being mistaken for a new file.
func (g *bazelGraph) baseFile(mergeBase, f string) (string, bool, error) {
	out, err := g.git("ls-tree", "--name-only", mergeBase, "--", f)
	if err != nil {
		return "", false, fmt.Errorf("ls-tree %s: %w", f, err)
	}
	if strings.TrimSpace(out) == "" {
		return "", false, nil
	}
	text, err := g.git("show", mergeBase+":"+f)
	if err != nil {
		return "", false, fmt.Errorf("show %s: %w", f, err)
	}
	return text, true, nil
}

// reapStale removes worktrees, Bazel servers and output bases left by killed earlier runs.
func (g *bazelGraph) reapStale() {
	_, _ = g.git("worktree", "prune")
	parent := g.scratchDir()
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), baseDirPrefix) {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
			g.removeBase(filepath.Join(parent, e.Name()))
		}
	}
	_, _ = g.git("worktree", "prune")
}

const baseDirPrefix = "affected-base-"

// A base scratch directory holds the worktree and its own Bazel output base, so removing the directory cannot
// leave an output base behind. The disk and repository caches live elsewhere and survive.
const (
	baseWorktreeName   = "worktree"
	baseOutputBaseName = "output-base"
)

func outputBaseFlag(scratch string) string {
	return "--output_base=" + filepath.Join(scratch, baseOutputBaseName)
}

// removeBase stops the scratch directory's Bazel server and deletes it. It also handles the older layout, where
// the scratch directory was itself the worktree.
func (g *bazelGraph) removeBase(scratch string) {
	wt := filepath.Join(scratch, baseWorktreeName)
	if _, err := os.Stat(filepath.Join(scratch, baseOutputBaseName)); err == nil {
		_, _ = g.runIn(wt, g.bazel, outputBaseFlag(scratch), "shutdown")
	}
	_, _ = g.git("worktree", "remove", "--force", wt)
	_, _ = g.git("worktree", "remove", "--force", scratch)
	if err := removeTree(scratch); err != nil {
		fmt.Fprintf(os.Stderr, "affected-targets: could not remove %s: %v\n", scratch, err)
	}
}

// removeTree is os.RemoveAll for trees with read-only directories, which Bazel leaves in an output base. WalkDir
// does not follow symlinks, so nothing outside the tree is changed.
func removeTree(dir string) error {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

func (g *bazelGraph) scratchDir() string {
	if g.scratch != "" {
		return g.scratch
	}
	if d, err := os.UserCacheDir(); err == nil {
		return d
	}
	return os.TempDir()
}

// bazelRun runs a Bazel command in one of the two compared workspaces.
type bazelRun func(args ...string) ([]byte, error)

// baseWorktree checks the merge base out into a throwaway detached worktree outside the repository and returns
// a runner for Bazel commands there; cleanup removes the worktree and its output base. An interrupt cleans up
// too, after the command in flight ends. A killed run's directory waits for reapStale in a later DefinitionSeeds. The working tree is never touched.
func (g *bazelGraph) baseWorktree(mergeBase string) (bazelRun, func(), error) {
	parent := g.scratchDir()
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, nil, err
	}
	sigs := make(chan os.Signal, 1)
	watched := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // Notify would undo nohup
		watched = append(watched, syscall.SIGHUP)
	}
	signal.Notify(sigs, watched...)
	scratch, err := os.MkdirTemp(parent, baseDirPrefix)
	if err != nil {
		signal.Stop(sigs)
		return nil, nil, err
	}
	dir := filepath.Join(scratch, baseWorktreeName)
	// mu makes removal wait for the command in flight and refuses later ones, which would recreate the output base.
	var mu sync.Mutex
	var once sync.Once
	removed := false
	remove := func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			removed = true
			g.removeBase(scratch)
		})
	}
	run := func(args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if removed {
			return nil, fmt.Errorf("base worktree already removed")
		}
		return g.runIn(dir, g.bazel, append([]string{outputBaseFlag(scratch)}, args...)...)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-sigs:
			remove()
			os.Exit(1)
		case <-done:
		}
	}()
	var stop sync.Once
	cleanup := func() {
		remove()
		stop.Do(func() { signal.Stop(sigs); close(done) })
	}
	if _, err := g.git("worktree", "add", "--detach", "--force", dir, mergeBase); err != nil {
		cleanup()
		return nil, nil, err
	}
	return run, cleanup, nil
}

func (g *bazelGraph) buildText(run bazelRun, pkgs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pkgs {
		b, err := run(g.queryArgs("--output=build", p+":all")...)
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
