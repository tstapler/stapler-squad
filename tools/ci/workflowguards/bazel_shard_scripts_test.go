package workflowguards

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

func coverageStep(t *testing.T, name string) string {
	t.Helper()
	return jobStep(t, "coverage", name)
}

func jobStep(t *testing.T, job, name string) string {
	t.Helper()
	var wf struct {
		Jobs map[string]struct{ Steps []struct{ Name, Run string } }
	}
	parseBazelYAML(t, &wf)
	for _, s := range wf.Jobs[job].Steps {
		if s.Name == name {
			return s.Run
		}
	}
	t.Fatalf("no %s step %q", job, name)
	return ""
}

func parseBazelYAML(t *testing.T, into any) {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows/bazel.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

// runStep runs a step script the way Actions does, in a directory holding affected.txt (none for "-").
func runStep(t *testing.T, script, affected, path string, env ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if affected != "-" {
		if err := os.WriteFile(filepath.Join(dir, "affected.txt"), []byte(affected), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(dir, "output")
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + path + os.Getenv("PATH"), "GITHUB_OUTPUT=" + output}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out) + err.Error(), ""
	}
	set, err := os.ReadFile(output)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(out), string(set)
}

func TestShardNeed_should_SkipOnlyWhenEveryGateIsFalse(t *testing.T) {
	t.Parallel()
	script := coverageStep(t, "Anything for this shard?")
	off := []string{"MODE=subset", "GUARDS=false", "ORACLE=false", "SCANNER=false", "MCP=false", "SMOKE=false", "JEST=false"}
	for _, shard := range []string{"race", "race-b", "guards", "smoke", "jest"} {
		base := []string{"SHARD=" + shard, "GITHUB_EVENT_NAME=pull_request"}
		if _, got := runStep(t, script, "//config:config_test\n", "", append(base, off...)...); got != "run=false\n" {
			t.Errorf("%s with every gate false: %q", shard, got)
		}
		// A selector that failed or did not run leaves the gates unset.
		if _, got := runStep(t, script, "", "", append(base, "MODE=all")...); got != "run=true\n" {
			t.Errorf("%s with unset gates: %q", shard, got)
		}
	}
	env := append([]string{"SHARD=race", "GITHUB_EVENT_NAME=pull_request"}, off...)
	if _, got := runStep(t, script, "//session/git:git_test\n", "", env...); got != "run=true\n" {
		t.Errorf("affected session test must run the race shard: %q", got)
	}
}

func TestRaceStep_should_AlwaysAddServerMCP_When_ItsGateIsOpen(t *testing.T) {
	t.Parallel()
	script := coverageStep(t, "Race on affected targets")
	bin := t.TempDir()
	fake := "#!/bin/sh\nif [ \"$1\" = query ]; then echo //server:server_test; else echo \"bazel $*\"; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "bazel"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		affected, mode, mcp string
		want, not           string
	}{
		"subset":          {"//server:server_test\n", "subset", "false", "//server:server_test", "//server/mcp/..."},
		"subset with mcp": {"//server:server_test\n", "subset", "true", "//server/mcp/... //server:server_test", "nothing"},
		"everything":      {"//...\n", "all", "", "//server/mcp/...", "//server:server_test"},
		"nothing":         {"", "none", "false", "nothing to race", "bazel test"},
		"selector died":   {"-", "all", "", "exit status 1", "bazel test"},
	} {
		// server and server/mcp belong to the second runner.
		out, _ := runStep(t, script, c.affected, bin+string(os.PathListSeparator), "MODE="+c.mode, "MCP="+c.mcp, "SHARD=race-b")
		if !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Errorf("%s: want %q and not %q in:\n%s", name, c.want, c.not, out)
		}
	}
}

func TestRaceStep_should_RaceEveryTargetExactlyOnce_When_SplitAcrossTwoRunners(t *testing.T) {
	t.Parallel()
	script := coverageStep(t, "Race on affected targets")
	want := []string{
		"//server/services/backlogsvc:backlogsvc_test", "//server/services:services_test", "//server:server_test",
		"//server/mcp/backlogtools:backlogtools_test", "//server/a:a_test", "//server/b:b_test", "//session/c:c_test",
	}
	bin := t.TempDir()
	fake := "#!/bin/sh\nif [ \"$1\" = query ]; then printf '%s\\n' " + strings.Join(want, " ") + "; else shift; for a; do case \"$a\" in //*) echo \"raced $a\";; esac; done; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "bazel"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, shard := range raceShards(t) {
		out, _ := runStep(t, script, "//server:server_test\n", bin+string(os.PathListSeparator), "MODE=subset", "MCP=true", "SHARD="+shard)
		for _, line := range strings.Split(out, "\n") {
			if target, ok := strings.CutPrefix(line, "raced "); ok {
				got = append(got, target)
			}
		}
	}
	want = append(want, "//server/mcp/...")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the two runners together raced %q, want %q", got, want)
	}
}

