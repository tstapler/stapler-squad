package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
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
	if got := statementsCalling("x = \"package(\"\nexports_files([\"#a\"])\n", opaqueTop); len(got) != 1 {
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
	defaultOutputRoot string // when set, base-worktree Bazel commands create an output base
	root              string
	base              map[string]string
	rb                []string
	calls             [][]string
	failBase          bool
	gitFails          bool
	inGraph           bool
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
		case "ls-tree":
			if f.gitFails {
				return nil, errors.New("fatal: not a git repository")
			}
			if _, ok := f.base[args[len(args)-1]]; ok {
				return []byte(args[len(args)-1] + "\n"), nil
			}
			return nil, nil
		case "show":
			return []byte(f.base[strings.TrimPrefix(args[1], "BASE:")]), nil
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
	outputBase := ""
	if len(args) > 0 && strings.HasPrefix(args[0], "--output_base=") {
		outputBase, args = strings.TrimPrefix(args[0], "--output_base="), args[1:]
	}
	if dir != f.root && f.defaultOutputRoot != "" {
		f.writeOutputBase(dir, outputBase)
	}
	if len(args) > 0 && args[0] == "shutdown" {
		return nil, nil
	}
	last := args[len(args)-1]
	if strings.HasPrefix(last, "--query_file=") {
		q, _ := os.ReadFile(strings.TrimPrefix(last, "--query_file="))
		if !strings.HasPrefix(string(q), "rbuildfiles") { // an InGraph probe of the .bzl as a file label
			if f.inGraph {
				return []byte(string(q) + "\n"), nil
			}
			return nil, errors.New("no such target")
		}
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

// writeOutputBase mimics Bazel: a command creates an output base, under the user's default root unless the flag
// names one, and leaves read-only directories in it.
func (f *fakeRepo) writeOutputBase(workspace, flag string) {
	if flag == "" {
		flag = filepath.Join(f.defaultOutputRoot, filepath.Base(workspace))
	}
	ro := filepath.Join(flag, "external", "repo")
	_ = os.MkdirAll(ro, 0o755)
	_ = os.WriteFile(filepath.Join(ro, "f"), nil, 0o444)
	_ = os.Chmod(ro, 0o555)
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
		if c[1] == "bazel" && strings.Contains(j, "--universe_scope=//...") && strings.Contains(j, "--query_file=") {
			seen = true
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

func TestDefinitionSeedsStarlarkRuleBzlAndUnloadedBzlWiden(t *testing.T) {
	f, root := newRepo(t, map[string]string{"t/r.bzl": "x = 1\n", "t/ok.bzl": "def f(): pass\n"},
		map[string]string{"t/BUILD.bazel": "", "t/r.bzl": "r = rule(implementation = _impl)\n", "t/ok.bzl": "def f(a): pass\n"})
	f.rb = []string{"//t:BUILD.bazel"}
	if _, err := seedsFor(t, f, root, "t/r.bzl"); err == nil {
		t.Fatal("a .bzl that defines a rule must widen")
	}
	f.rb = nil
	if _, err := seedsFor(t, f, root, "t/ok.bzl"); err == nil {
		t.Fatal("a .bzl no BUILD loads must widen")
	}
}

// The reviewer's fixtures: rbuildfiles reports BUILD files only, so .bzl-to-.bzl reachability is parsed here.
func TestLoadClosureFixtures(t *testing.T) {
	ruleBzl := func(load string) string { return load + "r = rule(implementation = _impl)\n" }
	build := func(lbl string) string { return "load(\"" + lbl + "\", \"r\")\n" + rule("r", "x", `"a"`) }
	cases := []struct {
		name       string
		base, head map[string]string
		changed    string
		widen      bool
	}{
		{"S3 helper edited under a rule-defining loader",
			map[string]string{"h/y.bzl": "def h(): return 1\n"},
			map[string]string{"pkg/BUILD.bazel": build("//h:x.bzl"), "h/x.bzl": ruleBzl("load(\":y.bzl\", \"h\")\n"), "h/y.bzl": "def h(): return 2\n"},
			"h/y.bzl", true},
		{"S1 .bzl-only repoint of a re-export under a rule",
			map[string]string{"h/x.bzl": "load(\":impl1.bzl\", \"i\")\n", "h/impl1.bzl": "i = 1\n"},
			map[string]string{"pkg/BUILD.bazel": build("//h:z.bzl"), "h/z.bzl": ruleBzl("load(\":x.bzl\", \"i\")\n"), "h/x.bzl": "load(\":impl2.bzl\", \"i\")\n", "h/impl1.bzl": "i = 1\n", "h/impl2.bzl": "i = 2\n"},
			"h/x.bzl", true},
		{"S4 control: helper edited, nothing rule-defining reaches it",
			map[string]string{"pkg/BUILD.bazel": build("//h:x.bzl"), "h/x.bzl": "load(\":y.bzl\", \"h\")\nr = h\n", "h/y.bzl": "def h(): return 1\n"},
			map[string]string{"pkg/BUILD.bazel": build("//h:x.bzl"), "h/x.bzl": "load(\":y.bzl\", \"h\")\nr = h\n", "h/y.bzl": "def h(): return 2\n"},
			"h/y.bzl", false},
	}
	for _, c := range cases {
		f, root := newRepo(t, c.base, c.head)
		f.rb = []string{"//pkg:BUILD.bazel"}
		_, err := seedsFor(t, f, root, c.changed)
		if (err != nil) != c.widen {
			t.Errorf("%s: widen=%v err=%v", c.name, c.widen, err)
		}
	}
}

func TestLoadClosureBuildRepointToReExportOfRuleDefiner(t *testing.T) {
	ld := func(lbl string) string { return "load(\"" + lbl + "\", \"r\")\n" + rule("r", "x", `"a"`) }
	base := map[string]string{"pkg/BUILD.bazel": ld("//h:a.bzl"), "h/a.bzl": "load(\":i1.bzl\", \"r\")\n", "h/i1.bzl": "r = 1\n"}
	head := map[string]string{"pkg/BUILD.bazel": ld("//h:c.bzl"), "h/a.bzl": "load(\":i1.bzl\", \"r\")\n", "h/i1.bzl": "r = 1\n",
		"h/c.bzl": "load(\":d.bzl\", \"r\")\n", "h/d.bzl": "r = rule(implementation = _impl)\n"}
	f, root := newRepo(t, base, head)
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("S2: a BUILD repoint to a re-export whose closure defines a rule must widen")
	}
	head["h/d.bzl"] = "r = 3\n"
	f, root = newRepo(t, base, head)
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err != nil {
		t.Fatalf("a repoint whose closure defines no rule stays narrow: %v", err)
	}
}

func TestBzlRiskyMatchesRelativePathMentionAndRootLabel(t *testing.T) {
	t.Parallel()
	if !bzlRisky("tools/x/m.bzl", "--some_flag=tools/x/m.bzl", "def f(): pass\n") {
		t.Error("a relative-path mention in MODULE/.bazelrc must count")
	}
	if !bzlRisky("m.bzl", "load(\"//:m.bzl\")", "def f(): pass\n") {
		t.Error("a root-level .bzl is the label //:m.bzl")
	}
	if got := bzlLabel("m.bzl"); got != "//:m.bzl" {
		t.Errorf("got %q", got)
	}
	if got := bzlLabel("a/b/m.bzl"); got != "//a/b:m.bzl" {
		t.Errorf("got %q", got)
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

func TestBzlRiskyAliasesImplementationKeywordAndWholeLabelMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		body, module string
		want         bool
	}{
		{"_r = rule\na_gen = _r(implementation=_impl)\n", "", true},
		{"def f():\n    return struct(implementation = 1)\n", "", true},
		{"_t = transition\n", "", true},
		{"# a rule of thumb\nDOC = \"every rule and aspect\"\ndef f(): pass\n", "", false},
		{"def f(): pass\n", "see //a:form.bzl", false}, // form.bzl is not m.bzl
		{"def f(): pass\n", "see //a:m.bzl", true},
	}
	for _, c := range cases {
		if got := bzlRisky("a/m.bzl", c.module, c.body); got != c.want {
			t.Errorf("%q module=%q: got %v", c.body, c.module, got)
		}
	}
}

func TestScannerHonoursEscapesAndNeverPanics(t *testing.T) {
	t.Parallel()
	src := "exports_files([\"a\\\"#b\", \"c\"])\nfilegroup(name = \"x\")\n"
	got := statementsCalling(src, opaqueTop)
	if len(got) != 1 || !strings.Contains(got[0], `"c"`) {
		t.Fatalf("escaped quote must not end the string early: %v", got)
	}
	for _, in := range []string{`exports_files(["a\`, `package("`, `package("""abc`, `x = '\'`, `exports_files(['a\\'])`, `"` + `\`} {
		for n := 0; n <= len(in); n++ {
			statementsCalling(in[:n], opaqueTop)
			stripStarlark(in[:n])
			_ = firstString(in[:n])
		}
	}
	if opaqueChanged(`exports_files(["a\\"])`, `exports_files(["a\\"])`) {
		t.Fatal("identical statements must compare equal")
	}
	if !opaqueChanged(`exports_files(["a\"b"])`, `exports_files(["a\"c"])`) {
		t.Fatal("an edit after an escaped quote must be seen")
	}
}

func TestDefinitionSeedsRepointedLoadToRuleDefiningBzlWidens(t *testing.T) {
	ld := func(lbl string) string { return "load(\"" + lbl + "\", \"gen\")\n" + rule("gen", "x", `"a"`) }
	base := map[string]string{"pkg/BUILD.bazel": ld("//lib:a.bzl"), "lib/a.bzl": "def gen(name): pass\n", "lib/b.bzl": "def gen(name): pass\n"}
	head := map[string]string{"pkg/BUILD.bazel": ld("//lib:b.bzl"), "lib/a.bzl": "def gen(name): pass\n", "lib/b.bzl": "_r = rule\ngen = _r(implementation = _i)\n"}
	f, root := newRepo(t, base, head)
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("repointing a load to a rule-defining .bzl must widen")
	}
	head["lib/b.bzl"] = "def gen(name): pass\n"
	f, root = newRepo(t, base, head)
	got, err := seedsFor(t, f, root, "pkg/BUILD.bazel")
	if err != nil || len(got) != 0 {
		t.Fatalf("a repoint between plain macro files stays narrow: %v %v", got, err)
	}
	head["pkg/BUILD.bazel"] = ld("@ext//lib:b.bzl")
	f, root = newRepo(t, base, head)
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("a load from an external repository cannot be checked and must widen")
	}
}

func TestDefinitionSeedsGitFailureWidensInsteadOfLookingNew(t *testing.T) {
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": rule("go_library", "l", `"a"`)}, map[string]string{"pkg/BUILD.bazel": rule("go_library", "l", `"b"`)})
	f.gitFails = true
	if _, err := seedsFor(t, f, root, "pkg/BUILD.bazel"); err == nil {
		t.Fatal("a git failure must widen, not select the whole package as new")
	}
}

func TestDefinitionSeedsSeedsTheBzlFileLabelWhenInGraph(t *testing.T) {
	f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": rule("go_library", "l", `"a"`), "lib/m.bzl": "x = 1\n"},
		map[string]string{"pkg/BUILD.bazel": rule("go_library", "l", `"a"`), "lib/m.bzl": "x = 2\n"})
	f.rb = []string{"//pkg:BUILD.bazel"}
	f.inGraph = true
	got, err := seedsFor(t, f, root, "lib/m.bzl")
	if err != nil || !reflect.DeepEqual(got, []string{"//lib:m.bzl"}) {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestReapStaleRemovesOnlyOldBaseDirs(t *testing.T) {
	scratch := t.TempDir()
	oldDir, newDir, other := filepath.Join(scratch, baseDirPrefix+"old"), filepath.Join(scratch, baseDirPrefix+"new"), filepath.Join(scratch, "keep")
	for _, d := range []string{oldDir, newDir, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(oldDir, past, past); err != nil {
		t.Fatal(err)
	}
	f := &fakeRepo{}
	(&bazelGraph{root: scratch, scratch: scratch, exec: f.exec}).reapStale()
	if _, err := os.Stat(oldDir); err == nil {
		t.Error("stale base dir survived")
	}
	for _, d := range []string{newDir, other} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s must be kept", d)
		}
	}
}

func TestBaseWorktreeCleanupIsIdempotentAndRemovesDir(t *testing.T) {
	root := t.TempDir()
	f := &fakeRepo{root: root, defaultOutputRoot: t.TempDir()}
	g := &bazelGraph{root: root, scratch: t.TempDir(), bazel: "bazel", exec: f.exec}
	run, cleanup, err := g.baseWorktree("BASE")
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	cleanup()
	// A command after removal (the main goroutine racing an interrupt) would recreate the output base.
	if _, err := run("query", "//..."); err == nil {
		t.Error("command ran after the base was removed")
	}
	assertEmptyDir(t, g.scratch)
	assertEmptyDir(t, f.defaultOutputRoot)
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("left behind: %s", filepath.Join(dir, e.Name()))
	}
}

func TestDefinitionSeedsLeaveNoBaseOutputBase(t *testing.T) {
	t.Parallel()
	for name, failBase := range map[string]bool{"success": false, "base query fails": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			build := func(src string) string { return "filegroup(\n    name = \"x\",\n    srcs = [\"" + src + "\"],\n)\n" }
			f, root := newRepo(t, map[string]string{"pkg/BUILD.bazel": build("a")}, map[string]string{"pkg/BUILD.bazel": build("b")})
			f.defaultOutputRoot, f.failBase = t.TempDir(), failBase
			scratch := t.TempDir()
			g := &bazelGraph{root: root, bazel: "bazel", base: "main", exec: f.exec, scratch: scratch}
			if _, err := g.DefinitionSeeds([]string{"pkg/BUILD.bazel"}); (err != nil) != failBase {
				t.Fatalf("err = %v", err)
			}
			assertEmptyDir(t, scratch)
			assertEmptyDir(t, f.defaultOutputRoot)
		})
	}
}

// A killed run leaves its scratch directory; the next run stops that server and deletes the output base.
func TestReapStaleRemovesAKilledRunsOutputBase(t *testing.T) {
	t.Parallel()
	scratch := t.TempDir()
	stale := filepath.Join(scratch, baseDirPrefix+"killed")
	f := &fakeRepo{root: scratch}
	f.writeOutputBase("", filepath.Join(stale, baseOutputBaseName))
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatal(err)
	}
	var stopped []string
	g := &bazelGraph{root: scratch, scratch: scratch, bazel: "bazel", exec: func(dir, name string, args ...string) ([]byte, error) {
		if name == "bazel" {
			stopped = append(stopped, strings.Join(args, " "))
		}
		return f.exec(dir, name, args...)
	}}
	g.reapStale()
	if want := []string{outputBaseFlag(stale) + " shutdown"}; !reflect.DeepEqual(stopped, want) {
		t.Errorf("bazel calls = %v, want %v", stopped, want)
	}
	assertEmptyDir(t, scratch)
}
