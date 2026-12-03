package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

// Changing how a release checks out is an owner decision, so these keep full clones.
var fullCloneAllowed = map[string]bool{"release.yml": true, "release-please.yml": true}

type checkoutWorkflow struct {
	Jobs map[string]struct {
		Steps []struct {
			Uses string
			With map[string]string
		}
	}
}

func readWorkflow(t *testing.T, file string) checkoutWorkflow {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var wf checkoutWorkflow
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return wf
}

// fullHistoryFilters returns the `filter` input of every full-history checkout, keyed by job.
func fullHistoryFilters(wf checkoutWorkflow) map[string]string {
	out := map[string]string{}
	for name, job := range wf.Jobs {
		for _, s := range job.Steps {
			if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["fetch-depth"] == "0" {
				out[name] = s.With["filter"]
			}
		}
	}
	return out
}

// Historical blobs are about 16 GB: a full-history clone without a blob filter has taken up to
// 77 minutes on hosted runners and used up whole job timeouts. Commits and trees are about 35 MB.
func TestWorkflows_should_FilterBlobs_When_CheckingOutFullHistory(t *testing.T) {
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
		if fullCloneAllowed[filepath.Base(file)] {
			continue
		}
		for job, filter := range fullHistoryFilters(readWorkflow(t, file)) {
			checked++
			if filter != "blob:none" {
				t.Errorf("%s job %q: checkout with fetch-depth: 0 needs `filter: blob:none`", filepath.Base(file), job)
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no full-history checkout; the guard is not reading the workflows")
	}
}
