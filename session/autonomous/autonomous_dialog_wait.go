package autonomous

import (
	"context"
	"errors"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	defaultDialogPoll        = 5 * time.Second
	defaultDialogReportAfter = 10 * time.Minute
)

// waitForDialogClear blocks while a dialog needs a person, without touching the pane, and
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
	for d.inst.CheckFreeformWrite() != nil {
		if !reported && time.Since(since) >= reportAfter {
			instance.MarkSessionNeedsAttention(d.inst, "autonomous run is waiting on a dialog or approval")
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

// submitWithheld presses Enter for a turn whose text is typed but not submitted. sent is
// false when a person dealt with the text first.
func (d *AutonomousDriver) submitWithheld(ctx context.Context, typed string) (sent bool, err error) {
	for {
		if !d.waitForDialogClear(ctx) {
			return false, ctx.Err()
		}
		lease, leaseErr := d.inst.AcquireTerminalWriteLease(ctx, writelease.LeaseWriterAutonomous, d.leaseWait())
		if leaseErr == nil {
			leaseErr = writelease.SubmitPendingEnter(ctx, d.inst, lease, typed)
		}
		switch {
		case leaseErr == nil:
			return true, nil
		case errors.Is(leaseErr, writelease.ErrNothingPending):
			log.Info("AutonomousDriver: typed turn was handled before it was submitted", "session", d.inst.Title)
			return false, nil
		case !errors.Is(leaseErr, writelease.ErrLeaseBusy):
			return false, leaseErr
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(defaultDialogPoll):
		}
	}
}

func (d *AutonomousDriver) leaseWait() time.Duration {
	if d.turnLeaseWait > 0 {
		return d.turnLeaseWait
	}
	return writelease.AutonomousTurnLeaseWait
}
