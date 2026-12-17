package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
)

const fixture = `name: Legacy
on:
  push:
    branches: [ main ]
  pull_request:
    # comment inside the block
    branches: [ main ]
    paths:
      - '**.go'
jobs: {}
`

func TestSet_should_ChangeOnlyThePullRequestBranch_And_RoundTrip(t *testing.T) {
	t.Parallel()
	off, err := set(fixture, false)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(fixture, "    # comment inside the block\n    branches: [ main ]", "    # comment inside the block\n    branches: [ ci-legacy-off ]", 1)
	if off != want {
		t.Fatalf("off rewrote the wrong lines:\n%s", off)
	}
	if on, err := state(off); err != nil || on {
		t.Fatalf("state(off) = %v, %v", on, err)
	}
	back, err := set(off, true)
	if err != nil || back != fixture {
		t.Fatalf("on did not restore the original (%v):\n%s", err, back)
	}
}

func TestSet_should_Fail_When_PullRequestHasNoBranchLine(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"push only":          "on:\n  push:\n    branches: [ main ]\n",
		"no branches filter": "on:\n  pull_request:\n    paths: ['a']\n  push:\n    branches: [ main ]\n",
		"unexpected branch":  "on:\n  pull_request:\n    branches: [ release ]\n",
	} {
		if _, err := set(content, false); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestRun_should_WriteNothing_When_AnyRegisteredWorkflowIsMalformed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := filepath.Join(dir, "good.yml")
	if err := os.WriteFile(good, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.yml"), []byte("on: push\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"off"}, dir, []string{"good.yml", "bad.yml"}, io.Discard); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := os.ReadFile(good); string(got) != fixture {
		t.Fatal("good.yml was modified although the run failed")
	}
}

// Drift guard: the registry and the workflows that carry the sentinel branch must be the same set.
func TestRegistry_should_MatchTheWorkflowsThatUseTheSentinelBranch(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".github", "workflows")
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found under %s: %v", dir, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "["+" "+offBranch) || strings.Contains(string(raw), "["+offBranch) {
			if !slices.Contains(registry, filepath.Base(f)) {
				t.Errorf("%s targets %s but is not in the legacy-ci registry", filepath.Base(f), offBranch)
			}
		}
	}
	for _, name := range registry {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("registered workflow %s: %v", name, err)
			continue
		}
		if _, err := state(string(raw)); err != nil {
			t.Errorf("registered workflow %s: %v", name, err)
		}
	}
}
