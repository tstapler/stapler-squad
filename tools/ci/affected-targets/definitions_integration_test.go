package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// TestDefinitionSeedsAgainstRealBazelAndGit runs the actual git and `bazel query` command lines (rbuildfiles with
// its universe, --output=build in a detached base worktree) on a fixture workspace, so a faked exec cannot hide a
// query Bazel rejects. Opt in with AFFECTED_REAL_BAZEL=<bazel binary>; CI's go_test has neither on its path.
func TestDefinitionSeedsAgainstRealBazelAndGit(t *testing.T) {
	bazel := os.Getenv("AFFECTED_REAL_BAZEL")
	if bazel == "" {
		t.Skip("set AFFECTED_REAL_BAZEL to a bazel binary to run")
	}
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	macro := func(src string) string {
		return "def tagged(name):\n    native.filegroup(name = name, srcs = [\"" + src + "\"])\n"
	}
	write("MODULE.bazel", "module(name = \"fx\")\n")
	write(".bazelversion", "9.3.1\n")
	write("lib/BUILD.bazel", "exports_files([\"m.bzl\"])\n")
	write("lib/m.bzl", macro("a.txt"))
	write("pkg/BUILD.bazel", "load(\"//lib:m.bzl\", \"tagged\")\n\ntagged(name = \"gen\")\n\nfilegroup(name = \"other\", srcs = [\"o.txt\"])\n")
	write("pkg/a.txt", "")
	write("pkg/o.txt", "")
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	write("lib/m.bzl", macro("b.txt"))
	git("commit", "-q", "-am", "head")
	t.Setenv("BAZEL_QUERY_ARGS", "--lockfile_mode=off")
	g := &bazelGraph{root: root, bazel: bazel, base: "HEAD~1", scratch: t.TempDir()}
	got, err := g.DefinitionSeeds([]string{"lib/m.bzl"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"//lib:m.bzl", "//pkg:gen"}) {
		t.Fatalf("got %v, want the macro-expanded rule and the .bzl file label (exported)", got)
	}
}
