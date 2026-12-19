package workflowguards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

// The wrapper's own status must be compared with 124; a bare "124" elsewhere in the script does not count.
var outerTimeoutCheck = regexp.MustCompile(`\$(rc|EXIT_CODE)"? -(eq|ne) 124`)

// A step that reports CI-BUDGET-EXCEEDED for a `timeout` wrapper must first tell a timeout apart from
// an ordinary failure: PR-fix automation treats the marker as "slow, not broken".
func TestBudgetMarkerStepsDistinguishTimeoutFromFailure(t *testing.T) {
	t.Parallel()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, ".github/workflows/*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var wf struct {
			Jobs map[string]struct {
				Steps []struct{ Name, Run string }
			}
		}
		if err := yaml.Unmarshal(raw, &wf); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for job, j := range wf.Jobs {
			for _, s := range j.Steps {
				if !strings.Contains(s.Run, "CI-BUDGET-EXCEEDED") || !strings.Contains(s.Run, "timeout ") {
					continue
				}
				checked++
				// main-ci's suites record test failures in a marker file instead of reading the exit code.
				if !outerTimeoutCheck.MatchString(s.Run) && !strings.Contains(s.Run, "tests-failed") {
					t.Errorf("%s job %q step %q reports CI-BUDGET-EXCEEDED for any failure; check for exit code 124",
						filepath.Base(file), job, s.Name)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no budget-marker steps; the scan is broken")
	}
}
