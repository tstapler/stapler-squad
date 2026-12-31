package main

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
)

func TestFamilies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		files    []string
		go_, web bool
	}{
		{"go only", []string{"session/a.go", "go.mod"}, true, false},
		{"web only", []string{"web-app/src/a.tsx"}, false, true},
		{"go file under web-app", []string{"web-app/x.go"}, true, true},
		{"both", []string{"a.go", "web-app/b.ts"}, true, true},
		{"auth exemption is walked by the web gates", []string{"server/middleware/auth.go"}, true, true},
		{"auth exemption dependencies reach the web gates", []string{"log/a.go", "config/workspacepath/a.go"}, true, true},
		{"unknown runs everything", []string{"web-app/b.ts", "proto/x.proto"}, true, true},
		{"docs are not Go", []string{"docs/a.md", "docs/registry/x.json", "project_plans/p/plan.yaml"}, false, true},
		{"website and e2e are not Go", []string{"website/a.mdx", "tests/e2e/a.spec.ts"}, false, true},
		{"markdown anywhere is not Go", []string{"README.md", "session/git/AGENTS.md"}, false, true},
		{"Go file under project_plans", []string{"project_plans/p/main.go"}, true, false},
		{"embedded changelog", []string{"CHANGELOG.md"}, true, true},
		{"testdata markdown", []string{"session/detection/testdata/pi/NOTES.md"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, w := families(tc.files)
			if g != tc.go_ || w != tc.web {
				t.Fatalf("families(%v) = %v, %v; want %v, %v", tc.files, g, w, tc.go_, tc.web)
			}
		})
	}
}

func TestSelectPackages(t *testing.T) {
	t.Parallel()
	pkgs := []pkg{
		{ImportPath: "m"},
		{ImportPath: "m/leaf"},
		{ImportPath: "m/mid", Imports: []string{"m/leaf"}},
		{ImportPath: "m/top", Imports: []string{"m/mid"}},
		{ImportPath: "m/testuser", XTestImports: []string{"m/leaf"}},
		{ImportPath: "m/other", Imports: []string{"m/gone"}},
	}
	all := []string{everything}
	for _, tc := range []struct {
		name          string
		files         []string
		full, changed []string
	}{
		{"transitive importers, tests included", []string{"leaf/a.go"}, []string{"./leaf", "./mid", "./testuser", "./top"}, []string{"./leaf"}},
		{"leaf nobody imports", []string{"top/a.go"}, []string{"./top"}, []string{"./top"}},
		{"root package", []string{"main.go"}, []string{"."}, []string{"."}},
		{"deleted package still lints its importers", []string{"gone/a.go"}, []string{"./other"}, nil},
		{"embedded file in a package", []string{"mid/data.json"}, []string{"./mid", "./top"}, []string{"./mid"}},
		{"docs and web files select nothing", []string{"docs/a.md", "web-app/a.ts", "leaf/BUILD.bazel"}, nil, nil},
		{"module file is global for the full pass only", []string{"leaf/a.go", "go.mod"}, all, []string{"./leaf"}},
		{"lint config is global", []string{".golangci.yml"}, all, nil},
		{"a global Go file is still gated on its own lines", []string{"leaf/a.go", "proto/x.proto", "mid/x.go", ".github/x.go"}, all, []string{"./leaf", "./mid"}},
		{"ent schema is global", []string{"session/ent/schema/a.go"}, all, nil},
		{"ent codegen flags are global", []string{"tools/bzl/ent/ent_flags.txt"}, all, nil},
		{"unknown file is global", []string{"tools/x.unknownext"}, all, nil},
		{"build tooling text files select nothing", []string{"tools/bzl/scoping/budget.txt", "tools/bzl/x.bzl"}, nil, nil},
		{"test-only change stays in its package", []string{"leaf/a_test.go"}, []string{"./leaf"}, []string{"./leaf"}},
		{"test change does not widen a source change", []string{"top/a.go", "leaf/a_test.go"}, []string{"./leaf", "./top"}, []string{"./leaf", "./top"}},
		{"source change beside a test change still propagates", []string{"mid/a_test.go", "mid/a.go"}, []string{"./mid", "./top"}, []string{"./mid"}},
		{"lint workflow is global", []string{".github/workflows/lint.yml"}, all, nil},
		{"lint composite action is global", []string{".github/actions/runner-utilization/report/action.yml"}, all, nil},
		{"other workflows and actions select nothing", []string{".github/workflows/bazel.yml", ".github/actions/other/action.yml", ".github/promo-flags.json"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			full, changed := selectPackages(tc.files, "m", pkgs)
			if !reflect.DeepEqual(full, tc.full) || !reflect.DeepEqual(changed, tc.changed) {
				t.Fatalf("selectPackages(%v) = %v, %v; want %v, %v", tc.files, full, changed, tc.full, tc.changed)
			}
		})
	}
}

