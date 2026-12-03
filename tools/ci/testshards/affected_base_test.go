package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

// affectedStep returns build.yml's affected-package test script with its expressions filled in.
func affectedStep(t *testing.T, event, baseSHA, before string) string {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	wf := readSteps(t, filepath.Join(root, ".github/workflows/build.yml"))
	for _, s := range wf.Jobs["test-affected"].Steps {
		if s.Name == "Run affected-package tests" {
			return strings.NewReplacer(
				"${{ github.event_name }}", event,
				"${{ github.event.pull_request.base.sha }}", baseSHA,
				"${{ github.event.before }}", before,
			).Replace(s.Run)
		}
	}
	t.Fatal("build.yml has no affected-package test step")
	return ""
}

type stepsWorkflow struct {
	Jobs map[string]struct {
		Steps []struct{ Name, Run string }
	}
}

func readSteps(t *testing.T, file string) stepsWorkflow {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var wf stepsWorkflow
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

type gitRepo struct {
	t   *testing.T
	dir string
}

// isolatedEnv drops inherited GIT_* variables: a GIT_DIR or GIT_WORK_TREE from a hook or caller
// would point these commands at that repository instead of the scratch one.
func isolatedEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	return append(env, extra...)
}

func (r gitRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = isolatedEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r gitRepo) commit(file string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, file), []byte(file), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", file)
	r.git("commit", "-q", "-m", file)
	return r.git("rev-parse", "HEAD")
}

// diffSeenByStep runs the step with a python3 stub that records the files test-affected.py
// would diff for the base the step passes it.
func diffSeenByStep(t *testing.T, repo gitRepo, script string) string {
	t.Helper()
	bin := t.TempDir()
	seen := filepath.Join(bin, "seen")
	stub := "#!/bin/sh\ngit diff --name-only \"$2...HEAD\" > \"$SEEN\"\n"
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = repo.dir
	cmd.Env = isolatedEnv("PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "SEEN="+seen)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(raw)), " ")
}

// A PR job checks out the merge of the head into current main, while base.sha stays at the base of
// the PR's last event. Diffing against base.sha counts main's later commits as the PR's, and one
// lint-config change there ran the whole suite on unrelated PRs.
func TestAffectedStep_should_DiffOnlyThePR_When_MainMovedPastTheEventBase(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	repo := gitRepo{t: t, dir: t.TempDir()}
	repo.git("init", "-q", "-b", "main")
	eventBase := repo.commit("base.txt")
	repo.git("checkout", "-q", "-b", "pr")
	repo.commit("pr.go")
	repo.git("checkout", "-q", "main")
	repo.commit(".golangci.yml")
	repo.git("checkout", "-q", "--detach")
	repo.git("merge", "-q", "--no-ff", "-m", "merge", "pr")

	if got := diffSeenByStep(t, repo, affectedStep(t, "pull_request", eventBase, "")); got != "pr.go" {
		t.Errorf("pull_request diff = %q, want only the PR's file", got)
	}
	// A push to main has no event base and must keep diffing from the commit before the push.
	if got := diffSeenByStep(t, repo, affectedStep(t, "push", "", eventBase)); got != ".golangci.yml pr.go" {
		t.Errorf("push diff = %q, want everything since event.before", got)
	}
}