// raceShards reads the matrix, so a renamed or added race shard is held to the same partition.
func raceShards(t *testing.T) []string {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct {
					Include []struct{ Shard, Parts string }
				}
			}
		}
	}
	parseBazelYAML(t, &wf)
	var shards []string
	for _, m := range wf.Jobs["coverage"].Strategy.Matrix.Include {
		if m.Parts == "race" {
			shards = append(shards, m.Shard)
		}
	}
	return shards
}

func TestRaceShards_should_BeToldTheirShardAndRaceOnlyOnPullRequests_When_Split(t *testing.T) {
	t.Parallel()
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string
				Env  map[string]string
			}
		}
	}
	parseBazelYAML(t, &wf)
	// The scope step skips race-b on a push and the race step partitions, both by SHARD.
	needShard := map[string]bool{"Does this change need a build?": true, "Race on affected targets": true}
	for _, s := range wf.Jobs["coverage"].Steps {
		if needShard[s.Name] && s.Env["SHARD"] == "${{ matrix.shard }}" {
			delete(needShard, s.Name)
		}
	}
	if len(needShard) != 0 {
		t.Errorf("steps missing or not given SHARD from the matrix: %v", needShard)
	}
	// A push runs the full suite on exactly one of them: two would be two writers on one cache prefix.
	scope := coverageStep(t, "Does this change need a build?")
	var onPush []string
	for _, shard := range raceShards(t) {
		if _, got := runStep(t, scope, "-", "", "PR=", "PARTS=race", "SHARD="+shard); got == "code=true\n" {
			onPush = append(onPush, shard)
		}
	}
	if !slices.Equal(onPush, []string{"race"}) {
		t.Errorf("race shards that run on a push: %q", onPush)
	}
}

// Each runner selects on its own, so one whose selector failed or disagreed must not leave a green PR.
func TestRaceSplit_should_GoRed_When_TheRunnersSelectionsDiffer(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	for name, script := range map[string]string{
		"go":    "#!/bin/sh\nexit 1\n",
		"bazel": "#!/bin/sh\nif [ \"$1\" = query ]; then echo //server:server_test; fi\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := bin + string(os.PathListSeparator)
	race := coverageStep(t, "Race on affected targets")
	// The selector exiting non-zero is red on its own runner.
	_, got := runStep(t, coverageStep(t, "Select the affected targets (pull requests)"), "-", path, "RUNNER_TEMP="+bin)
	if !strings.Contains(got, "failed=true\n") {
		t.Errorf("a selector that exits non-zero must report failed=true: %q", got)
	}
	if out, _ := runStep(t, race, "", path, "SHARD=race", "MCP=false", "FAILED=true"); !strings.Contains(out, "exit status 1") {
		t.Errorf("a failed selection passed:\n%s", out)
	}
	// Its internal fallback to //... exits zero, so the two runners' digests are compared instead.
	digest := func(shard, affected string) string {
		out, set := runStep(t, race, affected, path, "SHARD="+shard, "MODE=subset", "MCP=false")
		_, sum, ok := strings.Cut(strings.TrimSpace(set), shard+"=")
		if !ok {
			t.Fatalf("%s wrote no digest: %q\n%s", shard, set, out)
		}
		return sum
	}
	agreed, other := digest("race", "//server:server_test\n"), digest("race-b", "//server:server_test\n")
	fallback := digest("race-b", "//...\n")
	compare := jobStep(t, "bazel-coverage", "All coverage shards passed")
	for name, c := range map[string]struct {
		a, b string
		red  bool
	}{
		"same list":              {agreed, other, false},
		"neither raced":          {"", "", false},
		"one fell back":          {agreed, fallback, true},
		"one had nothing to run": {agreed, "", true},
	} {
		out, _ := runStep(t, compare, "-", "", "RESULT=success", "RACE="+c.a, "RACE_B="+c.b)
		if red := strings.Contains(out, "exit status"); red != c.red {
			t.Errorf("%s: red=%v, want %v\n%s", name, red, c.red, out)
		}
	}
}

// The comparison is only as good as the wiring that carries each digest to it.
func TestRaceDigests_should_ReachTheAggregator_When_Split(t *testing.T) {
	t.Parallel()
	var wf struct {
		Jobs map[string]struct {
			Outputs map[string]string
			Steps   []struct {
				ID, Name string
				Env      map[string]string
			}
		}
	}
	parseBazelYAML(t, &wf)
	for _, shard := range raceShards(t) {
		if got := wf.Jobs["coverage"].Outputs[shard]; got != "${{ steps.race.outputs."+shard+" }}" {
			t.Errorf("coverage output %s = %q", shard, got)
		}
	}
	env := map[string]string{}
	for _, j := range []string{"coverage", "bazel-coverage"} {
		for _, s := range wf.Jobs[j].Steps {
			for k, v := range s.Env {
				env[s.Name+"/"+k] = v
			}
			if s.Name == "Race on affected targets" && s.ID != "race" {
				t.Errorf("the outputs name step id race, got %q", s.ID)
			}
		}
	}
	for key, want := range map[string]string{
		"Race on affected targets/FAILED":   "${{ steps.select.outputs.failed }}",
		"All coverage shards passed/RACE":   "${{ needs.coverage.outputs.race }}",
		"All coverage shards passed/RACE_B": "${{ needs.coverage.outputs.race-b }}",
	} {
		if env[key] != want {
			t.Errorf("%s = %q, want %q", key, env[key], want)
		}
	}
}

// halfTargets runs the bazel job's target step for one half and returns the pattern file it wrote.
func halfTargets(t *testing.T, script, half, mode, builds string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "affected-builds.txt"), []byte(builds), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "output")
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GITHUB_OUTPUT=" + output, "HALF=" + half, "SELECT_MODE=" + mode}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s/%s: %v\n%s", half, mode, err, out)
	}
	targets, err := os.ReadFile(filepath.Join(dir, "bazel-targets.txt"))
	if err != nil {
		t.Fatal(err)
	}
	set, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return string(targets), string(set)
}

