package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeGraph is a tiny repo: //session and //config packages, //web-app, with explicit rdeps.
type fakeGraph struct {
	pkgs    []string
	files   map[string]bool
	rdeps   map[string][]string // seed -> test targets
	failAll bool
	ignored []string
	defs    []string // DefinitionSeeds result; nil means "every touched package", the pre-narrowing behaviour
	defsErr error
}

func (f fakeGraph) DefinitionSeeds(files []string) ([]string, error) {
	if f.defsErr != nil {
		return nil, f.defsErr
	}
	if f.defs != nil {
		return f.defs, nil
	}
	var out []string
	for _, p := range files {
		pkg, _ := f.PackageOf(p)
		out = append(out, pkg+":all")
	}
	return out, nil
}

func (f fakeGraph) Ignored(p string) bool {
	for _, ig := range f.ignored {
		if strings.HasPrefix(p, ig+"/") {
			return true
		}
	}
	return false
}
func (f fakeGraph) Builds(seeds []string) ([]string, error) {
	ts, err := f.Tests(seeds)
	if err != nil {
		return nil, err
	}
	for _, s := range seeds {
		ts = append(ts, f.rdeps["build:"+s]...)
	}
	return ts, nil
}

func (f fakeGraph) PackageOf(p string) (string, bool) {
	for _, pk := range f.pkgs {
		if strings.HasPrefix(p, pk+"/") {
			return "//" + pk, true
		}
	}
	return "", false
}
func (f fakeGraph) InGraph(l string) bool { return f.files[l] }
func (f fakeGraph) Tests(seeds []string) ([]string, error) {
	if f.failAll {
		return nil, errors.New("query failed")
	}
	var out []string
	for _, s := range seeds {
		out = append(out, f.rdeps[s]...)
	}
	return out, nil
}

var rules = Rules{
	Global:   []string{"MODULE.bazel", "go.mod", "go.sum", "tools/bzl/**"},
	NonBazel: []NonBazelInput{{"tests/e2e/**", []string{"e2e"}}, {"docs/registry/**", []string{"registry"}}},
}

func graph() fakeGraph {
	return fakeGraph{
		pkgs:  []string{"session", "config", "web-app/src"},
		files: map[string]bool{"//session:health.go": true, "//config:config.go": true, "//web-app/src:app.tsx": true},
		rdeps: map[string][]string{
			"//session:health.go":   {"//session:session_test", "//server/services:services_test"},
			"//session:all":         {"//session:session_test", "//server/services:services_test"},
			"//web-app/src:app.tsx": {"//web-app:jest"},
		},
	}
}

func sel(cs ...Change) Result { return Select(cs, rules, graph()) }

func TestPureFunctionSelectsRdepsTestsNoWeb(t *testing.T) {
	r := sel(Change{"session/health.go", Modified})
	want := []string{"//server/services:services_test", "//session:session_test"}
	if !reflect.DeepEqual(r.Targets, want) {
		t.Fatalf("got %v want %v", r.Targets, want)
	}
	for _, x := range r.Targets {
		if strings.HasPrefix(x, "//web-app") {
			t.Fatalf("unexpected web target %s", x)
		}
	}
}

func TestGlobalInputsForceEverything(t *testing.T) {
	for _, f := range []string{"MODULE.bazel", "go.mod", "tools/bzl/deep/x.bzl"} {
		if r := sel(Change{"session/health.go", Modified}, Change{f, Modified}); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
			t.Fatalf("%s: %v", f, r.Targets)
		}
	}
}

