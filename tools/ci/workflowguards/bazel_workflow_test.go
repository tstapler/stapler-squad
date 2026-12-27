package workflowguards

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

type guardedWorkflow struct {
	Jobs map[string]struct {
		Steps []struct{ Name, If, Run string }
	}
}

var bazelBuilds = regexp.MustCompile(`\bbazel (build|test|run)\s`)

func readBazelWorkflow(t *testing.T) guardedWorkflow {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows/bazel.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf guardedWorkflow
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// An always() step keeps running after a newer push cancels the run, and holds up that push's jobs.
func TestBazelWorkflow_should_StopReportingSteps_When_TheRunIsCancelled(t *testing.T) {
	t.Parallel()
	allowed := map[string]bool{"Publish and report the remote cache": true}
	for job, j := range readBazelWorkflow(t).Jobs {
		for _, s := range j.Steps {
			if strings.Contains(s.If, "always()") && !allowed[s.Name] {
				t.Errorf("job %q step %q: use !cancelled() instead of always()", job, s.Name)
			}
		}
	}
}

// A build without the flags cannot read the remote cache, and its outputs are never uploaded to it.
func TestBazelWorkflow_should_UseTheRemoteCache_When_TheBazelJobBuilds(t *testing.T) {
	t.Parallel()
	checked := 0
	for _, s := range readBazelWorkflow(t).Jobs["bazel"].Steps {
		script := shellComment.ReplaceAllString(strings.ReplaceAll(s.Run, "\\\n", " "), "")
		for line := range strings.SplitSeq(script, "\n") {
			if !bazelBuilds.MatchString(line) || strings.Contains(line, "echo ") {
				continue
			}
			checked++
			if !strings.Contains(line, "$REMOTE_CACHE_FLAGS") {
				t.Errorf("step %q: %q needs $REMOTE_CACHE_FLAGS", s.Name, strings.TrimSpace(line))
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no bazel build in the bazel job; the guard is not reading the workflow")
	}
}

// The gazelle gate runs bazel itself, and a timed-out main run must still publish its cache.
func TestBazelWorkflow_should_KeepGateFlagsAndAlwaysFlush(t *testing.T) {
	t.Parallel()
	gates, flushes := false, 0
	for job, j := range readBazelWorkflow(t).Jobs {
		for _, s := range j.Steps {
			if strings.Contains(s.Run, `BAZEL_BUILD_FLAGS="--config=ci $REMOTE_CACHE_FLAGS"`) {
				gates = true
			}
			if s.Name == "Publish and report the remote cache" {
				flushes++
				if !strings.Contains(s.If, "always()") {
					t.Errorf("job %q: the cache flush must keep always()", job)
				}
			}
		}
	}
	if !gates || flushes == 0 {
		t.Errorf("gate build flags set = %v, flush steps = %d", gates, flushes)
	}
}

// The bazel job leaves these out on pull requests, so a coverage shard has to run them.
func TestBazelWorkflow_should_RunElsewhere_When_TheBazelJobExcludesATarget(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows/bazel.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct{ Include []map[string]string }
			}
			Steps []struct{ Name, Run string }
		}
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, m := range wf.Jobs["coverage"].Strategy.Matrix.Include {
		parts = append(parts, strings.Fields(m["parts"])...)
	}
	if !slices.Contains(parts, "smoke") || !slices.Contains(parts, "jest") {
		t.Errorf("parts %v: want a smoke shard and a jest shard", parts)
	}
	excluded := false
	for _, s := range wf.Jobs["bazel"].Steps {
		// otel_modcache and otelc_bin are inputs of //:stapler-squad, so the smoke shard's build covers them.
		excluded = excluded || strings.Contains(s.Run, "grep -vxE '//(:stapler-squad|web-app:jest|:otel_modcache|:otelc_bin)' > bazel-targets.txt") &&
			strings.Contains(s.Run, "//... -//server/... -//:stapler-squad -//web-app:jest -//:otel_modcache -//:otelc_bin >")
	}
	if !excluded {
		t.Error("the bazel job's PR exclusions changed; give each excluded target a coverage shard and update this test")
	}
	runs := ""
	for _, s := range wf.Jobs["coverage"].Steps {
		runs += s.Run + "\n"
	}
	for _, want := range []string{"bazel build //:stapler-squad", "//web-app:jest", "//server/mcp/...", "TestMCPHandshakeSubprocess"} {
		if !strings.Contains(runs, want) {
			t.Errorf("no coverage step runs %q", want)
		}
	}
}