func TestShards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode          string
		seconds, want int
	}{
		{"targeted", 60, 1},
		{"targeted", 240, 1},
		{"targeted", 241, 2},
		{"targeted", 5000, 4},
		{"all", 60, 4},
		{"targeted", 0, 4},
	} {
		if got := shards(tc.mode, tc.seconds); len(got) != tc.want || got[0] != 1 {
			t.Errorf("shards(%q, %d) = %v, want %d shards", tc.mode, tc.seconds, got, tc.want)
		}
	}
}

func TestSelectVet(t *testing.T) {
	t.Parallel()
	plain := []pkg{
		{ImportPath: "m/leaf", GoFiles: []string{"a.go"}},
		{ImportPath: "m/tagged", GoFiles: []string{"a.go"}, Imports: []string{"m/leaf"}},
		{ImportPath: "m/swap", GoFiles: []string{"fork.go"}},
		{ImportPath: "m/unrelated", GoFiles: []string{"a.go"}},
		{ImportPath: "m/helper", GoFiles: []string{"a.go"}},
		{ImportPath: "m/user", GoFiles: []string{"a.go"}, Imports: []string{"m/swap"}},
		{ImportPath: "m/indirect", GoFiles: []string{"a.go"}, Imports: []string{"m/user"}},
		{ImportPath: "m/testimp", GoFiles: []string{"a.go"}, XTestImports: []string{"m/user"}},
		{ImportPath: "m/viatest", GoFiles: []string{"a.go"}, Imports: []string{"m/testimp"}},
		{ImportPath: "m/ofhelper", GoFiles: []string{"a.go"}, Imports: []string{"m/tagged"}},
	}
	tagged := []pkg{
		{ImportPath: "m/leaf", GoFiles: []string{"a.go"}},
		{ImportPath: "m/tagged", GoFiles: []string{"a.go"}, TestGoFiles: []string{"h_test.go"}, TestImports: []string{"m/helper"}, Imports: []string{"m/leaf"}},
		{ImportPath: "m/swap", GoFiles: []string{"stock.go"}},
		{ImportPath: "m/unrelated", GoFiles: []string{"a.go"}},
		{ImportPath: "m/helper", GoFiles: []string{"a.go"}},
		{ImportPath: "m/tagonly", XTestGoFiles: []string{"x_test.go"}},
		{ImportPath: "m/excluded"},
		{ImportPath: "m/user", GoFiles: []string{"a.go"}, Imports: []string{"m/swap"}},
		{ImportPath: "m/indirect", GoFiles: []string{"a.go"}, Imports: []string{"m/user"}},
		{ImportPath: "m/testimp", GoFiles: []string{"a.go"}, XTestImports: []string{"m/user"}},
		{ImportPath: "m/viatest", GoFiles: []string{"a.go"}, Imports: []string{"m/testimp"}},
		{ImportPath: "m/ofhelper", GoFiles: []string{"a.go"}, Imports: []string{"m/tagged"}},
	}
	// tagged and tagonly differ only in test files, so their importers are not selected.
	optIn := []string{"./indirect", "./swap", "./tagged", "./tagonly", "./testimp", "./user"}
	for _, tc := range []struct {
		name  string
		files []string
		want  []string
	}{
		{"untagged package alone", []string{"unrelated/a.go"}, nil},
		{"dependency of a tagged package", []string{"leaf/a.go"}, []string{"./tagged"}},
		{"dependency only a tagged file imports", []string{"helper/a.go"}, []string{"./tagged"}},
		{"dependency's test file", []string{"leaf/a_test.go"}, nil},
		{"the tagged file itself", []string{"tagged/h_test.go"}, []string{"./tagged"}},
		{"swapped file reaches its importers", []string{"swap/stock.go"}, []string{"./indirect", "./swap", "./testimp", "./user"}},
		{"change in an importer of a swapped package", []string{"user/a.go"}, []string{"./indirect", "./testimp", "./user"}},
		{"go.mod", []string{"go.mod"}, optIn},
		{"go.sum", []string{"go.sum"}, optIn},
		{"Makefile", []string{"Makefile"}, optIn},
		{"lint workflow", []string{".github/workflows/lint.yml"}, optIn},
		{"unknown file", []string{"tools/x.unknownext"}, optIn},
		{"docs", []string{"docs/a.md"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := selectVet(tc.files, "m", plain, tagged); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("selectVet(%v) = %v, want %v", tc.files, got, tc.want)
			}
		})
	}
}

