package instance

// Instance's side of session/writelease: the Holder port its lease slot calls
// back on, the delegators every writer uses, and the pane-ownership inputs.

import (
	"context"
	"fmt"
	"github.com/tstapler/stapler-squad/session/writelease"
	"time"
)

var (
	_ writelease.Holder            = (*Instance)(nil)
	_ writelease.LeaseOwner        = (*Instance)(nil)
	_ writelease.PaneSubmitter     = (*Instance)(nil)
	_ writelease.PaneOwnerVerifier = (*Instance)(nil)
	_ writelease.PaneCapturer      = (*Instance)(nil)
	_ writelease.DialogGate        = (*Instance)(nil)
)

// LeaseSeedUUID implements writelease.Holder. It reads the field, not the
// snapshot, which a constructor-less Instance may not have published.
func (i *Instance) LeaseSeedUUID() string { return i.UUID }

// LeaseSessionTitle implements writelease.Holder.
func (i *Instance) LeaseSessionTitle() string { return i.Snapshot().Title }

// LeaseOwnerUUID is the immutable identity a lease is bound to (the instance
// UUID, or a generated one for an instance that has none).
func (i *Instance) LeaseOwnerUUID() string { return i.writeLease.Owner(i) }

// SetLeaseFlag injects the flag this instance consults (nil restores the default).
func (i *Instance) SetLeaseFlag(f *writelease.LeaseFlag) { i.writeLease.SetFlag(i, f) }

// TryTerminalWriteLease acquires this instance's write lease without waiting;
// see writelease.Slot.Try.
func (i *Instance) TryTerminalWriteLease(writer string) (*writelease.HeldLease, bool) {
	return i.writeLease.Try(i, writer)
}

// AcquireTerminalWriteLease waits up to maxWait for this instance's write
// lease; see writelease.Slot.Acquire.
func (i *Instance) AcquireTerminalWriteLease(ctx context.Context, writer string, maxWait time.Duration) (*writelease.HeldLease, error) {
	return i.writeLease.Acquire(ctx, i, writer, maxWait)
}

// VerifyPaneOwner re-checks, right before a write, that the tmux pane under
// this instance's name is still stamped with this instance's UUID
// (ce71ad1a). A no-op for non-tmux backends.
func (i *Instance) VerifyPaneOwner(ctx context.Context) error {
	if i.Terminal().GetTmuxSession() == nil {
		return nil
	}
	return VerifyPaneOwnershipBeforeWrite(ctx, i)
}

// VerifyPaneOwnershipBeforeWrite refuses a write unless inst's tmux pane still
// reports inst's UUID; see writelease.VerifyPaneOwnership. A no-op for non-tmux
// backends, which have no tmux pane to query and write through their own manager.
func VerifyPaneOwnershipBeforeWrite(ctx context.Context, inst *Instance) error {
	if inst == nil {
		return fmt.Errorf("nudge target session not found")
	}
	if !inst.Terminal().CanFallBackToTmuxSendKeys() {
		return nil
	}
	expected := inst.Snapshot().UUID
	name := inst.GetTmuxSessionName()
	return writelease.VerifyPaneOwnership(ctx, writelease.PaneIdentity{SessionUUID: inst.UUID, PaneOwner: expected, TmuxName: name})
}
