package main

import (
	"os"
	"path/filepath"
	"regexp"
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

// buf clones its --against ref with plain git, which cannot lazy-fetch from a blobless checkout.
var makeRunsProtoBreaking = regexp.MustCompile(`\bmake( +-\S+)* +(ready|proto-breaking)(\s|$)`)

const againstOwnCheckout = "--against '.git#"

type checkoutStep struct {
	Uses string
	Run  string
	With map[string]string
	Env  map[string]string
}

type checkoutJob struct {
	Env   map[string]string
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

// fullHistoryFilter returns the `filter` input of the job's full-history checkout, if it has one.
func (j checkoutJob) fullHistoryFilter() (string, bool) {
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["fetch-depth"] == "0" {
			return s.With["filter"], true
		}
	}
	return "", false
}

// protoBreakingProblems lists the steps of a blobless job that would have buf clone that checkout.
func (j checkoutJob) protoBreakingProblems() []string {
	var out []string
	for _, s := range j.Steps {
		overridden := s.Env["PROTO_BREAKING_AGAINST"] != "" || j.Env["PROTO_BREAKING_AGAINST"] != ""
		if makeRunsProtoBreaking.MatchString(s.Run) && !overridden {
			out = append(out, "runs make proto-breaking without PROTO_BREAKING_AGAINST pointing at a separate clone")
		}
		if strings.Contains(s.Run, againstOwnCheckout) {
			out = append(out, "runs buf against its own .git")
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
			filter, ok := job.fullHistoryFilter()
			if !ok {
				continue
			}
			checked++
			if filter != "blob:none" {
				t.Errorf("%s job %q: checkout with fetch-depth: 0 needs `filter: blob:none`", file, name)
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no full-history checkout; the guard is not reading the workflows")
	}
}

func TestWorkflows_should_GiveBufASeparateClone_When_TheCheckoutIsBlobless(t *testing.T) {
	t.Parallel()
	for file, wf := range readWorkflows(t) {
		for name, job := range wf.Jobs {
			if filter, _ := job.fullHistoryFilter(); filter != "blob:none" {
				continue
			}
			for _, problem := range job.protoBreakingProblems() {
				t.Errorf("%s job %q: %s", file, name, problem)
			}
		}
	}
}