func TestStockAffected(t *testing.T) {
	t.Parallel()
	deps := []pkg{
		{ImportPath: "fmt"},
		{ImportPath: "m/log"},
		{ImportPath: "m/session/git"},
		{ImportPath: "m/session/movegit [m/session/movegit.test]"},
		{ImportPath: "m/session/movegit.test"},
	}
	for _, tc := range []struct {
		name  string
		files []string
		want  bool
	}{
		{"target source", []string{"session/git/a.go"}, true},
		{"target test", []string{"session/movegit/a_test.go"}, true},
		{"target testdata", []string{"session/git/testdata/x/y"}, true},
		{"file in a dependency", []string{"log/a.go"}, true},
		{"dependency's test", []string{"log/a_test.go"}, false},
		{"go.mod", []string{"go.mod"}, true},
		{"go.sum", []string{"go.sum"}, true},
		{"recipe", []string{"Makefile"}, true},
		{"lint workflow", []string{".github/workflows/lint.yml"}, true},
		{"unrelated package", []string{"server/a.go", "docs/a.md", "proto/x.proto"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := stockAffected(tc.files, "m", deps); got != tc.want {
				t.Fatalf("stockAffected(%v) = %v, want %v", tc.files, got, tc.want)
			}
		})
	}
	other := []string{"server/a.go"}
	if !stockAffected(other, "m", deps[:2]) {
		t.Error("a listing without the targets cannot decide, so it must run")
	}
	if !stockAffected(other, "m", append([]pkg{{ImportPath: "m/session/ent"}}, deps...)) {
		t.Error("a generated dependency cannot be scoped by the diff, so it must run")
	}
}

func TestTaggedGates_should_RunEverything_When_DiffUnknown(t *testing.T) {
	t.Parallel()
	vet, stock := taggedGates(nil, "integration")
	if !reflect.DeepEqual(vet, []string{everything}) || !stock {
		t.Fatalf("taggedGates(nil) = %v, %v; want everything", vet, stock)
	}
}

func TestLintActions_should_CoverEveryActionLintWorkflowUses(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	uses := regexp.MustCompile(`uses: \./(\.github/actions/[\w./-]+)`)
	queue := []string{".github/workflows/lint.yml"}
	for found := 0; len(queue) > 0; queue = queue[1:] {
		src, err := os.ReadFile(filepath.Join(root, queue[0]))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range uses.FindAllStringSubmatch(string(src), -1) {
			file := m[1] + "/action.yml"
			if !lintWorkflowInput(file) {
				t.Errorf("%s uses %s: add it to lintActions", queue[0], m[1])
			}
			if found++; found < 100 {
				queue = append(queue, file)
			}
		}
		if queue[0] == ".github/workflows/lint.yml" && found == 0 {
			t.Fatal("found no composite actions in lint.yml")
		}
	}
}

// The session/git shape: an exported API in shared files, one unexported function swapped by tag.
const forkSrc = `//go:build !ssqstock

package git

import "io"

const available = true

type loader struct{}

func (loader) Load() {}

func negotiate(repo string, w io.Writer) (int64, error) { return 0, nil }
`

const stockSrc = `//go:build ssqstock

package git

import "io"

const available = false

func negotiate(string, io.Writer) (int64, error) { return 0, nil }
`

