package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// realFixture commits base then head into a throwaway git repository (with a minimal Bazel module) and returns a
// graph bound to the real bazel and git.
func realFixture(t *testing.T, bazel string, base, head map[string]string) *bazelGraph {
	t.Helper()
	root := t.TempDir()
	write := func(files map[string]string) {
		for rel, body := range files {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(map[string]string{"MODULE.bazel": "module(name = \"fx\")\n", ".bazelversion": "9.3.1\n"})
	write(base)
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	write(head)
	git("add", ".")
	git("commit", "-q", "-m", "head")
	t.Setenv("BAZEL_QUERY_ARGS", "--lockfile_mode=off")
	g := &bazelGraph{root: root, bazel: isolatedBazel(t, bazel, root), base: "HEAD~1", scratch: t.TempDir()}
	t.Cleanup(func() {
		if left, _ := os.ReadDir(g.scratch); len(left) != 0 {
			t.Errorf("base scratch not removed: %v", left)
		}
	})
	return g
}

// isolatedBazel wraps bazel so the fixture's own queries use a throwaway output base, not one in the user's
// Bazel root that would outlive the test. A later --output_base (the base worktree's) still wins.
func isolatedBazel(t *testing.T, bazel, root string) string {
	t.Helper()
	// Not t.TempDir: its cleanup fails on the read-only directories Bazel leaves.
	tmp, err := os.MkdirTemp("", "affected-fixture-*")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(tmp, "bazel")
	script := fmt.Sprintf("#!/bin/sh\nexec %q --output_base=%q \"$@\"\n", bazel, filepath.Join(tmp, "output-base"))
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd := exec.Command(wrapper, "shutdown")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("bazel shutdown: %v\n%s", err, out)
		}
		if err := removeTree(tmp); err != nil {
			t.Error(err)
		}
	})
	return wrapper
}

func realBazel(t *testing.T) string {
	t.Helper()
	b := os.Getenv("AFFECTED_REAL_BAZEL")
	if b == "" {
		t.Skip("set AFFECTED_REAL_BAZEL to a bazel binary to run")
	}
	return b
}

// TestDefinitionSeedsAgainstRealBazelAndGit runs the actual git and `bazel query` command lines (rbuildfiles with
// its universe, --output=build in a detached base worktree) on a fixture workspace, so a faked exec cannot hide a
// query Bazel rejects. Opt in with AFFECTED_REAL_BAZEL=<bazel binary>; CI's go_test has neither on its path.
func TestDefinitionSeedsAgainstRealBazelAndGit(t *testing.T) {
	bazel := realBazel(t)
	macro := func(src string) string {
		return "def tagged(name):\n    native.filegroup(name = name, srcs = [\"" + src + "\"])\n"
	}
	pkg := "load(\"//lib:m.bzl\", \"tagged\")\n\ntagged(name = \"gen\")\n\nfilegroup(name = \"other\", srcs = [\"o.txt\"])\n"
	g := realFixture(t, bazel,
		map[string]string{"lib/BUILD.bazel": "exports_files([\"m.bzl\"])\n", "lib/m.bzl": macro("a.txt"), "pkg/BUILD.bazel": pkg, "pkg/a.txt": "", "pkg/o.txt": ""},
		map[string]string{"lib/m.bzl": macro("b.txt")})
	got, err := g.DefinitionSeeds([]string{"lib/m.bzl"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"//lib:m.bzl", "//pkg:gen"}) {
		t.Fatalf("got %v, want the macro-expanded rule and the .bzl file label (exported)", got)
	}
}

// S1-S3 hide a changed implementation behind .bzl-to-.bzl loads (rbuildfiles reports BUILD files only); S4 is the
// control with no rule definition reachable.
func TestLoadClosureAgainstRealBazel(t *testing.T) {
	bazel := realBazel(t)
	rule := func(load string) string {
		return load + "def _impl(ctx):\n    return []\nr = rule(implementation = _impl)\n"
	}
	build := func(lbl string) string { return "load(\"" + lbl + "\", \"r\")\n\nr(name = \"x\")\n" }
	pkgs := map[string]string{"h/BUILD.bazel": ""}
	merge := func(ms ...map[string]string) map[string]string {
		out := map[string]string{}
		for _, m := range ms {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	cases := []struct {
		name       string
		base, head map[string]string
		changed    []string
		widen      bool
	}{
		{"S3 helper edited under a rule-defining loader",
			merge(pkgs, map[string]string{"pkg/BUILD.bazel": build("//h:x.bzl"), "h/x.bzl": rule("load(\":y.bzl\", \"h\")\n"), "h/y.bzl": "def h(): return 1\n"}),
			map[string]string{"h/y.bzl": "def h(): return 2\n"}, []string{"h/y.bzl"}, true},
		{"S1 .bzl-only repoint under a rule-defining loader",
			merge(pkgs, map[string]string{"pkg/BUILD.bazel": build("//h:z.bzl"), "h/z.bzl": rule("load(\":x.bzl\", \"i\")\n"), "h/x.bzl": "load(\":i1.bzl\", \"i\")\n", "h/i1.bzl": "i = 1\n", "h/i2.bzl": "i = 2\n"}),
			map[string]string{"h/x.bzl": "load(\":i2.bzl\", \"i\")\n"}, []string{"h/x.bzl"}, true},
		{"S2 BUILD repoint to a re-export of a rule definition",
			merge(pkgs, map[string]string{"pkg/BUILD.bazel": build("//h:a.bzl"), "h/a.bzl": "load(\":b.bzl\", \"r\")\n", "h/b.bzl": "def _i(ctx):\n    return []\nr = rule(implementation = _i)\n", "h/c.bzl": "load(\":d.bzl\", \"r\")\n", "h/d.bzl": rule("")}),
			map[string]string{"pkg/BUILD.bazel": build("//h:c.bzl")}, []string{"pkg/BUILD.bazel"}, true},
		{"S4 control: no rule definition reachable",
			merge(pkgs, map[string]string{"pkg/BUILD.bazel": "load(\"//h:x.bzl\", \"m\")\n\nm(name = \"x\")\n", "h/x.bzl": "load(\":y.bzl\", \"h\")\nm = h\n", "h/y.bzl": "def h(name):\n    native.filegroup(name = name, srcs = [])\n"}),
			map[string]string{"h/y.bzl": "def h(name):\n    native.filegroup(name = name, srcs = [\"z\"])\n", "pkg/z": ""}, []string{"h/y.bzl"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := realFixture(t, bazel, c.base, c.head)
			got, err := g.DefinitionSeeds(c.changed)
			if (err != nil) != c.widen {
				t.Fatalf("widen=%v got seeds=%v err=%v", c.widen, got, err)
			}
			if !c.widen && len(got) == 0 {
				t.Fatalf("control must narrow to something, got %v", got)
			}
		})
	}
}
