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
	all := Gates(Select([]Change{{"go.mod", Modified}}, rules, graph()), nil)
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
	if sv := Gates(Select([]Change{{"server/services/x.go", Modified}}, rules, graph()), nil); sv["services"] == "" {
		t.Fatalf("services gate missing: %v", sv)
	}
	if got := FormatGates(map[string]string{"b": "x", "a": "y"}); got != "a=y\nb=x\n" {
		t.Fatalf("format: %q", got)
	}
}
