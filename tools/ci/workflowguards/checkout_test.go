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

var fullCloneAllowed = map[string]string{
	"release.yml":        "changing how a release checks out is an owner decision",
	"release-please.yml": "changing how a release checks out is an owner decision",
	"bazel-parity.yml":   "the parity gate clones this checkout locally (P3 fresh clone)",
}

var (
	shellComment = regexp.MustCompile(`(?m)(^|\s)#.*$`)
	// Not a shell parser: it also matches quoted prose, and allows flags between the two words.
	rawBufBreaking = regexp.MustCompile(`\bbuf(\s+-\S+(\s+[^-\s]\S*)?)*\s+breaking\b`)
)

func callsBufBreaking(script string) bool {
	script = strings.ReplaceAll(script, "\\\n", " ")
	return rawBufBreaking.MatchString(shellComment.ReplaceAllString(script, ""))
}

type checkoutStep struct {
	Uses string
	Run  string
	With map[string]string
}

type checkoutJob struct {
	Steps []checkoutStep
}

type checkoutWorkflow struct {
	Jobs map[string]checkoutJob
}

func readWorkflows(t *testing.T) map[string]checkoutWorkflow {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, ".github/workflows/*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]checkoutWorkflow{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var wf checkoutWorkflow
		if err := yaml.Unmarshal(raw, &wf); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		out[filepath.Base(file)] = wf
	}
	return out
}

// fullHistoryFilters returns the `filter` input of each of the job's full-history checkouts.
func (j checkoutJob) fullHistoryFilters() []string {
	var out []string
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["fetch-depth"] == "0" {
			out = append(out, s.With["filter"])
		}
	}
	return out
}

// Historical blobs are about 16 GB: a full-history clone without a blob filter has taken up to
// 77 minutes on hosted runners and used up whole job timeouts. Commits and trees are about 35 MB.
func TestWorkflows_should_FilterBlobs_When_CheckingOutFullHistory(t *testing.T) {
	t.Parallel()
	checked := 0
	for file, wf := range readWorkflows(t) {
		if fullCloneAllowed[file] != "" {
			continue
		}
		for name, job := range wf.Jobs {
			for _, filter := range job.fullHistoryFilters() {
				checked++
				if filter != "blob:none" {
					t.Errorf("%s job %q: checkout with fetch-depth: 0 needs `filter: blob:none`", file, name)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no full-history checkout; the guard is not reading the workflows")
	}
}

func TestFullHistoryFilters_should_ReturnEveryCheckout_When_AJobHasSeveral(t *testing.T) {
	t.Parallel()
	full := func(filter string) checkoutStep {
		return checkoutStep{Uses: "actions/checkout@v4", With: map[string]string{"fetch-depth": "0", "filter": filter}}
	}
	job := checkoutJob{Steps: []checkoutStep{full("blob:none"), {Run: "true"}, full("")}}
	if got, want := job.fullHistoryFilters(), []string{"blob:none", ""}; !slices.Equal(got, want) {
		t.Errorf("filters = %q, want %q", got, want)
	}
}

func TestCallsBufBreaking_should_MatchOnlyDirectCalls(t *testing.T) {
	t.Parallel()
	for script, want := range map[string]bool{
		"buf breaking proto --against '.git#branch=main'": true,
		"set -e\nbuf --debug breaking proto":              true,
		"buf --timeout 5m breaking proto":                 true,
		"buf \\\n  breaking proto":                        true,
		"go run ./tools/ci/protobreaking":                 false,
		"make proto-breaking  # runs buf breaking":        false,
		"buf lint proto":                                  false,
	} {
		if got := callsBufBreaking(script); got != want {
			t.Errorf("callsBufBreaking(%q) = %v, want %v", script, got, want)
		}
	}
}

func TestMakefile_should_NotCallBufBreaking_When_ComparingProtos(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if callsBufBreaking(string(raw)) {
		t.Error("Makefile: run `go run ./tools/ci/protobreaking` instead of `buf breaking`")
	}
}

// A direct call compares with whatever ref it names, which for main's tip fails every branch that
// is behind a proto addition. tools/ci/protobreaking picks the merge base.
func TestWorkflows_should_NotCallBufBreaking_When_ComparingProtos(t *testing.T) {
	t.Parallel()
	for file, wf := range readWorkflows(t) {
		for name, job := range wf.Jobs {
			for _, step := range job.Steps {
				if callsBufBreaking(step.Run) {
					t.Errorf("%s job %q: run `go run ./tools/ci/protobreaking` instead of `buf breaking`", file, name)
				}
			}
		}
	}
}