func TestSelectVet_should_VetImporters_OnlyWhenTheSwapChangesTheAPI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		extra         map[string]string // more files only the plain build compiles
		stock         string
		importersSeen bool
	}{
		{"unexported swap", nil, stockSrc, false},
		{"new !ssqstock export", map[string]string{"probe.go": "package git\nfunc Probe() {}\n"}, stockSrc, true},
		{"new exported method on a shared type", map[string]string{"probe.go": "package git\nfunc (w *Worktree) Probe() {}\n"}, stockSrc, true},
		{"shared signature differs", nil, strings.Replace(stockSrc, "(int64, error)", "(int, error)", 1), true},
		{"shared type differs", map[string]string{"probe.go": "package git\ntype impl struct{ A int }\n"}, stockSrc + "type impl struct{}\n", true},
		{"added type parameter", map[string]string{"probe.go": "package git\nfunc F[T, U any]() {}\n"}, stockSrc + "func F[T any]() {}\n", true},
		{"one-sided unexported method on a shared type", map[string]string{"probe.go": "package git\nfunc (w *Worktree) seal() {}\n"}, stockSrc, true},
		{"exported bool constant differs", map[string]string{"probe.go": "package git\nconst Flag = true\n"}, stockSrc + "const Flag = false\n", true},
		{"unexported bool constant used elsewhere", map[string]string{"probe.go": "package git\nconst Flag = available\n"}, stockSrc + "const Flag = available\n", true},
		{"same name, different import",
			map[string]string{"probe.go": "package git\nimport \"m/a/v2\"\nfunc F() lib.T { return lib.T{} }\n"},
			stockSrc + "func F() lib.T { return lib.T{} }\n", true},
		{"same alias, different import",
			map[string]string{"probe.go": "package git\nimport lib \"m/a\"\nfunc F() lib.T { return lib.T{} }\n"},
			strings.Replace(stockSrc, `import "io"`, "import (\n\"io\"\nlib \"m/b\"\n)", 1) + "func F() lib.T { return lib.T{} }\n", true},
		{"method declared through an alias", map[string]string{"probe.go": "package git\ntype w = Worktree\nfunc (w) Seal() {}\n"}, stockSrc, true},
		{"cgo file", map[string]string{"probe.go": "package git\nimport \"C\"\n"}, stockSrc, true},
		{"unparsable file", map[string]string{"probe.go": "package"}, stockSrc, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			files := map[string]string{"fork.go": forkSrc, "stock.go": tc.stock}
			plainFiles := []string{"fork.go"}
			for name, src := range tc.extra {
				files[name] = src
				plainFiles = append(plainFiles, name)
			}
			for name, src := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			caller := pkg{ImportPath: "m/caller", GoFiles: []string{"a.go"}, Imports: []string{"m/git"}}
			logs := pkg{ImportPath: "m/log", GoFiles: []string{"a.go"}}
			git := func(goFiles []string) pkg {
				return pkg{ImportPath: "m/git", Dir: dir, GoFiles: goFiles, Imports: []string{"m/log"}}
			}
			want := []string{"./git"}
			if tc.importersSeen {
				want = []string{"./caller", "./git"}
			}
			got := selectVet([]string{"log/a.go"}, "m", []pkg{git(plainFiles), caller, logs}, []pkg{git([]string{"stock.go"}), caller, logs})
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("selectVet = %v, want %v", got, want)
			}
		})
	}
}

func TestSelectVet_should_VetImporters_When_TheTagsLeaveAPackageEmpty(t *testing.T) {
	t.Parallel()
	gone := pkg{ImportPath: "m/gone", GoFiles: []string{"a.go"}}
	caller := pkg{ImportPath: "m/caller", GoFiles: []string{"a.go"}, TestGoFiles: []string{"a_test.go"}, Imports: []string{"m/gone"}}
	for name, tagged := range map[string][]pkg{
		"omitted from the tagged listing": {caller},
		"listed with no files":            {caller, {ImportPath: "m/gone"}},
	} {
		got := selectVet([]string{"gone/a.go"}, "m", []pkg{gone, caller}, tagged)
		if !reflect.DeepEqual(got, []string{"./caller"}) {
			t.Errorf("%s: selectVet = %v, want ./caller", name, got)
		}
	}
}