func TestDeletedSelectsPackageRdeps(t *testing.T) {
	r := sel(Change{"session/old.go", Deleted})
	if len(r.Targets) != 2 || r.Targets[1] != "//session:session_test" {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestDeletedPackageGoneSelectsAll(t *testing.T) {
	if r := sel(Change{"gone/old.go", Deleted}); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestRenameDeletesOldAndAddsNew(t *testing.T) {
	cs, err := ParseNameStatus(strings.NewReader("R100\tsession/a.go\tsession/health.go\nA\tconfig/config.go\n"))
	if err != nil || len(cs) != 3 || cs[0].Status != Deleted || cs[1].Path != "session/health.go" {
		t.Fatalf("%v %v", cs, err)
	}
	if r := Select(cs, rules, graph()); len(r.Targets) == 0 || r.Targets[0] == "//..." {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestNonGraphPathSelectsAll(t *testing.T) {
	if r := sel(Change{"random/unmapped.txt", Modified}); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestNonBazelInputMapsJobs(t *testing.T) {
	r := sel(Change{"tests/e2e/a.spec.ts", Modified}, Change{"docs/registry/features/x.json", Modified})
	if len(r.Targets) != 0 || !reflect.DeepEqual(r.Jobs, []string{"e2e", "registry"}) {
		t.Fatalf("got %+v", r)
	}
}

func TestUnreferencedFileInPackageFallsBackToPackage(t *testing.T) {
	r := sel(Change{"session/NOTES.md", Modified})
	if len(r.Targets) != 2 {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestWebChangeAddsE2EPrereqs(t *testing.T) {
	r := sel(Change{"web-app/src/app.tsx", Modified})
	for _, want := range []string{"//:stapler-squad", "//web-app:dist", "//web-app:jest"} {
		if !contains(r.Targets, want) {
			t.Fatalf("missing %s in %v", want, r.Targets)
		}
	}
}

func TestQueryErrorWidensNeverFails(t *testing.T) {
	g := graph()
	g.failAll = true
	if r := Select([]Change{{"session/health.go", Modified}}, rules, g); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestIgnoredPathNeitherWidensNorSelects(t *testing.T) {
	g := graph()
	g.ignored = []string{"project_plans"}
	r := Select([]Change{{"project_plans/x/plan.md", Modified}}, rules, g)
	if len(r.Targets) != 0 || len(r.Builds) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestNonBazelPathInGraphAlsoSeedsBazelTests(t *testing.T) {
	g := graph()
	g.pkgs = append(g.pkgs, "docs/registry")
	g.files["//docs/registry:features/x.json"] = true
	g.rdeps["//docs/registry:features/x.json"] = []string{"//tools/docscoverage:docscoverage_test"}
	r := Select([]Change{{"docs/registry/features/x.json", Modified}}, rules, g)
	if !reflect.DeepEqual(r.Targets, []string{"//tools/docscoverage:docscoverage_test"}) || !reflect.DeepEqual(r.Jobs, []string{"registry"}) {
		t.Fatalf("got %+v", r)
	}
}

func TestNonBazelPathOutsideGraphDoesNotWiden(t *testing.T) {
	r := sel(Change{"tests/e2e/a.spec.ts", Modified}, Change{"tests/e2e/gone.ts", Deleted})
	if len(r.Targets) != 0 || len(r.Builds) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestBuildsIncludeNonTestRdepsAndTests(t *testing.T) {
	g := graph()
	g.rdeps["build:"+"//session:health.go"] = []string{"//:stapler-squad"}
	r := Select([]Change{{"session/health.go", Modified}}, rules, g)
	if !contains(r.Builds, "//:stapler-squad") || !contains(r.Builds, "//session:session_test") {
		t.Fatalf("got %v", r.Builds)
	}
	if contains(r.Targets, "//:stapler-squad") {
		t.Fatalf("Targets must stay tests only: %v", r.Targets)
	}
}

func TestWidenedSelectionWidensBuildsToo(t *testing.T) {
	if r := sel(Change{"go.mod", Modified}); !reflect.DeepEqual(r.Builds, []string{"//..."}) {
		t.Fatalf("got %v", r.Builds)
	}
}

func TestGlobalExemptionKeepsToolSourcesOutOfWidening(t *testing.T) {
	rs := rules
	rs.Global = append(append([]string{}, rules.Global...), "!tools/bzl/**/*.go")
	g := graph()
	g.pkgs = append(g.pkgs, "tools/bzl/scoping")
	g.files["//tools/bzl/scoping:budget.go"] = true
	g.rdeps["//tools/bzl/scoping:budget.go"] = []string{"//tools/bzl/scoping:scoping_test"}
	if r := Select([]Change{{"tools/bzl/scoping/budget.go", Modified}}, rs, g); !reflect.DeepEqual(r.Targets, []string{"//tools/bzl/scoping:scoping_test"}) {
		t.Fatalf("got %v", r.Targets)
	}
	if r := Select([]Change{{"tools/bzl/other.sh", Modified}}, rs, g); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
		t.Fatalf("non-exempt tools/bzl file must still widen: %v", r.Targets)
	}
}

func TestBuildFileChangeSelectsItsPackage(t *testing.T) {
	g := graph()
	g.files["//session:BUILD.bazel"] = true // present in the graph, yet rules have no edge to it
	r := Select([]Change{{"session/BUILD.bazel", Modified}}, rules, g)
	if len(r.Targets) != 2 || r.Targets[1] != "//session:session_test" {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestIgnoredPathStillMapsNonBazelJobs(t *testing.T) {
	g := graph()
	g.ignored = []string{"tests/e2e/node_modules"}
	r := Select([]Change{{"tests/e2e/node_modules/x.js", Modified}}, rules, g)
	if !reflect.DeepEqual(r.Jobs, []string{"e2e"}) || len(r.Targets) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		g, p string
		ok   bool
	}{
		{"tools/bzl/**", "tools/bzl/a/b.bzl", true},
		{"tools/bzl/**", "tools/other", false},
		{"**/BUILD.bazel", "BUILD.bazel", true},
		{"**/BUILD.bazel", "a/b/BUILD.bazel", true},
		{"*.go", "a/b.go", false},
		{".bazelrc*", ".bazelrc.ci", true},
	}
	for _, c := range cases {
		if GlobMatch(c.g, c.p) != c.ok {
			t.Errorf("GlobMatch(%q,%q) != %v", c.g, c.p, c.ok)
		}
	}
}

func TestParseNonBazelRejectsMalformed(t *testing.T) {
	if _, err := ParseNonBazel(strings.NewReader("only-one-field\n")); err == nil {
		t.Fatal("want error")
	}
}

func contains(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}

func TestRunWritesBuildsOutAndWidensOnGlobalInput(t *testing.T) {
	root := t.TempDir()
	must := func(name, body string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	must("tools/bzl/global-inputs.txt", "go.mod\n")
	must("tools/bzl/non-bazel-inputs.txt", "")
	ns := must("ns.txt", "M\tgo.mod\n")
	out := filepath.Join(root, "builds.txt")
	var stdout, stderr bytes.Buffer
	if rc := run([]string{"-root", root, "-name-status", ns, "-builds-out", out}, &stdout, &stderr); rc != 0 {
		t.Fatalf("rc=%d %s", rc, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil || string(got) != "//...\n" || stdout.String() != "//...\n" {
		t.Fatalf("builds=%q stdout=%q err=%v", got, stdout.String(), err)
	}
}

func TestGatesSkipOnlyForPreciseSelections(t *testing.T) {
	web := Select([]Change{{"web-app/src/app.tsx", Modified}}, rules, graph())
	g := Gates(web, []Change{{"web-app/src/app.tsx", Modified}})
	if g["mode"] != ModeSubset || g["mcp"] != "false" || g["oracle"] != "false" || g["scanner"] != "false" || g["smoke"] != "true" {
		t.Fatalf("web change: %v", g)
	}
	mod := []Change{{"go.mod", Modified}}
	all := Gates(Select(mod, rules, graph()), mod)
	for k, v := range all {
		if k != "mode" && v != "true" || k == "mode" && v != ModeAll {
			t.Fatalf("global input must open every gate: %v", all)
		}
	}
	none := Gates(Result{}, []Change{{"tools/scanner/x.go", Modified}})
	if none["mode"] != ModeNone || none["scanner"] != "true" || none["guards"] != "false" {
		t.Fatalf("scanner path alone: %v", none)
	}
	sess := Gates(Select([]Change{{"session/health.go", Modified}}, rules, graph()), nil)
	if sess["guards"] != "true" || sess["mcp"] != "false" {
		t.Fatalf("session change: %v", sess)
	}
	if w := Gates(Result{Targets: []string{"//web-app:jest"}, Builds: []string{"//web-app:jest"}}, nil); w["jest"] != "true" || w["smoke"] != "false" {
		t.Fatalf("jest only: %v", w)
	}
	if got := FormatGates(map[string]string{"b": "x", "a": "y"}); got != "a=y\nb=x\n" {
		t.Fatalf("format: %q", got)
	}
}

func TestOtelGateFollowsOverlayInputsNotMode(t *testing.T) {
	t.Parallel()
	all := Result{Builds: []string{allTargets}}
	for path, want := range map[string]string{
		"go.mod": "true", "go.sum": "true", "instrumentation/otelc/safeexec/otelc.yaml": "true",
		"executor/safeexec/safeexec.go": "true", "tools/bzl/otel_overlay/gen.sh": "true",
		".github/workflows/bazel.yml":    "true",
		"proto/session/v1/session.proto": "false", "tools/lint/go.mod": "false", "session/health.go": "false",
	} {
		if got := Gates(all, []Change{{path, Modified}})["otel"]; got != want {
			t.Errorf("%s: otel=%s, want %s", path, got, want)
		}
	}
}

func TestBuildFileSelectsOnlyChangedDefinitions(t *testing.T) {
	t.Parallel()
	g := graph()
	g.defs = []string{"//session:health_lib"}
	g.rdeps["//session:health_lib"] = []string{"//session:health_test"}
	r := Select([]Change{{"session/BUILD.bazel", Modified}}, rules, g)
	if !reflect.DeepEqual(r.Targets, []string{"//session:health_test"}) {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestBuildFileWithNoDefinitionChangeSelectsNothing(t *testing.T) {
	t.Parallel()
	g := graph()
	g.defs = []string{}
	if r := Select([]Change{{"session/BUILD.bazel", Modified}}, rules, g); len(r.Targets) != 0 || len(r.Builds) != 0 {
		t.Fatalf("a format-only BUILD edit must select nothing: %+v", r)
	}
}

func TestDefinitionQueryErrorWidens(t *testing.T) {
	t.Parallel()
	g := graph()
	g.defsErr = errors.New("base query failed")
	for _, f := range []string{"session/BUILD.bazel", "session/macro.bzl"} {
		if r := Select([]Change{{f, Modified}}, rules, g); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
			t.Fatalf("%s: %v", f, r.Targets)
		}
	}
}

func TestDeletedBzlWidens(t *testing.T) {
	t.Parallel()
	if r := sel(Change{"session/macro.bzl", Deleted}); !reflect.DeepEqual(r.Targets, []string{"//..."}) {
		t.Fatalf("got %v", r.Targets)
	}
}

func TestBzlGoesThroughDefinitions(t *testing.T) {
	t.Parallel()
	g := graph()
	g.defs = []string{"//session:gen"}
	g.rdeps["//session:gen"] = []string{"//session:gen_test"}
	if r := Select([]Change{{"session/macro.bzl", Modified}}, rules, g); !reflect.DeepEqual(r.Targets, []string{"//session:gen_test"}) {
		t.Fatalf("got %v", r.Targets)
	}
}

// repoRules loads the checked-in lists, so the tests below fail when an edit to them changes a verdict.
func repoRules(t *testing.T) Rules {
	t.Helper()
	r, err := loadRules("../../bzl/global-inputs.txt", "../../bzl/non-bazel-inputs.txt")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCheckedInGlobalInputsVerdicts(t *testing.T) {
	t.Parallel()
	r := repoRules(t)
	cases := []struct {
		path   string
		global bool
	}{
		{"MODULE.bazel", true},
		{"MODULE.bazel.lock", true},
		{".bazelrc", true},
		{".bazelrc.ci", true},
		{".bazelversion", true},
		{"go.mod", true},
		{"BUILD.bazel", false}, // root package: compared per rule, not widened
		{"tools/bzl/go_test.bzl", true},
		{"tools/bzl/toolchains/x.sh", true},
		{"tools/bazel", true},
		{".github/workflows/bazel.yml", true},
		{".github/workflows/bazel-e2e.yml", false},
		{".github/workflows/bazel-main-repair.yml", false},
		{".github/workflows/nightly.yml", false},
		{".github/workflows/e2e-full.yml", false},
		{"third_party/ghostty/ghostty_wasm.bzl", false},
		{"session/BUILD.bazel", false},
		{"web-app/BUILD.bazel", false},
		{".golangci.yml", false}, // only golangci-lint (lint.yml) reads it
	}
	for _, c := range cases {
		if got := isGlobal(r.Global, c.path); got != c.global {
			t.Errorf("isGlobal(%q) = %v, want %v", c.path, got, c.global)
		}
	}
}

// Every changed path must end in exactly one disposition: no path may be silently dropped, and a precise
// (non-widened) selection may not leave one unexamined.
func TestEveryChangedPathIsAccountedFor(t *testing.T) {
	t.Parallel()
	r := repoRules(t)
	g := graph()
	g.pkgs = append(g.pkgs, ".github", "tests/e2e", "third_party/ghostty")
	g.files["//.github:workflows/bazel-e2e.yml"] = true
	g.rdeps["//.github:workflows/bazel-e2e.yml"] = []string{"//tools/ci/workflowguards:workflowguards_test"}
	g.defs = []string{"//session:health_lib"}
	changes := []Change{
		{".github/workflows/bazel-e2e.yml", Modified},
		{".github/workflows/nightly.yml", Modified},
		{"session/BUILD.bazel", Modified},
		{"third_party/ghostty/ghostty_wasm.bzl", Modified},
		{"session/health.go", Modified},
		{"session/old.go", Deleted},
		{"tests/e2e/a.spec.ts", Modified},
		{"docs/registry/features/x.json", Modified},
		{"web-app/src/app.tsx", Modified},
	}
	res, disp := SelectExplained(changes, r, g)
	if len(res.Targets) == 1 && res.Targets[0] == allTargets {
		t.Fatalf("fixture widened: %v", res.Targets)
	}
	seen := map[string]bool{}
	for _, c := range changes {
		d, ok := disp[c.Path]
		if !ok || d == "" || d == DispUnreached || d == DispWiden || d == DispGlobal {
			t.Errorf("%s has disposition %q on a precise selection", c.Path, d)
		}
		seen[c.Path] = true
	}
	if len(disp) != len(seen) {
		t.Errorf("disposition map has %d paths, input has %d", len(disp), len(seen))
	}
}

func TestWorkflowOnlyChangeSelectsNothingForBazelJob(t *testing.T) {
	t.Parallel()
	r := repoRules(t)
	res := Select([]Change{{".github/workflows/bazel-e2e.yml", Modified}, {".github/workflows/e2e-full.yml", Modified}}, r, graph())
	if len(res.Builds) != 0 {
		t.Fatalf("got %+v", res)
	}
	if !contains(res.Jobs, "workflow-lint") {
		t.Fatalf("workflow-lint must still run: %v", res.Jobs)
	}
	if res = Select([]Change{{".github/workflows/bazel.yml", Modified}}, r, graph()); !reflect.DeepEqual(res.Targets, []string{"//..."}) {
		t.Fatalf("the bazel job's own workflow must stay global: %v", res.Targets)
	}
}

func TestWebEmbedRebuildDoesNotOpenServerGates(t *testing.T) {
	t.Parallel()
	res := Result{Targets: []string{"//server/web:web_test"}, Builds: []string{"//:stapler-squad", "//server/web:dist_staged", "//server/web:web", "//server/web:web_test"}}
	g := Gates(res, []Change{{"web-app/src/app.tsx", Modified}})
	if g["guards"] != "false" || g["mcp"] != "false" || g["smoke"] != "true" {
		t.Fatalf("web embed rebuild: %v", g)
	}
	res.Builds = append(res.Builds, "//server:server")
	if g := Gates(res, nil); g["guards"] != "true" {
		t.Fatalf("a real server rebuild must still open guards: %v", g)
	}
}

func TestSelect_should_MarkFailed_When_TheGraphCannotAnswer(t *testing.T) {
	t.Parallel()
	changes := []Change{{"session/a.go", Modified}}
	broken := fakeGraph{pkgs: []string{"session"}, failAll: true}
	res := Select(changes, Rules{}, broken)
	if !res.Failed || Gates(res, changes)["failed"] != "true" {
		t.Errorf("a failed query must be marked: %+v", res)
	}
	// Widening for a global input is a verdict, not a failure.
	res = Select(changes, Rules{Global: []string{"session/**"}}, broken)
	if _, set := Gates(res, changes)["failed"]; set || res.Failed {
		t.Errorf("a genuine //... selection was marked failed: %+v", res)
	}
}

type exitError int

func (e exitError) Error() string { return "exit" }
func (e exitError) ExitCode() int { return int(e) }

func TestInGraph_should_RecordFailure_When_TheQueryBreaks(t *testing.T) {
	t.Parallel()
	for code, failed := range map[int]bool{bazelQueryError: false, 37: true} {
		g := &bazelGraph{root: t.TempDir(), bazel: "bazel", exec: func(string, string, ...string) ([]byte, error) {
			return nil, exitError(code)
		}}
		if g.InGraph("//a:b") || g.queryFailed != failed {
			t.Errorf("exit %d: queryFailed=%v, want %v", code, g.queryFailed, failed)
		}
	}
}

func TestRun_should_WriteFailedGate_When_AProbeBreaks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// .github/ is a non-Bazel input, so its broken InGraph probe only drops the seed: nothing widens.
	for name, text := range map[string]string{
		"BUILD.bazel": "", "global": "", "nonbazel": ".github/** lint\n", "changes": "M\t.github/x.yml\n",
		"bazel": "#!/bin/sh\nexit 37\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	gates := filepath.Join(dir, "gates")
	code := run([]string{"-root", dir, "-global-inputs", "global", "-non-bazel-inputs", "nonbazel",
		"-name-status", filepath.Join(dir, "changes"), "-bazel", filepath.Join(dir, "bazel"), "-gates-out", gates}, &out, &errOut)
	got, err := os.ReadFile(gates)
	if code != 0 || err != nil || !strings.Contains(string(got), "failed=true\n") {
		t.Errorf("code %d, err %v, gates %q\n%s", code, err, got, errOut.String())
	}
}
