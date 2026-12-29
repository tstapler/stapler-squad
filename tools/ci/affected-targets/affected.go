// Package main selects the Bazel test targets (and non-Bazel CI jobs) affected by a git diff.
//
// The selection is a pure function over a Graph, so it is testable without Bazel. Deleted, renamed-away
// and non-graph files never under-select: they widen to a package or to //... (Story 7.3).
package main

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const allTargets = "//..."

// e2ePrereqs are added to the build list whenever web-app sources change. On a PR, bazel.yml leaves
// //:stapler-squad to the smoke shard (see smokeInputs), and bazel-e2e.yml builds its own binary.
var e2ePrereqs = []string{"//:stapler-squad", "//web-app:dist"}

// ChangeStatus is the git name-status letter of one changed path.
type ChangeStatus byte

const (
	Modified ChangeStatus = 'M'
	Deleted  ChangeStatus = 'D'
)

// Change is one path in the diff. A rename is a Deleted change for the old path plus a Modified one for the new.
type Change struct {
	Path   string
	Status ChangeStatus
}

// Graph is the part of Bazel the selection needs.
type Graph interface {
	// PackageOf returns the label prefix ("//session") of the nearest enclosing BUILD package, or false when
	// the path has none or sits under a .bazelignore'd directory.
	PackageOf(p string) (string, bool)
	// InGraph reports whether the file label resolves to a target (a source file named by some rule).
	InGraph(label string) bool
	// Tests returns the test targets among the reverse dependencies of the seeds.
	Tests(seeds []string) ([]string, error)
	// Builds returns every buildable (non-manual) rule among the reverse dependencies of the seeds: the tests plus
	// the binaries, bundles and libraries a test does not depend on, which `bazel test //...` would also build.
	Builds(seeds []string) ([]string, error)
	// Ignored reports whether the path sits under a .bazelignore'd directory, which no target can read.
	Ignored(p string) bool
	// DefinitionSeeds takes the added or modified BUILD and .bzl files and returns the rdeps seeds whose
	// definition changed (labels, or "//pkg:all" when the package cannot be compared). An error widens to //....
	DefinitionSeeds(files []string) ([]string, error)
}

// Rules holds the two checked-in path lists.
type Rules struct {
	Global   []string        // globs that force //...; a `!glob` line exempts matching paths
	NonBazel []NonBazelInput // globs that select non-Bazel jobs
}

// NonBazelInput maps a glob to the CI jobs it selects.
type NonBazelInput struct {
	Glob string
	Jobs []string
}

// Result is the selection: Targets are Bazel labels, Jobs are non-Bazel job names.
type Result struct {
	Targets []string
	Jobs    []string
	// Builds is Targets plus the non-test rule rdeps; it is the //... sentinel when Targets is.
	Builds []string
}

// ParseGlobList reads one glob per line; blank lines and # comments are skipped.
func ParseGlobList(r io.Reader) ([]string, error) {
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if l := cleanLine(sc.Text()); l != "" {
			out = append(out, l)
		}
	}
	return out, sc.Err()
}

// ParseNonBazel reads `glob job[,job...]` lines.
func ParseNonBazel(r io.Reader) ([]NonBazelInput, error) {
	var out []NonBazelInput
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		l := cleanLine(sc.Text())
		if l == "" {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 2 {
			return nil, fmt.Errorf("line %d: want `glob job[,job]`, got %q", n, l)
		}
		out = append(out, NonBazelInput{Glob: f[0], Jobs: strings.Split(f[1], ",")})
	}
	return out, sc.Err()
}

