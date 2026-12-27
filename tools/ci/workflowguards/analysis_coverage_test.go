package workflowguards

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

type guardStep struct{ Name, If, Run string }

func jobSteps(t *testing.T, root, file, job string) []guardStep {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows", file))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct{ Steps []guardStep }
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return wf.Jobs[job].Steps
}

func stepRunning(t *testing.T, steps []guardStep, fragment string) guardStep {
	t.Helper()
	i := slices.IndexFunc(steps, func(s guardStep) bool { return strings.Contains(s.Run, fragment) })
	if i < 0 {
		t.Fatalf("no step runs %q", fragment)
	}
	return steps[i]
}

// scopeRule returns the `case "$f" in ... esac` lines that decide whether a PR needs a build.
func scopeRule(t *testing.T, steps []guardStep) []string {
	t.Helper()
	_, rest, found := strings.Cut(stepRunning(t, steps, `case "$f" in`).Run, `case "$f" in`)
	body, _, closed := strings.Cut(rest, "esac")
	if !found || !closed {
		t.Fatal("unterminated case block")
	}
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// pr-guards skips its full-graph analysis exactly when the required `bazel` job does its own, so both
// jobs must classify a PR the same way and the bazel job's check must depend on nothing but that.
func TestFullGraphAnalysisRunsOnEveryPR(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	bazel := jobSteps(t, root, "bazel.yml", "bazel")
	guards := jobSteps(t, root, "backlog-scaffolding-guard.yml", "pr-guards")

	if got, want := scopeRule(t, guards), scopeRule(t, bazel); !slices.Equal(got, want) {
		t.Errorf("pr-guards scope rule differs from bazel.yml's:\n got %q\nwant %q", got, want)
	}
	if got := stepRunning(t, bazel, "check-platform-targets.sh").If; got != "steps.scope.outputs.code == 'true' && matrix.half != 'server'" {
		t.Errorf("bazel job's platform target check has if %q; pr-guards assumes bazel-rest (or a push's single job) runs it whenever code == 'true'", got)
	}
	script, err := os.ReadFile(filepath.Join(root, "tools/bzl/check-platform-targets.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "$bz build --nobuild --keep_going ${lock[@]+\"${lock[@]}\"} //...") {
		t.Error("check-platform-targets.sh no longer analyses //..., which pr-guards relies on")
	}
	const skipOnly = "(steps.scope.outputs.code != 'true' || vars.BAZEL_ADVISORY == 'true')"
	if got := stepRunning(t, guards, "--nobuild //...").If; !strings.Contains(got, skipOnly) {
		t.Errorf("pr-guards analysis step must run when the bazel job does not cover it: if %q lacks %q", got, skipOnly)
	}
}
