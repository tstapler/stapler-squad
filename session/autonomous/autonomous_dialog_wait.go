package autonomous

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	defaultDialogPoll        = 5 * time.Second
	defaultDialogReportAfter = 10 * time.Minute
)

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
	for d.inst.WaitingOnPerson() {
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