func cleanLine(s string) string {
	if i := strings.Index(s, "#"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// GlobMatch matches a repo-relative path: '**' crosses directories, '*' and '?' do not.
func GlobMatch(glob, p string) bool {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case c == '*' && i+1 < len(glob) && glob[i+1] == '*':
			b.WriteString(".*")
			i++
			if i+1 < len(glob) && glob[i+1] == '/' {
				i++
				b.WriteString("(?:/)?")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String()).MatchString(p)
}

// isGlobal reports whether a path forces //...: it matches a Global glob and no `!` exemption.
func isGlobal(globs []string, p string) bool {
	hit := false
	for _, g := range globs {
		if ex, ok := strings.CutPrefix(g, "!"); ok {
			if GlobMatch(ex, p) {
				return false
			}
		} else if GlobMatch(g, p) {
			hit = true
		}
	}
	return hit
}

// Disposition names what Select did with one changed path; every path gets exactly one.
type Disposition string

const (
	DispGlobal     Disposition = "global"     // forced //...
	DispIgnored    Disposition = "ignored"    // under .bazelignore: only a non-Bazel job can care
	DispDefinition Disposition = "definition" // BUILD or .bzl: only the targets whose definition changed
	DispNonBazel   Disposition = "non-bazel"  // mapped to a CI job; seeded too when the graph names the file
	DispSeed       Disposition = "seed"       // file label or package rdeps
	DispWiden      Disposition = "widen"      // not in the graph or a query failed: //...
	DispUnreached  Disposition = "unreached"  // never examined because an earlier path already widened
)

// Select computes the affected set. Any error from the graph widens to //... instead of failing.
func Select(changes []Change, rules Rules, g Graph) Result {
	res, _ := SelectExplained(changes, rules, g)
	return res
}

// SelectExplained is Select plus the per-path disposition. On a widened result paths after the trigger are
// DispUnreached; on a precise one every path has a real disposition.
func SelectExplained(changes []Change, rules Rules, g Graph) (Result, map[string]Disposition) {
	disp := make(map[string]Disposition, len(changes))
	for _, c := range changes {
		disp[c.Path] = DispUnreached
	}
	jobs := map[string]bool{}
	seeds := map[string]bool{}
	var defFiles []string
	webChanged := false
	widen := func() (Result, map[string]Disposition) {
		return Result{Targets: []string{allTargets}, Builds: []string{allTargets}, Jobs: jobNames(jobs, rules, changes)}, disp
	}
	for _, c := range changes {
		if isGlobal(rules.Global, c.Path) {
			disp[c.Path] = DispGlobal
			return widen()
		}
		if strings.HasPrefix(c.Path, "web-app/src/") {
			webChanged = true
		}
		mapped := nonBazelJobs(rules, c.Path)
		for _, j := range mapped {
			jobs[j] = true
		}
		if g.Ignored(c.Path) {
			disp[c.Path] = DispIgnored
			continue // no target can read it; only a non-Bazel job can care
		}
		if isDefinitionFile(c) {
			disp[c.Path] = DispDefinition
			defFiles = append(defFiles, c.Path)
			continue
		}
		if c.Status == Deleted && strings.HasSuffix(c.Path, ".bzl") {
			disp[c.Path] = DispWiden
			return widen() // its loaders are unknowable once it is gone
		}
		if len(mapped) > 0 {
			disp[c.Path] = DispNonBazel
			// Some of these files are also Bazel inputs (.github workflows, docs/registry, tests/e2e helpers,
			// testdata): seed them when the graph names them, but never widen for the ones it does not.
			if seed, ok := softSeedFor(c, g); ok {
				seeds[seed] = true
			}
			continue
		}
		seed, ok := seedFor(c, g)
		if !ok {
			disp[c.Path] = DispWiden
			return widen()
		}
		disp[c.Path] = DispSeed
		seeds[seed] = true
	}
	if len(defFiles) > 0 {
		ds, err := g.DefinitionSeeds(defFiles)
		if err != nil {
			for _, f := range defFiles {
				disp[f] = DispWiden
			}
			return widen()
		}
		for _, s := range ds {
			seeds[s] = true
		}
	}
	var targets, builds []string
	if len(seeds) > 0 {
		ts, err := g.Tests(sortedKeys(seeds))
		if err != nil {
			return widen()
		}
		bs, err := g.Builds(sortedKeys(seeds))
		if err != nil {
			return widen()
		}
		targets, builds = ts, append(bs, ts...)
	}
	if webChanged {
		targets = append(targets, e2ePrereqs...)
		builds = append(builds, e2ePrereqs...)
	}
	return Result{Targets: dedupe(targets), Builds: dedupe(builds), Jobs: sortedKeys(jobs)}, disp
}

// isDefinitionFile reports a live (added or modified) BUILD or .bzl file, whose effect is the set of targets
// whose definition it changes rather than every target in its package.
func isDefinitionFile(c Change) bool {
	return c.Status != Deleted && (isBuildFile(c.Path) || strings.HasSuffix(c.Path, ".bzl"))
}

// softSeedFor seeds a path that a non-Bazel job also owns: the file label when the graph names it, the package
// of a deleted file or BUILD file, else nothing.
func softSeedFor(c Change, g Graph) (string, bool) {
	pkg, ok := g.PackageOf(c.Path)
	if !ok {
		return "", false
	}
	if c.Status == Deleted || isBuildFile(c.Path) {
		return pkg + ":all", true
	}
	label := pkg + ":" + strings.TrimPrefix(strings.TrimPrefix(c.Path, strings.TrimPrefix(pkg, "//")), "/")
	if g.InGraph(label) {
		return label, true
	}
	return "", false
}

func jobNames(jobs map[string]bool, rules Rules, changes []Change) []string {
	for _, c := range changes {
		for _, j := range nonBazelJobs(rules, c.Path) {
			jobs[j] = true
		}
	}
	return sortedKeys(jobs)
}

func nonBazelJobs(rules Rules, p string) []string {
	var out []string
	for _, nb := range rules.NonBazel {
		if GlobMatch(nb.Glob, p) {
			out = append(out, nb.Jobs...)
		}
	}
	return out
}

// seedFor picks the rdeps seed for one path: the file label, its package for a deleted or unreferenced file,
// or nothing (false) when the path is outside the graph and the caller must select //....
func seedFor(c Change, g Graph) (string, bool) {
	pkg, ok := g.PackageOf(c.Path)
	if !ok {
		return "", false
	}
	if c.Status == Deleted || isBuildFile(c.Path) {
		return pkg + ":all", true // rules do not depend on their BUILD file, so its label has no rdeps
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(c.Path, strings.TrimPrefix(pkg, "//")), "/")
	label := pkg + ":" + rel
	if g.InGraph(label) {
		return label, true
	}
	return pkg + ":all", true
}

func isBuildFile(p string) bool {
	b := path.Base(p)
	return b == "BUILD" || b == "BUILD.bazel"
}

// ParseNameStatus parses `git diff --name-status` lines (M/A/D/R<score>/C<score>, tab separated).
func ParseNameStatus(r io.Reader) ([]Change, error) {
	var out []Change
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Split(strings.TrimRight(sc.Text(), "\r\n"), "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		switch f[0][0] {
		case 'D':
			out = append(out, Change{path.Clean(f[1]), Deleted})
		case 'R':
			if len(f) < 3 {
				return nil, fmt.Errorf("rename line needs two paths: %q", sc.Text())
			}
			out = append(out, Change{path.Clean(f[1]), Deleted}, Change{path.Clean(f[2]), Modified})
		default:
			out = append(out, Change{path.Clean(f[len(f)-1]), Modified})
		}
	}
	return out, sc.Err()
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupe(in []string) []string {
	m := map[string]bool{}
	for _, s := range in {
		m[s] = true
	}
	return sortedKeys(m)
}

// Mode names how much of the graph a selection covers.
const (
	ModeAll    = "all"    // //... (push, a global input, or any doubt)
	ModeSubset = "subset" // the selected targets only
	ModeNone   = "none"   // nothing Bazel builds is affected
)

// gatePrefixes maps each optional (advisory) CI step to the label prefixes whose rebuild it exercises.
var gatePrefixes = map[string][]string{
	"mcp":    {"//server/mcp:", "//server/mcp/"},
	"jest":   {"//web-app:jest"},
	"guards": {"//server:", "//server/", "//session:", "//session/", "//cmd/", "//pkg/"},
	"oracle": {"//testutil/gitoracle", "//session/git/", "//session/gitwiring"},
}

// webEmbedPrefix is the embedded web UI. A web-only change rebuilds it, but no gated Go package imports it
// (scoping boundaries: `server !server/web`), so it must not open the "//server/" gates.
const webEmbedPrefix = "//server/web:"

// scannerPrefix is a separate Go module Bazel does not build, so it is gated on changed paths.
const scannerPrefix = "tools/scanner/"

// otelOverlayInputs are what tools/bzl/otel_overlay/gen.sh's output depends on: module versions (and the Go
// toolchain line), the custom rule and the package it hooks, the script and committed overlay, and the workflow
// step that runs the check. Gated on changed paths, so a selection widened by an unrelated input skips it.
var otelOverlayInputs = []string{
	"go.mod", "go.sum", "instrumentation/otelc/**", "executor/safeexec/**", "tools/bzl/otel_overlay/**",
	".github/workflows/bazel.yml",
}

// smokeInputs are what can break the otelc weave of //:stapler-squad apart from ordinary source edits:
// dependencies and toolchain, the instrumentation and the build rules. Other weave breaks surface on main.
var smokeInputs = []string{
	"go.mod", "go.sum", "MODULE.bazel", "MODULE.bazel.lock", ".bazelrc", ".bazelversion", "BUILD.bazel",
	"tools/bzl/**", "server/web/BUILD.bazel", "instrumentation/**", "executor/safeexec/**", "telemetry/**", "third_party/**", ".github/workflows/bazel.yml",
}

// Gates returns the mode and, per optional CI step, whether the selection touches what it exercises.
// ModeAll turns every rule-based gate, scanner and smoke on. "otel" depends only on the changed paths.
func Gates(res Result, changes []Change) map[string]string {
	mode := ModeSubset
	switch {
	case len(res.Builds) == 1 && res.Builds[0] == allTargets:
		mode = ModeAll
	case len(res.Builds) == 0:
		mode = ModeNone
	}
	out := map[string]string{"mode": mode}
	on := func(b bool) string { return fmt.Sprint(b || mode == ModeAll) }
	for name, prefixes := range gatePrefixes {
		hit := false
		for _, b := range res.Builds {
			if strings.HasPrefix(b, webEmbedPrefix) {
				continue
			}
			for _, pre := range prefixes {
				hit = hit || strings.HasPrefix(b, pre)
			}
		}
		out[name] = on(hit)
	}
	scanner := false
	for _, c := range changes {
		scanner = scanner || strings.HasPrefix(c.Path, scannerPrefix)
	}
	out["scanner"] = on(scanner)
	touches := func(globs []string) bool {
		return slices.ContainsFunc(changes, func(c Change) bool {
			return slices.ContainsFunc(globs, func(g string) bool { return GlobMatch(g, c.Path) })
		})
	}
	out["smoke"] = on(touches(smokeInputs))
	out["otel"] = fmt.Sprint(touches(otelOverlayInputs))
	return out
}

// FormatGates renders Gates as sorted key=value lines, the GITHUB_OUTPUT format.
func FormatGates(g map[string]string) string {
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, g[k])
	}
	return b.String()
}
