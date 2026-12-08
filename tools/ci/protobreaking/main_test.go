package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	oneField  = "syntax = \"proto3\";\npackage a.v1;\nmessage M {\n  string one = 1;\n}\n"
	twoFields = "syntax = \"proto3\";\npackage a.v1;\nmessage M {\n  string one = 1;\n  string two = 2;\n}\n"
	noFields  = "syntax = \"proto3\";\npackage a.v1;\nmessage M {}\n"
)

type repo struct {
	t   *testing.T
	dir string
}

// newRepo has main with one field, and a branch `feature` forked there with two unrelated commits
// (so its HEAD^1 is not the fork point). main then gains a second field, so `feature` is stale.
func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t: t, dir: t.TempDir()}
	r.git("init", "--quiet", "--initial-branch=main")
	r.write("buf.yaml", "version: v2\nmodules:\n  - path: proto\nbreaking:\n  use:\n    - FILE\n")
	r.commit("proto/a/v1/a.proto", oneField)
	r.git("checkout", "--quiet", "-b", "feature")
	r.commit("unrelated.txt", "x\n")
	r.commit("unrelated.txt", "y\n")
	r.git("checkout", "--quiet", "main")
	r.commit("proto/a/v1/a.proto", twoFields)
	r.git("checkout", "--quiet", "feature")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	// No inherited GIT_DIR (it would point the fixture at a real repository) and no host config.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(name, content string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(name, content string) {
	r.t.Helper()
	r.write(name, content)
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", name)
}

func (r repo) base(before string) string {
	r.t.Helper()
	got, err := baseCommit(comparison{repo: r.dir, before: before, mainRef: "main"})
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func TestBaseCommit_should_ReturnTheForkPoint_When_MainHasMovedOn(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	if got, want := r.base(""), r.git("rev-parse", "main~1"); got != want {
		t.Errorf("base = %s, want fork point %s", got, want)
	}
}

func TestBaseCommit_should_ReturnBefore_When_APushNamesThePreviousTip(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	want := r.git("rev-parse", "main")
	if got := r.base(want); got != want {
		t.Errorf("base = %s, want %s", got, want)
	}
	if got, fork := r.base(strings.Repeat("0", 40)), r.git("rev-parse", "main~1"); got != fork {
		t.Errorf("all-zero before: base = %s, want fork point %s", got, fork)
	}
}

func TestBaseCommit_should_ReturnThePreviousCommit_When_HeadIsOnMainAndClean(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.git("checkout", "--quiet", "main")
	if got, want := r.base(""), r.git("rev-parse", "HEAD^1"); got != want {
		t.Errorf("base = %s, want %s", got, want)
	}
	r.write("proto/a/v1/a.proto", noFields)
	if got, want := r.base(""), r.git("rev-parse", "HEAD"); got != want {
		t.Errorf("uncommitted proto edit: base = %s, want HEAD %s", got, want)
	}
}

func TestWithoutRepoOverrides_should_KeepOtherVariables(t *testing.T) {
	t.Parallel()
	got := withoutRepoOverrides([]string{"GIT_DIR=/x", "PATH=/bin", "GIT_INDEX_FILE=/i", "GIT_CONFIG_COUNT=0",
		"GIT_WORK_TREE=/w", "GIT_COMMON_DIR=/c"})
	if want := []string{"PATH=/bin", "GIT_CONFIG_COUNT=0"}; !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
}

func TestExportProto_should_WriteTheBaseTree_When_TheWorkingTreeDiffers(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	out := t.TempDir()
	if err := exportProto(r.dir, r.git("rev-parse", "main"), out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "proto/a/v1/a.proto"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != twoFields {
		t.Errorf("exported proto = %q, want main's", got)
	}
}

func TestCheck_should_FailOnlyForTheBranchsOwnBreakingChange_When_MainHasMovedOn(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("buf"); err != nil {
		t.Skip("buf is not on PATH")
	}
	r := newRepo(t)
	run := func() (string, error) {
		var out bytes.Buffer
		err := check(comparison{repo: r.dir, mainRef: "main"}, &out, &out)
		return out.String(), err
	}
	if out, err := run(); err != nil {
		t.Fatalf("stale branch: %v\n%s", err, out)
	}
	r.commit("proto/a/v1/a.proto", noFields)
	out, err := run()
	if err == nil || !strings.Contains(out, `Previously present field "1"`) {
		t.Fatalf("deleted field: err = %v, output:\n%s", err, out)
	}
}
