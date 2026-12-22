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

func TestTouchesOpaque(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"+exports_files([\"x\"])":              true,
		"-    package_group(name = \"g\")":     true,
		"+package(default_visibility = [])":    true,
		"+    srcs = [\"a.go\"],":              false,
		"+++ b/pkg/BUILD.bazel":                false,
		"+  deps = [\"//pkg:package_thing\"],": false,
	}
	for line, want := range cases {
		if got := touchesOpaque(line); got != want {
			t.Errorf("touchesOpaque(%q) = %v, want %v", line, got, want)
		}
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
		{"a/go_toolchains.bzl", "def toolchain_setup(): pass", "", true},
		{"a/m.bzl", "def f(): pass", `use_repo_rule("//a:m.bzl", "x")`, true},
	}
	for _, c := range cases {
		if got := bzlRisky(c.name, c.body, c.module); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

// fakeRepo is an in-memory stand-in for git and Bazel, so these tests need neither binary. files is the working
// tree, commits maps a commit to its tree; `query --output=build //pkg:all` prints pkg/BUILD.bazel (fixtures are
// written in the printed form) followed by third_party/m.bzl, standing in for a macro body; rbuildfiles lists rb.
type fakeRepo struct {
	root      string
	headText  map[string]string
	base      map[string]string
	rb        []string
	failQuery bool
}

func (f *fakeRepo) disk(rel string) string {
	b, _ := os.ReadFile(filepath.Join(f.root, rel))
	return string(b)
}

func (f *fakeRepo) exec(name string, args ...string) ([]byte, error) {
	if name == "git" {
		args = args[2:] // -C root
		switch args[0] {
		case "merge-base":
			return []byte("BASE\n"), nil
		case "cat-file":
			if _, ok := f.base[strings.TrimPrefix(args[2], "BASE:")]; ok {
				return nil, nil
			}
			return nil, errors.New("absent")
		case "show":
			return []byte(f.base[strings.TrimPrefix(args[1], "BASE:")]), nil
		case "diff":
			return []byte(lineDiff(f.base[args[len(args)-1]], f.headText[args[len(args)-1]])), nil
		}
		return nil, errors.New("unexpected git " + args[0])
	}
	last := args[len(args)-1]
	if f.failQuery {
		return nil, errors.New("query failed")
	}
	if strings.HasPrefix(last, "--query_file=") {
		var out string
		for _, p := range f.rb {
			out += "//" + p + ":BUILD.bazel\n"
		}
		return []byte(out), nil
	}
	pkg := strings.TrimSuffix(strings.TrimPrefix(last, "//"), ":all")
	return []byte(f.disk(pkg+"/BUILD.bazel") + f.disk("third_party/m.bzl")), nil
}

// lineDiff renders every differing line as a -U0 style +/- pair; enough for touchesOpaque.
func lineDiff(a, b string) string {
	var out string
	for _, l := range strings.Split(a, "\n") {
		if !strings.Contains(b, l) {
			out += "-" + l + "\n"
		}
	}
	for _, l := range strings.Split(b, "\n") {
		if !strings.Contains(a, l) {
			out += "+" + l + "\n"
		}
	}
	return out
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
	return &fakeRepo{root: root, headText: head, base: base}, root
}

func rule(kind, name, srcs string) string {
	return kind + "(\n  name = \"" + name + "\",\n  srcs = [" + srcs + "],\n)\n"
}

func seedsFor(t *testing.T, f *fakeRepo, root string, files ...string) ([]string, error) {
	t.Helper()
	g := &bazelGraph{root: root, bazel: "bazel", base: "main", exec: f.exec}
	return g.DefinitionSeeds(files)
}

func TestDefinitionSeedsNarrowToEditedRuleAndRestoreHead(t *testing.T) {
	t.Parallel()
	baseB := rule("go_library", "lib", `"a.go"`) + rule("go_test", "lib_test", `"a_test.go"`)
	headB := rule("go_library", "lib", `"a.go", "b.go"`) + rule("go_test", "lib_test", `"a_test.go"`)
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": baseB}, map[string]string{"pkg/BUILD.bazel": headB})
	got, err := seedsFor(t, f, root, "pkg/BUILD.bazel")
	if err != nil || !reflect.DeepEqual(got, []string{"//pkg:lib"}) {
		t.Fatalf("got %v %v", got, err)
	}
	if f.disk("pkg/BUILD.bazel") != headB {
		t.Fatalf("head BUILD not restored: %q", f.disk("pkg/BUILD.bazel"))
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
	t.Parallel()
	f, root := newRepo(t, map[string]string{}, map[string]string{"newpkg/BUILD.bazel": rule("go_library", "l", `"a.go"`)})
	got, err := seedsFor(t, f, root, "newpkg/BUILD.bazel")
	if err != nil || !reflect.DeepEqual(got, []string{"//newpkg:all"}) {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestDefinitionSeedsOpaqueEditWidens(t *testing.T) {
	t.Parallel()
	r := rule("go_library", "lib", `"a.go"`)
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": r + "exports_files([\"a\"])\n"}, map[string]string{"pkg/BUILD.bazel": r})
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("want error: exports_files is not in the digest")
	}
}

func TestDefinitionSeedsQueryFailureWidensAndStillRestores(t *testing.T) {
	t.Parallel()
	baseB, headB := rule("go_library", "lib", `"a.go"`), rule("go_library", "lib", `"b.go"`)
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": baseB}, map[string]string{"pkg/BUILD.bazel": headB})
	n := 0
	g := &bazelGraph{root: root, bazel: "bazel", base: "main", exec: func(name string, args ...string) ([]byte, error) {
		if name == "bazel" {
			if n++; n == 2 { // the base-state query, with base text swapped in
				return nil, errors.New("base query failed")
			}
		}
		return f.exec(name, args...)
	}}
	if _, err := g.DefinitionSeeds([]string{"pkg/BUILD.bazel"}); err == nil {
		t.Fatal("want error")
	}
	if f.disk("pkg/BUILD.bazel") != headB {
		t.Fatalf("head BUILD not restored after failure: %q", f.disk("pkg/BUILD.bazel"))
	}
}

// The fake appends third_party/m.bzl to every package's output, standing in for a macro whose body changes
// the rules it expands to.
func TestDefinitionSeedsBzlFansOutToLoadingPackages(t *testing.T) {
	t.Parallel()
	pkgB := rule("go_library", "lib", `"a.go"`)
	headM := rule("go_library", "gen", `"y"`)
	f, root := newRepo(t,
		map[string]string{"third_party/m.bzl": rule("go_library", "gen", `"x"`)},
		map[string]string{"pkg/BUILD.bazel": pkgB, "third_party/m.bzl": headM})
	f.rb = []string{"pkg"}
	got, err := seedsFor(t, f, root, "third_party/m.bzl")
	if err != nil || !reflect.DeepEqual(got, []string{"//pkg:gen"}) {
		t.Fatalf("got %v %v", got, err)
	}
	if f.disk("third_party/m.bzl") != headM {
		t.Fatalf("head .bzl not restored: %q", f.disk("third_party/m.bzl"))
	}
}

func TestDefinitionSeedsRiskyBzlAndUnloadedBzlWiden(t *testing.T) {
	t.Parallel()
	f, root := newRepo(t, map[string]string{"t/r.bzl": "x = 1\n", "t/ok.bzl": "def f(): pass\n"},
		map[string]string{"t/BUILD.bazel": "", "t/r.bzl": "x = repository_rule(impl)\n", "t/ok.bzl": "def f(a): pass\n"})
	f.rb = []string{"t"}
	if _, err := seedsFor(t, f, root, "t/r.bzl"); err == nil {
		t.Fatal("repository rule .bzl must widen")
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
