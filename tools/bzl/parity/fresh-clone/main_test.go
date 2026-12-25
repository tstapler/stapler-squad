package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDryRunTouchesNothing(t *testing.T) {
	if code := run([]string{"-dry-run", "-dir", t.TempDir() + "/c"}); code != 0 {
		t.Fatalf("code %d", code)
	}
}

func TestBadFlagIsUsageError(t *testing.T) {
	if code := run([]string{"-nope"}); code != 2 {
		t.Fatalf("code %d", code)
	}
}

// A fake bazel creates the output base it was given (the user's root otherwise), with a read-only directory.
func TestRunLeavesNoOutputBaseOrClone(t *testing.T) {
	tmp, userRoot := t.TempDir(), t.TempDir()
	fake := filepath.Join(t.TempDir(), "bazel")
	script := `#!/bin/sh
case "$1" in --output_base=*) ob=${1#--output_base=} ;; *) ob=` + userRoot + `/default ;; esac
case "$*" in *shutdown*) exit 0 ;; esac
mkdir -p "$ob/ro/x" && chmod 555 "$ob/ro"
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil { //nolint:norawexec,norawgitcli // fixture repo
		t.Skipf("git unavailable: %v %s", err, out)
	}
	t.Setenv("BAZEL", fake)
	t.Setenv("TMPDIR", tmp)
	parent := t.TempDir()
	keepMe := filepath.Join(parent, "keep-me")
	if err := os.WriteFile(keepMe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-repo", repo}, {"-repo", repo, "-dir", filepath.Join(parent, "c")}} {
		if code := run(args); code != 0 {
			t.Fatalf("%v: code %d", args, code)
		}
	}
	for dir, want := range map[string]int{tmp: 0, userRoot: 0, parent: 1} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != want {
			t.Errorf("%s: %v %v, want %d entries", dir, entries, err, want)
		}
	}
	if _, err := os.Stat(keepMe); err != nil {
		t.Error("--dir removed a neighbour")
	}
}

func TestRunRefusesAnExistingOutputBase(t *testing.T) {
	target := filepath.Join(t.TempDir(), "c")
	kept := filepath.Join(target+".output-base", "f")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"-dir", target, "-repo", filepath.Join(t.TempDir(), "none")}); code != 2 {
		t.Fatalf("code %d", code)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error("removed an output base it did not create")
	}
}