func TestHalfTargets_should_CoverTheSelectionOnce_When_APullRequestIsSplit(t *testing.T) {
	t.Parallel()
	script := jobStep(t, "bazel", "Targets for this half")
	builds := "//server:server_test\n//server/services:services_test\n//serverless:x_test\n//session:session_test\n//:stapler-squad\n//web-app:jest\n"
	server, _ := halfTargets(t, script, "server", "subset", builds)
	rest, _ := halfTargets(t, script, "rest", "subset", builds)
	if server != "//server:server_test\n//server/services:services_test\n" || rest != "//serverless:x_test\n//session:session_test\n" {
		t.Errorf("subset split: server %q rest %q", server, rest)
	}
	server, _ = halfTargets(t, script, "server", "all", "")
	rest, _ = halfTargets(t, script, "rest", "all", "")
	if server != "//server/...\n" || !strings.HasPrefix(rest, "//...\n-//server/...\n") {
		t.Errorf("full split: server %q rest %q", server, rest)
	}
	for _, c := range []struct{ half, mode, builds, want string }{
		{"server", "subset", "//session:session_test\n", "build=false\nneed=false\n"},
		{"rest", "subset", "//server:server_test\n", "build=false\nneed=true\n"},
		{"server", "none", "", "build=false\nneed=false\n"},
		{"all", "", "", "build=true\nneed=true\n"},
	} {
		if _, got := halfTargets(t, script, c.half, c.mode, c.builds); got != c.want {
			t.Errorf("%s/%s: got %q want %q", c.half, c.mode, got, c.want)
		}
	}
}

func TestWaitStep_should_FailUnlessTheOtherHalfPassed(t *testing.T) {
	t.Parallel()
	script := jobStep(t, "bazel", "Wait for bazel-rest")
	for name, c := range map[string]struct {
		gh, want string
	}{
		"passed":    {"echo 'completed success 1'", "bazel-rest passed"},
		"failed":    {"echo 'completed failure 1'", "exit status 1"},
		"cancelled": {"echo 'completed cancelled 1'", "exit status 1"},
		"skipped":   {"echo 'completed skipped 1'", "exit status 1"},
		"slow":      {`case "$2" in *annotations) echo 'CI-BUDGET-EXCEEDED: x' ;; *) echo 'completed failure 1' ;; esac`, "::error::CI-BUDGET-EXCEEDED: bazel-rest"},
		"missing":   {":", "exit status 1"},
		"api error": {"exit 1", "exit status 1"},
	} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"+c.gh+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		out, _ := runStep(t, script, "-", bin+string(os.PathListSeparator), "POLL_SECONDS=0")
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: want %q in:\n%s", name, c.want, out)
		}
	}
}
