package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const headBuild = `# /w/pkg/BUILD.bazel:3:11
go_library(
  name = "lib",
  srcs = ["a.go", "b.go"],
  visibility = ["//visibility:public"],
)
# /w/pkg/BUILD.bazel:9:8
go_test(
  name = "lib_test",
  srcs = ["a_test.go"],
  generator_name = "lib_test",
  generator_location = "pkg/BUILD.bazel:9:8",
)
# Rule lib_test instantiated at (most recent call last):
#   /w/pkg/BUILD.bazel:9:8 in <toplevel>
`

func TestRuleDigestsIgnoreLocationsAndGeneratorLocation(t *testing.T) {
	t.Parallel()
	shifted := strings.ReplaceAll(strings.ReplaceAll(headBuild, ":3:11", ":30:11"), "BUILD.bazel:9:8", "BUILD.bazel:90:8")
	a, ak := ruleDigests(headBuild)
	b, _ := ruleDigests(shifted)
	if len(a) != 2 || ak["lib"] != "go_library" || !reflect.DeepEqual(a, b) {
		t.Fatalf("digests must survive line shifts: %v vs %v", a, b)
	}
}

func TestChangedRulesReportsEditedAndAddedOnly(t *testing.T) {
	t.Parallel()
	head := strings.Replace(headBuild, `"b.go"`, `"b.go", "c.go"`, 1) + `
go_binary(
  name = "bin",
  srcs = ["m.go"],
)
`
	got, err := changedRules(headBuild, head)
	if err != nil || !reflect.DeepEqual(got, []string{"bin", "lib"}) {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestChangedRulesIdenticalAndRemovedSelectNothing(t *testing.T) {
	t.Parallel()
	if got, err := changedRules(headBuild, headBuild); err != nil || len(got) != 0 {
		t.Fatalf("got %v %v", got, err)
	}
	removed := strings.Split(headBuild, "# /w/pkg/BUILD.bazel:9:8")[0]
	if got, err := changedRules(headBuild, removed); err != nil || len(got) != 0 {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestChangedRulesBuildConfiguringKindWidens(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"toolchain", "platform", "constraint_value", "config_setting", "go_toolchain"} {
		head := headBuild + "\n" + kind + "(\n  name = \"cfg\",\n)\n"
		if _, err := changedRules(headBuild, head); err == nil {
			t.Errorf("%s: want error", kind)
		}
	}
	base := headBuild + "\ntoolchain(\n  name = \"cfg\",\n)\n"
	if _, err := changedRules(base, headBuild); err == nil {
		t.Error("removing a toolchain must widen")
	}
}

func TestOpaqueStatementsSeeWholeMultiLineStatements(t *testing.T) {
	t.Parallel()
	base := "package(\n    default_visibility = [\"//a:__pkg__\"],\n)\n" + rule("go_library", "l", `"a.go"`)
	head := "package(\n    default_visibility = [\"//a:__pkg__\", \"//b:__pkg__\"],\n)\n" + rule("go_library", "l", `"a.go"`)
	if !opaqueChanged(base, head) {
		t.Fatal("an interior edit of a multi-line package() must be seen")
	}
	if opaqueChanged(base, "# c\n"+strings.ReplaceAll(base, "    ", "  ")) {
		t.Fatal("whitespace and comments are not a change")
	}
	for _, stmt := range []string{"exports_files([\n  \"a\",\n])\n", "package_group(\n  name = \"g\",\n  packages = [\"//x\"],\n)\n", "licenses([\"notice\"])\n"} {
		if !opaqueChanged(stmt, strings.Replace(stmt, "a", "b", 1)) && !opaqueChanged(stmt, stmt+stmt) {
			t.Errorf("not detected: %q", stmt)
		}
	}
	if opaqueChanged(rule("go_library", "l", `"a.go"`), rule("go_library", "l", `"b.go"`)) {
		t.Fatal("rule edits are the digest's job")
	}
	if got := opaqueStatements("x = \"package(\"\nexports_files([\"#a\"])\n"); len(got) != 1 {
		t.Fatalf("strings and # inside strings: %v", got)
	}
}

func TestBzlRisky(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, body, module string
		want               bool
	}{
		{"a/m.bzl", "def f(): pass", "", false},
		{"a/m.bzl", "x = repository_rule(impl)", "", true},
		{"a/m.bzl", "ext = module_extension(impl)", "", true},
		{"a/m.bzl", "r = rule(implementation = _impl)", "", true},
		{"a/m.bzl", "a = aspect(implementation = _impl)", "", true},
		{"a/m.bzl", "t = transition(implementation = _impl, inputs = [], outputs = [])", "", true},
		{"a/go_toolchains.bzl", "def toolchain_setup(): pass", "", true},
		{"a/m.bzl", "def f(): pass", `use_repo_rule("//a:m.bzl", "x")`, true},
	}
	for _, c := range cases {
		if got := bzlRisky(c.name, c.module, c.body); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
	if !bzlRisky("a/m.bzl", "", "def f(): pass", "r = rule(implementation = _impl)") {
		t.Error("a rule definition in an earlier version must widen too")
	}
}

// fakeRepo is an in-memory stand-in for git and Bazel, so these tests need neither binary. The head tree is on
// disk under root; `git worktree add` materializes the base files into the requested directory. `query
// --output=build //pkg:all` prints pkg/BUILD.bazel followed by third_party/m.bzl (a macro body stand-in) from the
// directory the command ran in; `--query_file` queries answer with rb.
type fakeRepo struct {
	root     string
	base     map[string]string
	rb       []string
	calls    [][]string
	failBase bool
}

func (f *fakeRepo) disk(rel string) string {
	b, _ := os.ReadFile(filepath.Join(f.root, rel))
	return string(b)
}

func (f *fakeRepo) exec(dir, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{dir, name}, args...))
	if name == "git" {
		args = args[2:] // -C root
		switch args[0] {
		case "merge-base":
			return []byte("BASE\n"), nil
		case "show":
			if body, ok := f.base[strings.TrimPrefix(args[1], "BASE:")]; ok {
				return []byte(body), nil
			}
			return nil, errors.New("absent")
		case "worktree":
			if args[1] == "add" {
				wt := args[len(args)-2]
				for rel, body := range f.base {
					p := filepath.Join(wt, rel)
					_ = os.MkdirAll(filepath.Dir(p), 0o755)
					_ = os.WriteFile(p, []byte(body), 0o644)
				}
			}
			return nil, nil
		}
		return nil, errors.New("unexpected git " + args[0])
	}
	if len(args) > 0 && args[0] == "shutdown" {
		return nil, nil
	}
	last := args[len(args)-1]
	if strings.HasPrefix(last, "--query_file=") {
		var out string
		for _, p := range f.rb {
			out += p + "\n"
		}
		return []byte(out), nil
	}
	if f.failBase && dir != f.root {
		return nil, errors.New("base query failed")
	}
	pkg := strings.TrimSuffix(strings.TrimPrefix(last, "//"), ":all")
	read := func(rel string) string { b, _ := os.ReadFile(filepath.Join(dir, rel)); return string(b) }
	return []byte(read(pkg+"/BUILD.bazel") + read("third_party/m.bzl")), nil
}

func newRepo(t *testing.T, base, head map[string]string) (*fakeRepo, string) {
	t.Helper()
	root := t.TempDir()
	for f, body := range head {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &fakeRepo{root: root, base: base}, root
}

func rule(kind, name, srcs string) string {
	return kind + "(\n  name = \"" + name + "\",\n  srcs = [" + srcs + "],\n)\n"
}

func seedsFor(t *testing.T, f *fakeRepo, root string, files ...string) ([]string, error) {
	t.Helper()
	g := &bazelGraph{root: root, bazel: "bazel", base: "main", exec: f.exec, scratch: t.TempDir()}
	return g.DefinitionSeeds(files)
}

func TestDefinitionSeedsNarrowToEditedRuleWithoutTouchingTheTree(t *testing.T) {
	baseB := rule("go_library", "lib", `"a.go"`) + rule("go_test", "lib_test", `"a_test.go"`)
	headB := rule("go_library", "lib", `"a.go", "b.go"`) + rule("go_test", "lib_test", `"a_test.go"`)
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": baseB}, map[string]string{"pkg/BUILD.bazel": headB})
	got, err := seedsFor(t, f, root, "pkg/BUILD.bazel")
	if err != nil || !reflect.DeepEqual(got, []string{"//pkg:lib"}) {
		t.Fatalf("got %v %v", got, err)
	}
	if f.disk("pkg/BUILD.bazel") != headB {
		t.Fatal("working tree was modified")
	}
	var baseQuery bool
	for _, c := range f.calls {
		if c[1] == "bazel" && c[0] != root && strings.Contains(strings.Join(c, " "), "--output=build") {
			baseQuery = true
		}
		if c[1] == "git" && (strings.Contains(strings.Join(c, " "), "checkout") || strings.Contains(strings.Join(c, " "), "stash")) {
			t.Fatalf("tree-mutating git call: %v", c)
		}
	}
	if !baseQuery {
		t.Fatalf("base must be queried in the detached worktree: %v", f.calls)
	}
}

func TestDefinitionSeedsFormatOnlyEditSelectsNothing(t *testing.T) {
	t.Parallel()
	r := rule("go_library", "lib", `"a.go"`)
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": r}, map[string]string{"pkg/BUILD.bazel": "# reformatted\n" + r})
	if got, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err != nil || len(got) != 0 {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestDefinitionSeedsNewPackageSelectsAll(t *testing.T) {
	f, root := newRepo(t, map[string]string{}, map[string]string{"newpkg/BUILD.bazel": rule("go_library", "l", `"a.go"`)})
	got, err := seedsFor(t, f, root, "newpkg/BUILD.bazel")
	if err != nil || !reflect.DeepEqual(got, []string{"//newpkg:all"}) {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestDefinitionSeedsMultiLineOpaqueEditWidens(t *testing.T) {
	r := rule("go_library", "lib", `"a.go"`)
	pk := func(vis string) string { return "package(\n    default_visibility = [" + vis + "],\n)\n" + r }
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": pk(`"//a:__pkg__"`)}, map[string]string{"pkg/BUILD.bazel": pk(`"//a:__pkg__", "//b:__pkg__"`)})
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("an interior edit of a multi-line package() must widen")
	}
}

func TestDefinitionSeedsBaseQueryFailureWidens(t *testing.T) {
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": rule("go_library", "lib", `"a.go"`)}, map[string]string{"pkg/BUILD.bazel": rule("go_library", "lib", `"b.go"`)})
	f.failBase = true
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("want error")
	}
}

func TestDefinitionSeedsBzlUsesUniverseAndFansOut(t *testing.T) {
	pkgB := rule("go_library", "lib", `"a.go"`)
	headM := rule("go_library", "gen", `"y"`)
	f, root := newRepo(t,
		map[string]string{"pkg/BUILD.bazel": pkgB, "third_party/m.bzl": rule("go_library", "gen", `"x"`)},
		map[string]string{"pkg/BUILD.bazel": pkgB, "third_party/m.bzl": headM})
	f.rb = []string{"//pkg:BUILD.bazel", "//third_party:m.bzl"}
	got, err := seedsFor(t, f, root, "third_party/m.bzl")
	if err != nil || !reflect.DeepEqual(got, []string{"//pkg:gen"}) {
		t.Fatalf("got %v %v", got, err)
	}
	if f.disk("third_party/m.bzl") != headM {
		t.Fatal("working tree was modified")
	}
	var seen bool
	for _, c := range f.calls {
		j := strings.Join(c, " ")
		if c[1] == "bazel" && strings.Contains(j, "--query_file=") {
			seen = strings.Contains(j, "--universe_scope=//...")
		}
	}
	if !seen {
		t.Fatalf("rbuildfiles must run with --universe_scope: %v", f.calls)
	}
}

func TestRbuildfilesArgsRecordedCommandLine(t *testing.T) {
	t.Parallel()
	got := strings.Join(rbuildfilesArgs([]string{"a/x.bzl", "b/y.bzl"}), " ")
	if got != "--universe_scope=//... --order_output=no rbuildfiles(a/x.bzl,b/y.bzl)" {
		t.Fatalf("got %q", got)
	}
}

func TestDefinitionSeedsStarlarkRuleBzlAndRuleDefiningLoaderWiden(t *testing.T) {
	f, root := newRepo(t, map[string]string{"t/r.bzl": "x = 1\n", "t/ok.bzl": "def f(): pass\n", "t/loader.bzl": "def g(): pass\n"},
		map[string]string{"t/BUILD.bazel": "", "t/r.bzl": "r = rule(implementation = _impl)\n", "t/ok.bzl": "def f(a): pass\n", "t/loader.bzl": "r = aspect(implementation = _i)\n"})
	f.rb = []string{"//t:BUILD.bazel"}
	if _, err := seedsFor(t, f, root, "t/r.bzl"); err == nil {
		t.Fatal("a .bzl that defines a rule must widen")
	}
	f.rb = []string{"//t:BUILD.bazel", "//t:loader.bzl"}
	if _, err := seedsFor(t, f, root, "t/ok.bzl"); err == nil {
		t.Fatal("a .bzl loaded by a rule-defining .bzl must widen")
	}
	f.rb = nil
	if _, err := seedsFor(t, f, root, "t/ok.bzl"); err == nil {
		t.Fatal("a .bzl no BUILD loads must widen")
	}
}

func TestRuleDigestsSkipCommentsInsideABlock(t *testing.T) {
	t.Parallel()
	a, _ := ruleDigests("go_library(\n  name = \"x\",\n  # note\n  srcs = [],\n)\n")
	b, _ := ruleDigests("go_library(\n  name = \"x\",\n  srcs = [],\n)\n")
	if len(a) != 1 || !reflect.DeepEqual(a, b) {
		t.Fatalf("%v vs %v", a, b)
	}
}

func TestDefinitionSeedsWithoutBaseErrors(t *testing.T) {
	t.Parallel()
	g := &bazelGraph{root: t.TempDir()}
	if _, err := g.DefinitionSeeds([]string{"pkg/BUILD.bazel"}); err == nil {
		t.Fatal("want error")
	}
}
