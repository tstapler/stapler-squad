package driver

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// Each fixture is a session as its creation path builds it: a workflow run carries a
// WorkflowID (manual, scheduled and triggered fires alike), backlog sessions carry
// their role tag, one-shot sessions run claude -p.
func TestHandleApprovalDialogTick_should_AnswerADirectoryDialog_When_TheSessionRunsUnattended(t *testing.T) {
	t.Parallel()
	dialog := readScreen("/work/repo/docs/a.png", readOption)
	for name, tc := range map[string]struct {
		autonomousMode bool
		workflowID     string
		tags           []string
		oneShot        bool
		wantSends      int
	}{
		"ordinary interactive session": {},
		"workflow run":                 {workflowID: "wf-1", wantSends: 1},
		"scheduled workflow run":       {workflowID: "wf-2", tags: []string{"scheduled"}, wantSends: 1},
		"backlog work session":         {tags: []string{tagging.TagBacklogWork}, wantSends: 1},
		"backlog revision session":     {tags: []string{tagging.TagBacklogRevision}, wantSends: 1},
		"backlog review session":       {tags: []string{tagging.TagBacklogReview}, wantSends: 1},
		"triage session":               {tags: []string{"backlog:triage"}, wantSends: 1},
		"diagnose session":             {tags: []string{"backlog:diagnose"}, wantSends: 1},
		"one-shot session":             {oneShot: true, wantSends: 1},
		"autonomous mode on":           {autonomousMode: true, wantSends: 1},
		"unrelated tag only":           {tags: []string{"frontend"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewScrollGateInstanceForTest(t, "pi", false, detection.StatusNeedsApproval)
			inst.Tags, inst.OneShot, inst.WorkflowID = tc.tags, tc.oneShot, tc.workflowID
			inst.SetAutonomousMode(tc.autonomousMode, "") // republishes the snapshot
			sends := 0
			var latch dialogAnswerState

			handleApprovalDialogTick(inst, true, dialog, "/work/repo", &latch, func() error { sends++; return nil })

			if sends != tc.wantSends {
				t.Fatalf("answers sent = %d, want %d", sends, tc.wantSends)
			}
		})
	}
}

func TestHandleApprovalDialogTick_should_StillRefuseAnotherPath_When_TheSessionRunsUnattended(t *testing.T) {
	t.Parallel()
	inst := instance.NewScrollGateInstanceForTest(t, "pi", false, detection.StatusNeedsApproval)
	inst.WorkflowID = "wf-1"
	inst.SetAutonomousMode(false, "")
	sends := 0
	var latch dialogAnswerState

	handleApprovalDialogTick(inst, true, readScreen("/etc/passwd", readOption), "/work/repo", &latch, func() error { sends++; return nil })

	if sends != 0 {
		t.Fatalf("answers sent = %d, want 0 for a path outside the session", sends)
	}
}
