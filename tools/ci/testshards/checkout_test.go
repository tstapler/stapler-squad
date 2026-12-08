package main

import (
	"cmp"
	"fmt"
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

const againstVar = "PROTO_BREAKING_AGAINST"

var (
	sameSpelling = strings.NewReplacer(
		"${{ runner.temp }}", "$RUNNER_TEMP", "${RUNNER_TEMP}", "$RUNNER_TEMP",
		"${{ github.workspace }}", ".", "${GITHUB_WORKSPACE}", ".", "$GITHUB_WORKSPACE", ".",
	)
	unquote          = strings.NewReplacer(`"`, "", `'`, "")
	shellComment     = regexp.MustCompile(`(?m)(^|\s)#.*$`)
	commandSeparator = regexp.MustCompile(`[;&|()\n]+`)
)

// shellCommands splits a run script into word lists. It is not a shell parser: quotes are dropped,
// so prose such as `echo "make ready"` reads as a command.
func shellCommands(script string) [][]string {
	script = shellComment.ReplaceAllString(strings.ReplaceAll(script, "\\\n", " "), "")
	var out [][]string
	for _, command := range commandSeparator.Split(sameSpelling.Replace(script), -1) {
		out = append(out, strings.Fields(unquote.Replace(command)))
	}
	return out
}

// argsAfter returns the words that follow program, if the command runs it.
func argsAfter(words []string, program string) ([]string, bool) {
	i := slices.Index(words, program)
	if i < 0 {
		return nil, false
	}
	return words[i+1:], true
}

func hasWordPrefix(words []string, prefix string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, prefix) })
}

// lastAssignment returns the value of the last PROTO_BREAKING_AGAINST=value word, or fallback.
func lastAssignment(words []string, fallback string) string {
	for _, word := range words {
		if value, set := strings.CutPrefix(word, againstVar+"="); set {
			fallback = value
		}
	}
	return fallback
}

// remoteCloneDir returns where an unfiltered `git clone` of a remote URL puts the repository.
func remoteCloneDir(words []string) (string, bool) {
	args, ok := argsAfter(words, "git")
	usable := hasWordPrefix(args, "https://") && !hasWordPrefix(args, "--filter")
	if !ok || !usable || !slices.Contains(args, "clone") {
		return "", false
	}
	if redirect := slices.IndexFunc(args, func(w string) bool { return strings.Contains(w, ">") }); redirect >= 0 {
		args = args[:redirect]
	}
	return args[len(args)-1], true
}

// makeProtoBreaking returns the ref a make command compares against, if it runs proto-breaking.
func makeProtoBreaking(words []string, env string) (string, bool) {
	args, ok := argsAfter(words, "make")
	runs := slices.Contains(args, "ready") || slices.Contains(args, "proto-breaking")
	if !ok || !runs {
		return "", false
	}
	return lastAssignment(words, env), true
}

