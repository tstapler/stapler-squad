package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

func prFixture() []string {
	return append(fixture(), append(pkgs("session/instance", "tools/ci/testshards", "cmd/ssq", "brandnewroot"),
		strings.TrimSuffix(module, "/"))...)
}

func TestPRPlan_should_AssignEveryPackageExactlyOnce(t *testing.T) {
	t.Parallel()
	got, err := partition(prPlan.shards, prFixture())
	if err != nil {
		t.Fatal(err)
	}
	var union []string
	for _, p := range got {
		union = append(union, p...)
	}
	assertSamePackages(t, union, prFixture())
	if !slices.Equal(prPlan.roots, []string{"./..."}) {
		t.Errorf("roots = %v: the PR full suite is the whole module", prPlan.roots)
	}
	for _, p := range append(pkgs("brandnewroot", "cmd/ssq"), strings.TrimSuffix(module, "/")) {
		if !slices.Contains(got["rest"], p) {
			t.Errorf("%s not in rest: %v", p, got["rest"])
		}
	}
}

func assertSamePackages(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("packages run = %v, want each of %v once", got, want)
	}
}

type prWorkflow struct {
	Jobs map[string]struct {
		Name            string
		If              string
		ContinueOnError any `yaml:"continue-on-error"`
		Strategy        struct {
			FailFast *bool `yaml:"fail-fast"`
			// A map, so an exclude, include or second axis is visible.
			Matrix map[string]any
		}
		Steps []prStep
	}
}

type prStep struct {
	Name, Run, If   string
	ContinueOnError any `yaml:"continue-on-error"`
	Env             map[string]string
}

