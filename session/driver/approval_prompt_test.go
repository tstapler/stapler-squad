package driver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestShouldApprovePrompt_should_ConfineTheDialogsOwnPath_When_DecidingToAnswer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(repo, "sub"), outside, filepath.Join(root, "repo-secrets")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(repo, "escape")); err != nil {
		t.Fatal(err)
	}
	allow := func(path string) string { return "Read file\n  Allow reading from " + path + "?\n❯ 1. Yes\n  2. No" }

	for name, tc := range map[string]struct {
		output      string
		allowedPath string
		want        bool
	}{
		"inside the repo":                 {allow(filepath.Join(repo, "sub")), repo, true},
		"the repo itself":                 {allow(repo), repo, true},
		"a path that does not exist yet":  {allow(filepath.Join(repo, "new", "file")), repo, true},
		"sibling sharing the prefix":      {allow(filepath.Join(root, "repo-secrets", "x")), repo, false},
		"dot-dot out of the repo":         {allow(filepath.Join(repo, "..", "outside", "x")), repo, false},
		"symlink out of the repo":         {allow(filepath.Join(repo, "escape", "x")), repo, false},
		"empty allowed path":              {allow(filepath.Join(repo, "sub")), "", false},
		"blank allowed path":              {allow(filepath.Join(repo, "sub")), "  ", false},
		"generic proceed prompt":          {"Bash command\n  rm -rf " + repo + "\nDo you want to proceed?\n❯ 1. Yes\n  2. No", repo, false},
		"repo path only in scrollback":    {"cd " + repo + "\nBash command\n  curl x\nDo you want to proceed?\n❯ 1. Yes\n  2. No", repo, false},
		"older dialog under a new prompt": {allow(filepath.Join(repo, "sub")) + "\nBash command\n  ls\nDo you want to proceed?\n❯ 1. Yes", repo, false},
		"old dialog scrolled far up":      {allow(filepath.Join(repo, "sub")) + "\n" + lines(30), repo, false},
		"one path in, one out":            {"Allow reading from " + filepath.Join(repo, "a") + " and " + filepath.Join(outside, "b") + "?", repo, false},
		"no path in the dialog":           {"Allow reading from the project?", repo, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := shouldApprovePrompt(tc.output, tc.allowedPath); got != tc.want {
				t.Fatalf("shouldApprovePrompt = %v, want %v", got, tc.want)
			}
		})
	}
}

func lines(n int) string {
	out := ""
	for range n {
		out += "output line\n"
	}
	return out
}

// An unattended session keeps answering after the window an ordinary session gets; the
// ordinary session does not.
func TestMayAnswerDialogs_should_StayOpenPastTheWindow_When_TheSessionRunsUnattended(t *testing.T) {
	t.Parallel()
	deadline := time.Now()
	later := deadline.Add(2 * time.Hour)
	for name, tc := range map[string]struct {
		autonomousMode bool
		workflowID     string
		tags           []string
		want           bool
	}{
		"ordinary interactive session": {},
		"autonomous mode":              {autonomousMode: true, want: true},
		"workflow run":                 {workflowID: "wf-1", want: true},
		"backlog work session":         {tags: []string{instance.TagBacklogWork}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewScrollGateInstanceForTest(t, "pi", false, detection.StatusNeedsApproval)
			inst.Tags, inst.WorkflowID = tc.tags, tc.workflowID
			inst.SetAutonomousMode(tc.autonomousMode, "")
			if got := mayAnswerDialogs(inst, deadline, later); got != tc.want {
				t.Fatalf("after the window: %v, want %v", got, tc.want)
			}
			if !mayAnswerDialogs(inst, deadline, deadline.Add(-time.Minute)) {
				t.Fatal("inside the window every session may be answered")
			}
		})
	}
}
