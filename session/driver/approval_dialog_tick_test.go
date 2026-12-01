package driver

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestHandleApprovalDialogTick_should_AnswerOnly_When_AutonomousModeIsOn(t *testing.T) {
	t.Parallel()
	const dialog = "Bash command\nDo you want to proceed?\n❯ 1. Yes\n  2. No"
	for name, tc := range map[string]struct {
		autonomousMode bool
		tags           []string
		oneShot        bool
		wantSends      int
	}{
		"interactive session":          {},
		"backlog work session":         {tags: []string{instance.TagBacklogWork}},
		"backlog revision session":     {tags: []string{instance.TagBacklogRevision}},
		"one-shot session":             {oneShot: true},
		"autonomous mode on":           {autonomousMode: true, wantSends: 1},
		"autonomous one-shot, mode on": {autonomousMode: true, oneShot: true, wantSends: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewScrollGateInstanceForTest(t, "pi", false, detection.StatusNeedsApproval)
			inst.Tags, inst.OneShot = tc.tags, tc.oneShot
			if tc.autonomousMode {
				inst.SetAutonomousMode(true, "")
			}
			sends := 0
			var latch dialogAnswerState

			handleApprovalDialogTick(inst, true, dialog, "", &latch, func() error { sends++; return nil })

			if sends != tc.wantSends {
				t.Fatalf("answers sent = %d, want %d", sends, tc.wantSends)
			}
		})
	}
}
