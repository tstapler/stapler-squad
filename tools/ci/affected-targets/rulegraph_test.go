package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ruleLine renders one streamed_jsonproto line.
func ruleLine(kind, name, tags string, inputs, outputs []string) string {
	q := func(s []string) string {
		if len(s) == 0 {
			return "[]"
		}
		return `["` + strings.Join(s, `","`) + `"]`
	}
	var t []string
	if tags != "" {
		t = strings.Fields(tags)
	}
	return `{"type":"RULE","rule":{"name":"` + name + `","ruleClass":"` + kind + `","ruleInput":` + q(inputs) +
		`,"ruleOutput":` + q(outputs) + `,"attribute":[{"name":"tags","stringListValue":` + q(t) + `}]}}`
}

func graphFixture(t *testing.T) *bazelGraph {
	t.Helper()
	out := strings.Join([]string{
		ruleLine("genrule", "//a:gen", "", []string{"//a:in.txt"}, []string{"//a:out.go"}),
		ruleLine("go_library", "//a:a", "", []string{"//a:out.go"}, nil),
		ruleLine("go_test", "//a:a_test", "", []string{"//a:a"}, nil),
		ruleLine("alias", "//b:cross", "manual", []string{"//a:a"}, nil),
		ruleLine("sh_test", "//b:pe_header_test", "manual", []string{"//b:cross"}, nil),
		ruleLine("go_test", "//c:via_manual_test", "", []string{"//b:cross"}, nil),
		ruleLine("go_test", "//d:other_test", "", []string{"//d:x.go"}, nil),
	}, "\n")
	return &bazelGraph{root: t.TempDir(), bazel: "bazel", exec: func(_, _ string, args ...string) ([]byte, error) {
		if !strings.HasPrefix(args[len(args)-1], "--query_file=") {
			return []byte(out), nil
		}
		return nil, errors.New("no such target")
	}}
}

// Manual rules are never named (naming //tools/bzl/windows:pe_header_test built the Windows weave), but what
// depends on the diff through one is still selected. Generated files and ":all" seeds are followed.
func TestDependentsFollowGeneratedFilesAndDropManualRules(t *testing.T) {
	t.Parallel()
	for _, seed := range []string{"//a:in.txt", "//a:all"} {
		g := graphFixture(t)
		tests, err := g.Tests([]string{seed})
		if err != nil || !reflect.DeepEqual(tests, []string{"//a:a_test", "//c:via_manual_test"}) {
			t.Errorf("%s: Tests = %v, %v", seed, tests, err)
		}
		builds, err := g.Builds([]string{seed})
		if err != nil || !reflect.DeepEqual(builds, []string{"//a:a", "//a:a_test", "//a:gen", "//c:via_manual_test"}) {
			t.Errorf("%s: Builds = %v, %v", seed, builds, err)
		}
	}
}

// A seed the graph cannot account for must be an error, which Select turns into //....
func TestUnknownSeedIsAnErrorNotAnEmptySelection(t *testing.T) {
	t.Parallel()
	if got, err := graphFixture(t).Builds([]string{"//a:missing.go"}); err == nil {
		t.Fatalf("got %v", got)
	}
}

func TestEmptyQueryOutputIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := parseRuleGraph(nil); err == nil {
		t.Fatal("want error")
	}
}

// rules_go reaches the nogo analyzer from outside the repository, so a change under it must select //....
func TestChangeThatReachesNogoIsAnError(t *testing.T) {
	t.Parallel()
	g := graphFixture(t)
	if err := os.WriteFile(filepath.Join(g.root, "MODULE.bazel"), []byte(`go_sdk.nogo(nogo = "//a:a")`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := g.Builds([]string{"//a:in.txt"}); err == nil {
		t.Fatalf("got %v", got)
	}
	if _, err := g.Builds([]string{"//d:x.go"}); err != nil {
		t.Fatal(err)
	}
}

// A nogo declaration the walk cannot resolve must not be skipped.
func TestUnreadableNogoDeclarationIsAnError(t *testing.T) {
	t.Parallel()
	for _, module := range []string{`go_sdk.nogo(includes = [], nogo = "//a:a")`, `go_sdk.nogo(nogo = "//a")`} {
		g := graphFixture(t)
		if err := os.WriteFile(filepath.Join(g.root, "MODULE.bazel"), []byte(module), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := g.Builds([]string{"//d:x.go"}); err == nil {
			t.Errorf("%s: got %v", module, got)
		}
	}
}

func TestAllSeedOfUnknownPackageIsAnError(t *testing.T) {
	t.Parallel()
	if got, err := graphFixture(t).Builds([]string{"//nowhere:all"}); err == nil {
		t.Fatalf("got %v", got)
	}
}