func bufBreakingAgainst(words []string) (string, bool) {
	args, ok := argsAfter(words, "buf")
	if !ok || !slices.Contains(args, "breaking") {
		return "", false
	}
	for i, arg := range args {
		if value, set := strings.CutPrefix(arg, "--against="); set {
			return value, true
		}
		if arg == "--against" && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// againstProblem accepts a remote URL, or the .git of a directory an earlier command cloned. buf
// clones its --against ref with plain git, which cannot lazy-fetch from a blobless checkout.
func againstProblem(against string, cloned map[string]bool) string {
	if strings.HasPrefix(against, "https://") {
		return ""
	}
	path, _, _ := strings.Cut(against, "#")
	if dir, ok := strings.CutSuffix(path, "/.git"); ok && cloned[dir] {
		return ""
	}
	return fmt.Sprintf("buf compares against %q, which no earlier command in the job cloned from a remote", against)
}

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

// protoBreakingProblems lists the commands of a blobless job that would have buf compare against
// anything but a separate clone.
func (j checkoutJob) protoBreakingProblems() []string {
	var out []string
	cloned := map[string]bool{}
	for _, s := range j.Steps {
		env := sameSpelling.Replace(cmp.Or(s.Env[againstVar], j.Env[againstVar]))
		for _, words := range shellCommands(s.Run) {
			if dir, ok := remoteCloneDir(words); ok {
				cloned[dir] = true
			}
			if exported, ok := argsAfter(words, "export"); ok {
				env = lastAssignment(exported, env)
			}
			against, runs := makeProtoBreaking(words, env)
			if !runs {
				against, runs = bufBreakingAgainst(words)
			}
			if problem := againstProblem(against, cloned); runs && problem != "" {
				out = append(out, problem)
			}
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

func TestProtoBreakingProblems_should_FlagTheCommand_When_BufWouldNotReadASeparateClone(t *testing.T) {
	t.Parallel()
	const clone = `git clone --depth=1 "https://x:${T}@github.com/o/r.git" "$RUNNER_TEMP/p"`
	separate := map[string]string{againstVar: "${{ runner.temp }}/p/.git#subdir=proto"}
	own := map[string]string{againstVar: ".git#branch=origin/main,subdir=proto"}
	for _, tc := range []struct {
		name    string
		env     map[string]string
		scripts []string
		flagged bool
	}{
		{"make ready", nil, []string{"make ready"}, true},
		{"goal after another goal", nil, []string{"make build ready"}, true},
		{"flag with a separate value", nil, []string{"make -j 4 ready"}, true},
		{"variable before the goal", nil, []string{"make FOO=1 proto-breaking"}, true},
		{"continued line", nil, []string{"make \\\n  ready"}, true},
		{"double-quoted own checkout", nil, []string{`buf breaking proto --against ".git#branch=origin/main"`}, true},
		{"equals form own checkout", nil, []string{`buf breaking proto --against=./.git#subdir=proto`}, true},
		{"override points at own checkout", own, []string{clone, "make ready"}, true},
		{"override without the clone", separate, []string{"make --trace ready > log 2>&1"}, true},
		{"clone after make", separate, []string{"make ready", clone}, true},
		{"clone of the local checkout", separate, []string{`git clone .git "$RUNNER_TEMP/p"`, "make ready"}, true},
		{"command-line variable wins", separate, []string{clone, "make PROTO_BREAKING_AGAINST=.git#x ready"}, true},
		{"inline assignment wins", separate, []string{clone, "PROTO_BREAKING_AGAINST=.git#x make ready"}, true},
		{"exported assignment wins", separate, []string{clone, "export PROTO_BREAKING_AGAINST=.git#x\nmake ready"}, true},
		{"blobless separate clone", separate, []string{strings.Replace(clone, "--depth=1", "--filter=blob:none", 1), "make ready"}, true},
		{"override with the clone", separate, []string{clone, "make --trace ready > log 2>&1"}, false},
		{"clone and buf in one step", nil, []string{"git clone https://h/r.git /tmp/p\nbuf breaking proto --against '/tmp/p/.git#subdir=proto'"}, false},
		{"other goals and comments", nil, []string{"make build\necho ready  # make ready"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			job := checkoutJob{Env: tc.env}
			for _, script := range tc.scripts {
				job.Steps = append(job.Steps, checkoutStep{Run: script})
			}
			if got := job.protoBreakingProblems(); (len(got) > 0) != tc.flagged {
				t.Errorf("problems = %q, want flagged = %v", got, tc.flagged)
			}
		})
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

func TestWorkflows_should_GiveBufASeparateClone_When_TheCheckoutIsBlobless(t *testing.T) {
	t.Parallel()
	for file, wf := range readWorkflows(t) {
		for name, job := range wf.Jobs {
			if !slices.Contains(job.fullHistoryFilters(), "blob:none") {
				continue
			}
			for _, problem := range job.protoBreakingProblems() {
				t.Errorf("%s job %q: %s", file, name, problem)
			}
		}
	}
}
