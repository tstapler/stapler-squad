package driver

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tagging"
)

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
		"backlog work session":         {tags: []string{tagging.TagBacklogWork}, want: true},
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
