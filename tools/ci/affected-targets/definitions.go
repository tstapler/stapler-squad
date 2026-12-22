package main

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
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

// opaqueTop lists BUILD statements that Bazel's `query --output=build //pkg:all` does not print.
var opaqueTop = []string{"exports_files(", "package_group(", "package(", "licenses("}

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
			return nil, fmt.Errorf("rule %s (%s) configures the build; selecting //...", name, hk[name])
		}
		out = append(out, name)
	}
	for name, k := range bk {
		if _, kept := hd[name]; !kept && riskyKind.MatchString(k) {
			return nil, fmt.Errorf("removed rule %s (%s) configured the build; selecting //...", name, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

// touchesOpaque reports whether a BUILD diff (git diff -U0 text) edits a statement the digest cannot see.
func touchesOpaque(diff string) bool {
	for _, line := range strings.Split(diff, "\n") {
		if len(line) < 2 || (line[0] != '+' && line[0] != '-') || strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		body := strings.TrimSpace(line[1:])
		for _, tok := range opaqueTop {
			if strings.Contains(body, tok) {
				return true
			}
		}
	}
	return false
}

// bzlRisky reports whether a .bzl is consumed outside the BUILD load graph (module extensions, repository
// rules, toolchain definitions, or any label named by MODULE.bazel and the .bazelrc files).
func bzlRisky(rel string, content, moduleText string) bool {
	if strings.Contains(content, "repository_rule(") || strings.Contains(content, "module_extension(") || strings.Contains(content, "toolchain") {
		return true
	}
	return strings.Contains(moduleText, path.Base(rel))
}

// DefinitionSeeds narrows each changed BUILD or .bzl to the targets whose definition Bazel prints differently
// at the merge base and at HEAD. The base text comes from temporarily swapping the base versions of the changed
// files into the tree (same output base, so only the touched packages reload); the head files are restored
// from memory on every exit path.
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
	pkgs := map[string]bool{}
	var bzls, swap []string
	newPkg := map[string]bool{}
	for _, f := range files {
		_, absent := g.git("cat-file", "-e", mergeBase+":"+f)
		switch {
		case strings.HasSuffix(f, ".bzl"):
			raw, err := os.ReadFile(filepath.Join(g.root, f))
			if err != nil {
				return nil, err
			}
			if bzlRisky(f, string(raw), moduleText) {
				return nil, fmt.Errorf("%s is consumed outside BUILD loads", f)
			}
			bzls = append(bzls, f)
			if absent != nil {
				continue // added: no base text to swap in, and no BUILD loaded it at base
			}
			swap = append(swap, f)
		default:
			pkg, ok := g.PackageOf(f)
			if !ok {
				return nil, fmt.Errorf("no package for %s", f)
			}
			pkgs[pkg] = true
			if absent != nil {
				newPkg[pkg] = true
				continue
			}
			diff, err := g.git("diff", "-U0", mergeBase, "HEAD", "--", f)
			if err != nil || touchesOpaque(diff) {
				return nil, fmt.Errorf("%s edits statements the digest cannot compare", f)
			}
			swap = append(swap, f)
		}
	}
	if len(bzls) > 0 {
		lo, err := g.query("rbuildfiles(" + strings.Join(bzls, ",") + ")")
		if err != nil {
			return nil, err
		}
		if len(lo) == 0 {
			return nil, fmt.Errorf("no BUILD file loads %v", bzls)
		}
		for _, l := range lo {
			if p, ok := strings.CutSuffix(l, ":BUILD.bazel"); ok {
				pkgs[p] = true
			} else if p, ok := strings.CutSuffix(l, ":BUILD"); ok {
				pkgs[p] = true
			}
		}
	}
	var seeds []string
	var compare []string
	for p := range pkgs {
		if newPkg[p] || len(pkgs) > maxComparedPackages {
			seeds = append(seeds, p+":all")
		} else {
			compare = append(compare, p)
		}
	}
	sort.Strings(compare)
	if len(compare) == 0 {
		sort.Strings(seeds)
		return seeds, nil
	}
	head, err := g.buildText(compare)
	if err != nil {
		return nil, err
	}
	base, err := g.baseBuildText(mergeBase, swap, compare)
	if err != nil {
		return nil, err
	}
	for _, p := range compare {
		names, err := changedRules(base[p], head[p])
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			seeds = append(seeds, p+":"+n)
		}
	}
	sort.Strings(seeds)
	return seeds, nil
}

func (g *bazelGraph) buildText(pkgs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pkgs {
		b, err := g.run(g.bazel, g.queryArgs("--output=build", p+":all")...)
		if err != nil {
			return nil, fmt.Errorf("query %s:all: %w", p, err)
		}
		out[p] = string(b)
	}
	return out, nil
}

// baseBuildText queries with the base version of every swapped file in place, restoring head on return.
func (g *bazelGraph) baseBuildText(mergeBase string, swap, pkgs []string) (m map[string]string, err error) {
	saved := map[string][]byte{}
	defer func() {
		for f, b := range saved {
			if werr := os.WriteFile(filepath.Join(g.root, f), b, 0o644); werr != nil && err == nil {
				err = fmt.Errorf("restoring %s: %w", f, werr)
			}
		}
	}()
	for _, f := range swap {
		cur, rerr := os.ReadFile(filepath.Join(g.root, f))
		if rerr != nil {
			return nil, rerr
		}
		old, gerr := g.git("show", mergeBase+":"+f)
		if gerr != nil {
			return nil, gerr
		}
		saved[f] = cur
		if werr := os.WriteFile(filepath.Join(g.root, f), []byte(old), 0o644); werr != nil {
			return nil, werr
		}
	}
	return g.buildText(pkgs)
}

func (g *bazelGraph) git(args ...string) (string, error) {
	b, err := g.run("git", append([]string{"-C", g.root}, args...)...)
	return string(b), err
}

// run executes a command in the repository root; tests replace g.exec so they need neither git nor Bazel.
func (g *bazelGraph) run(name string, args ...string) ([]byte, error) {
	if g.exec != nil {
		return g.exec(name, args...)
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = g.root
	return cmd.Output()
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