// matrixShards returns the shard job's legs.
func matrixShards(t *testing.T, matrix map[string]any) []string {
	t.Helper()
	list, ok := matrix["shard"].([]any)
	if !ok || len(matrix) != 1 {
		t.Fatalf("matrix = %v: want only a shard list; exclude, include or another axis changes which legs run", matrix)
	}
	var out []string
	for _, v := range list {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// assertAlwaysGates fails if the step can be skipped or its failure ignored.
func assertAlwaysGates(t *testing.T, s prStep) {
	t.Helper()
	if s.If != "" || s.ContinueOnError != nil {
		t.Errorf("step %q: if = %q, continue-on-error = %v; want neither", s.Name, s.If, s.ContinueOnError)
	}
}

func readBuildWorkflow(t *testing.T) prWorkflow {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows/build.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// Only the two Go test jobs: other jobs have shapes this struct does not describe.
	var all struct{ Jobs map[string]yaml.Node }
	if err := yaml.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	var wf prWorkflow
	only := map[string]yaml.Node{"test-shard": all.Jobs["test-shard"], "test-affected": all.Jobs["test-affected"]}
	out, err := yaml.Marshal(map[string]any{"jobs": only})
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(out, &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// The plan only covers every package if the matrix runs every shard.
func TestBuild_should_RunEveryPRShardExactlyOnce(t *testing.T) {
	t.Parallel()
	job := readBuildWorkflow(t).Jobs["test-shard"]
	var want []string
	for _, s := range prPlan.shards {
		want = append(want, s.name)
	}
	assertSamePackages(t, matrixShards(t, job.Strategy.Matrix), want)
	if job.If != "" || job.ContinueOnError != nil {
		t.Errorf("test-shard: if = %q, continue-on-error = %v; either would hide a leg's packages", job.If, job.ContinueOnError)
	}
	i := slices.IndexFunc(job.Steps, func(s prStep) bool { return s.Name == "Run affected-package tests" })
	if i < 0 {
		t.Fatal("test-shard has no test step")
	}
	assertAlwaysGates(t, job.Steps[i])
	if job.Strategy.FailFast == nil || *job.Strategy.FailFast {
		t.Error("test-shard must set fail-fast: false")
	}
}

func TestBuild_should_ReportOneVerdictUnderTheOldCheckName(t *testing.T) {
	t.Parallel()
	job := readBuildWorkflow(t).Jobs["test-affected"]
	if job.Name != "Test (affected packages only, fast signal)" {
		t.Errorf("name = %q", job.Name)
	}
	if job.If != "always() && needs.test-shard.result != 'skipped'" {
		t.Errorf("if = %q: a failed or cancelled shard must not skip the verdict", job.If)
	}
	if job.ContinueOnError != nil {
		t.Errorf("test-affected: continue-on-error = %v", job.ContinueOnError)
	}
	for _, s := range job.Steps {
		if s.Name != "Require every test shard to pass" {
			continue
		}
		assertAlwaysGates(t, s)
		if s.Env["SHARD_RESULT"] != "${{ needs.test-shard.result }}" {
			t.Fatalf("verdict step: env = %v", s.Env)
		}
		requireTools(t, "bash")
		for result, pass := range map[string]bool{"success": true, "failure": false, "cancelled": false, "": false} {
			cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", s.Run)
			cmd.Env = append(os.Environ(), "SHARD_RESULT="+result)
			if err := cmd.Run(); (err == nil) != pass {
				t.Errorf("result %q: err = %v, want pass = %v", result, err, pass)
			}
		}
		return
	}
	t.Fatal("test-affected has no verdict step")
}

func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
}

// prStubs stand in for the tools the shard step calls. `go run ./tools/ci/testshards` is replayed
// from files holding the real partition's answer; gotestsum records the packages it was given.
var prStubs = map[string]string{
	"git":     "#!/bin/sh\necho base\n",
	"python3": "#!/bin/sh\ncat \"$STUB_DIR/affected\"\n",
	"go": `#!/bin/sh
if [ "$4" = -filter ]; then
  grep -Fxf "$STUB_DIR/shard-$5" || true
else
  cat "$STUB_DIR/shard-$4"
fi
`,
	"mem-sampler": "#!/bin/sh\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n",
	"gotestsum": `#!/bin/sh
for a in "$@"; do
  case "$a" in
    ./...|` + module + `*|` + strings.TrimSuffix(module, "/") + `) echo "$a" >> "$STUB_DIR/tested" ;;
  esac
done
[ "$SHARD" != "$FAIL_SHARD" ]
`,
}

// runPRShards runs the shard step once per matrix leg and returns every package handed to gotestsum.
func runPRShards(t *testing.T, affected []string, failShard string) (tested []string, failed []string) {
	t.Helper()
	requireTools(t, "bash", "grep")
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range prStubs {
		write(name, body, 0o755)
	}
	byShard, err := partition(prPlan.shards, prFixture())
	if err != nil {
		t.Fatal(err)
	}
	for name, members := range byShard {
		write("shard-"+name, strings.Join(members, "\n")+"\n", 0o644)
	}
	write("affected", strings.Join(affected, "\n")+"\n", 0o644)
	script := affectedStep(t, "pull_request", "base", "")
	for _, s := range matrixShards(t, readBuildWorkflow(t).Jobs["test-shard"].Strategy.Matrix) {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
		cmd.Dir = dir
		cmd.Env = isolatedEnv("PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"STUB_DIR="+dir, "RUNNER_TEMP="+dir, "SHARD="+s, "FAIL_SHARD="+failShard)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("shard %s: %v\n%s", s, err, out)
			failed = append(failed, s)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tested"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Fields(string(raw)), failed
}

func TestShardStep_should_TestEveryPackageExactlyOnce_When_TheChangeCannotBeNarrowed(t *testing.T) {
	t.Parallel()
	tested, failed := runPRShards(t, []string{"__ALL__"}, "")
	if len(failed) != 0 {
		t.Fatalf("failed shards: %v", failed)
	}
	assertSamePackages(t, tested, prFixture())
}

func TestShardStep_should_TestEveryAffectedPackageExactlyOnce(t *testing.T) {
	t.Parallel()
	// Two shards get work and the third none, which must still pass.
	affected := pkgs("session/backlog", "server", "server/services")
	tested, failed := runPRShards(t, affected, "")
	if len(failed) != 0 {
		t.Fatalf("failed shards: %v", failed)
	}
	assertSamePackages(t, tested, affected)
}

// The full suite and an affected subset are separate gotestsum calls in the step.
func TestShardStep_should_FailOnlyTheShardWhoseTestsFail(t *testing.T) {
	t.Parallel()
	for name, affected := range map[string][]string{
		"full suite":      {"__ALL__"},
		"affected subset": pkgs("session/backlog", "session/instance", "server"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, failed := runPRShards(t, affected, "session")
			if !slices.Equal(failed, []string{"session"}) {
				t.Fatalf("failed shards = %v, want [session]", failed)
			}
		})
	}
}

func TestFilterShard_should_KeepEveryPackageInExactlyOneShard(t *testing.T) {
	t.Parallel()
	in := strings.Join(prFixture(), "\n")
	var union []string
	for _, s := range prPlan.shards {
		got, err := filterShard(prPlan.shards, s.name, strings.NewReader(in))
		if err != nil {
			t.Fatal(err)
		}
		union = append(union, got...)
	}
	assertSamePackages(t, union, prFixture())
}

func TestRun_should_FilterStdinToTheShard(t *testing.T) {
	t.Parallel()
	list := func([]string) ([]string, error) { t.Error("-filter must not list"); return nil, nil }
	in := strings.Join(pkgs("session/backlog", "session/instance", "server"), "\n")
	var out strings.Builder
	if code := run([]string{"-pr", "-filter", "session"}, list, strings.NewReader(in), &out, os.Stderr); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got, want := out.String(), module+"session/instance\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}
