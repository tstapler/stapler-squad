package autonomous

import (
	"context"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	defaultDialogPoll        = 5 * time.Second
	defaultDialogReportAfter = 10 * time.Minute
)

// planReviewOpen reports an open, idle plan pane. Its input box looks free, so the write gate
// would let automated text through and answer the review for the user.
func (d *AutonomousDriver) planReviewOpen() bool {
	if dead, _, _ := d.inst.Terminal().PaneExitInfoIgnoringStatus(); dead {
		return false
	}
	capture, err := d.inst.CapturePaneContent()
	return err == nil && detection.DetectPlanPane(strings.Split(capture, "\n")) == detection.PlanPaneWaiting
}

// waitForDialogClear blocks while a dialog or plan review needs a person, without touching the pane, and
// marks the session needs-attention once the wait gets long. It returns false when ctx ends.
func (d *AutonomousDriver) waitForDialogClear(ctx context.Context) bool {
	poll, reportAfter := d.dialogPoll, d.dialogReportAfter
	if poll <= 0 {
		poll = defaultDialogPoll
	}
	if reportAfter <= 0 {
		reportAfter = defaultDialogReportAfter
	}
	since, reported := time.Now(), false
	for d.inst.WaitingOnPerson() || d.planReviewOpen() {
		if !reported && time.Since(since) >= reportAfter {
			instance.MarkSessionNeedsAttention(d.inst, "autonomous run is waiting on a dialog, approval or plan review")
			reported = true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(poll):
		}
	}
	return ctx.Err() == nil
}

func (d *AutonomousDriver) leaseWait() time.Duration {
	if d.turnLeaseWait > 0 {
		return d.turnLeaseWait
	}
	return writelease.AutonomousTurnLeaseWait
}
