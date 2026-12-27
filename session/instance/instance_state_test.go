package instance

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestTransitionTo_should_AllowCreatingToFailed_When_PipelineFails verifies the
// FSM edge added for Epic 1.1 Story 1.1.2: an instance in Creating can
// transition to Failed when the async creation pipeline (Epic 2.2) fails.
func TestTransitionTo_should_AllowCreatingToFailed_When_PipelineFails(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:  "test-creating-to-failed",
		Status: domain.Creating,
	})

	err := inst.transitionTo(context.Background(), domain.Failed)

	require.NoError(t, err, "Creating -> Failed must be a legal transition")
	assert.Equal(t, domain.Failed, inst.Status)
}

// TestTransitionTo_should_RejectStoppedToFailed_When_StoppedIsTerminal verifies
// that Stopped stays terminal — no Stopped->Failed edge was added alongside the
// Creating<->Failed pair.
func TestTransitionTo_should_RejectStoppedToFailed_When_StoppedIsTerminal(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:  "test-stopped-to-failed",
		Status: domain.Stopped,
	})

	err := inst.transitionTo(context.Background(), domain.Failed)

	require.Error(t, err, "Stopped -> Failed must be rejected: Stopped stays terminal")
	assert.Equal(t, domain.ErrInvalidTransition{From: domain.Stopped, To: domain.Failed}, err)
	assert.Equal(t, domain.Stopped, inst.Status, "status must not change on a rejected transition")
}

// TestTransitionTo_should_AllowFailedToCreating_When_RetryRequested verifies the
// retry path: a Failed instance can transition back to Creating (Epic 1.2's
// TryStartRetry builds on this FSM edge).
func TestTransitionTo_should_AllowFailedToCreating_When_RetryRequested(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:  "test-failed-to-creating",
		Status: domain.Failed,
	})

	err := inst.transitionTo(context.Background(), domain.Creating)

	require.NoError(t, err, "Failed -> Creating must be a legal transition (retry path)")
	assert.Equal(t, domain.Creating, inst.Status)
}

// TestTransitionTo_should_RejectFailedToActive_When_MustGoThroughCreatingFirst
// verifies Failed has exactly one outgoing edge (to Creating) — a retry cannot
// skip straight back to Active.
func TestTransitionTo_should_RejectFailedToActive_When_MustGoThroughCreatingFirst(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title:  "test-failed-to-active",
		Status: domain.Failed,
	})

	err := inst.transitionTo(context.Background(), domain.Active)

	require.Error(t, err, "Failed -> Active must be rejected: retry must go through Creating first")
	assert.Equal(t, domain.ErrInvalidTransition{From: domain.Failed, To: domain.Active}, err)
}

// TestFailureReason_should_RoundTrip_When_SetByTheTerminalWrite verifies the
// failure reason (Task 1.1.2c) round-trips through FailureReason(). There is
// deliberately no setter: TryForceStatusIfEpoch is its only writer.
func TestFailureReason_should_RoundTrip_When_SetByTheTerminalWrite(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "test-failure-reason", Status: domain.Failed})

	assert.Empty(t, inst.FailureReason(), "failureReason must be empty before it is ever set")

	require.True(t, inst.TryForceStatusIfEpoch(0, domain.Failed, "worktree creation failed: disk full"))
	assert.Equal(t, "worktree creation failed: disk full", inst.FailureReason())
}

// TestStatusAndFailureReason_should_ReturnBothFieldsFromOneActorRoundTrip_When_Called
// verifies the accessor server/services.AwaitCreationTerminal relies on
// (async-session-creation Epic 2.3, Story 2.3.3) reads Status and
// FailureReason together rather than via two independent calls — pinned here
// by asserting both values come back correctly paired for a Failed instance,
// and empty/Creating for a fresh one.
func TestStatusAndFailureReason_should_ReturnBothFieldsFromOneActorRoundTrip_When_Called(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "test-status-and-failure-reason", Status: domain.Creating})

	status, reason := inst.StatusAndFailureReason()
	assert.Equal(t, domain.Creating, status)
	assert.Empty(t, reason)

	require.True(t, inst.TryForceStatusIfEpoch(0, domain.Failed, "StartupError"))

	status, reason = inst.StatusAndFailureReason()
	assert.Equal(t, domain.Failed, status)
	assert.Equal(t, "StartupError", reason)
}

// TestSetCreationProgress_should_UpdateTimestamp_When_Called verifies Task
// 1.1.4's acceptance criterion: every SetCreationProgress call bumps
// CreationProgressUpdatedAt to that call's time, in the same actor command as
// the progress-text write (not a second mailbox round-trip).
func TestSetCreationProgress_should_UpdateTimestamp_When_Called(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "test-creation-progress-timestamp", Status: domain.Creating})

	require.True(t, inst.CreationProgressUpdatedAt().IsZero(), "timestamp must be zero before the first call")

	before := time.Now()
	inst.SetCreationProgress("Cloning repository...")
	after := time.Now()

	got := inst.CreationProgressUpdatedAt()
	assert.False(t, got.Before(before), "timestamp must not be earlier than the call")
	assert.False(t, got.After(after), "timestamp must not be later than the call returned")
	assert.Equal(t, "Cloning repository...", inst.CreationProgress)

	// A second call bumps the timestamp again.
	firstTimestamp := got
	sessiontest.WaitForClockDelta(t, time.Millisecond)
	inst.SetCreationProgress("Starting tmux session...")
	assert.True(t, inst.CreationProgressUpdatedAt().After(firstTimestamp), "second call must advance the timestamp")
}

// TestIsHotRestoreRecoverable_MatchesRecoverFromStopped is the single test
// enforcing that IsHotRestoreRecoverable's status set never drifts out of
// sync with what RecoverFromStopped actually resets. Before IsHotRestoreRecoverable
// existed, that status list (Stopped/PermanentlyFailed/Failed) was duplicated
// inline at two independent call sites — server/dependencies.go's boot-time
// reconcile loop and retry_state.go's restartForRetry — and the boot-time copy
// silently omitted PermanentlyFailed/Failed. A session that reached one of
// those statuses before a server restart, with its tmux session still alive,
// was left permanently stuck: Start(false) rejects the PermanentlyFailed/Failed
// -> Active transition, and nothing else in the boot path recovered it, so
// every capture/resync against it failed indefinitely.
//
// Iterating every real Status constant and asserting IsHotRestoreRecoverable
// agrees with RecoverFromStopped's actual before/after effect means any future
// edit to either one that isn't mirrored in the other fails this test —
// closing the class rather than just the one instance of it.
func TestIsHotRestoreRecoverable_MatchesRecoverFromStopped(t *testing.T) {
	t.Parallel()
	every := []domain.Status{domain.Creating, domain.Active, domain.Paused, domain.Stopped, domain.Hibernated, domain.Restoring, domain.Crashed, domain.PermanentlyFailed, domain.Failed}

	for _, status := range every {
		status := status
		t.Run(status.String(), func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "test-hot-restore-recoverable", Status: status})

			predicted := inst.IsHotRestoreRecoverable()
			inst.RecoverFromStopped()
			after := inst.GetLifecycleStatus()

			if predicted {
				assert.Equal(t, domain.Creating, after,
					"IsHotRestoreRecoverable(%s) = true but RecoverFromStopped() left status = %s, want it reset to Creating",
					status, after)
			} else {
				assert.Equal(t, status, after,
					"IsHotRestoreRecoverable(%s) = false but RecoverFromStopped() changed status to %s — it should have been a no-op",
					status, after)
			}
		})
	}
}

// TestInstance_IsArchived_should_ReadPublishedSnapshot_When_ArchivedAtSet pins
// that IsArchived() goes through the published snapshot rather than the raw
// i.ArchivedAt field (.claude/rules/instance-lock-free-reads.md). Every
// auto-lifecycle guard added for ADR-001 (health checker, poller, session
// driver, stale-resume recovery) reads this one predicate from a non-actor
// goroutine, so a raw-field read here would race the actor setters.
func TestInstance_IsArchived_should_ReadPublishedSnapshot_When_ArchivedAtSet(t *testing.T) {
	t.Parallel()
	now := time.Now()

	tests := []struct {
		name       string
		status     domain.Status
		archivedAt *time.Time
		want       bool
	}{
		{name: "stopped_not_archived", status: domain.Stopped, archivedAt: nil, want: false},
		{name: "stopped_archived", status: domain.Stopped, archivedAt: &now, want: true},
		{name: "permanently_failed_archived", status: domain.PermanentlyFailed, archivedAt: &now, want: true},
		{name: "active_archived", status: domain.Active, archivedAt: &now, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// ArchivedAt must be set before anything calls Snapshot(): the first
			// call caches its lazily-built value (see Snapshot's doc comment).
			inst := NewWithData(fields.Data{Title: "archived-predicate-" + tt.name, Status: tt.status, ArchivedAt: tt.archivedAt})
			assert.Equal(t, tt.want, inst.IsArchived())
		})
	}
}

// TestInstance_IsArchived_should_SeeTheWrite_When_SetViaActorSetter guards the
// other half of the predicate: an archive written through the actor setter
// republishes the snapshot, so IsArchived() flips. A raw `inst.ArchivedAt =`
// write (the defect fixed in server/services/workflowrpc/workflow_service.go) leaves this
// false for the rest of the process lifetime.
func TestInstance_IsArchived_should_SeeTheWrite_When_SetViaActorSetter(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "archived-via-actor-setter", Status: domain.Stopped})
	require.False(t, inst.IsArchived(), "precondition: not archived")

	require.True(t, inst.SetArchivedAtIfNil(time.Now()), "first archive should apply (CAS)")
	assert.True(t, inst.IsArchived(), "IsArchived() must see an actor-routed archive")

	assert.False(t, inst.SetArchivedAtIfNil(time.Now()), "second archive is a no-op (CAS)")
}

// TestGetDetectedStatusInfo_should_ReturnUnknownAndFalse_When_NoStatusManagerSet
// covers the mgr == nil early return -- no other scroll_gate_test.go instance
// hits it, since the scroll test helpers always call SetStatusManager.
func TestGetDetectedStatusInfo_should_ReturnUnknownAndFalse_When_NoStatusManagerSet(t *testing.T) {
	t.Parallel()
	inst := &Instance{}

	status, controllerActive := inst.GetDetectedStatusInfo()

	assert.Equal(t, detection.StatusUnknown, status)
	assert.False(t, controllerActive)
}

func TestTransitionTo_Touch_Should_AdvanceLastMeaningfulChangeBeforeSnapshot_When_StatusChanges(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "touch-transition", Status: domain.Creating})
	before := inst.Snapshot().LastMeaningfulChangeAt

	inst.mu().Lock()
	err := inst.transitionTo(context.Background(), domain.Failed)
	inst.mu().Unlock()

	require.NoError(t, err)
	got := inst.Snapshot().LastMeaningfulChangeAt
	assert.True(t, got.After(before), "published snapshot must carry the advanced value")
	assert.Equal(t, inst.UpdatedAt, got)
}

func TestUpdateTimestamps_Should_NotAdvanceLastMeaningfulChange_When_RenameOrPin(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "touch-rename", Status: domain.Active})
	before := inst.Snapshot().LastMeaningfulChangeAt

	require.NoError(t, inst.SetPinned(true))
	inst.SetTitleDirect("touch-renamed")

	assert.Equal(t, before, inst.Snapshot().LastMeaningfulChangeAt)
}

func TestRecordTurnEnd_Should_AdvanceLastMeaningfulChange_When_TurnEnded(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "touch-turn", Status: domain.Active})
	before := inst.Snapshot().LastMeaningfulChangeAt

	inst.RecordTurnEnd("done", domain.TurnEndSourceHook)

	snap := inst.Snapshot()
	assert.True(t, snap.LastMeaningfulChangeAt.After(before))
	assert.Equal(t, snap.TurnEnded.At, snap.LastMeaningfulChangeAt)
}

// A background warm holds off automatic hibernation but is not operator activity: releasing the hold
// must leave the idle clock alone, where closing a real terminal view restarts it.
func TestAcquireHibernationHold_should_BlockHibernation_And_NotResetTheIdleClock(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "hold-idle", CreatedAt: time.Now().Add(-2 * time.Hour)})
	require.GreaterOrEqual(t, inst.HibernationIdleDuration(), time.Hour)

	release, err := inst.AcquireHibernationHold()
	require.NoError(t, err)
	assert.True(t, inst.HasTerminalViewers(), "the sweeper skips a held session")
	require.NoError(t, inst.HibernateAutomatically(context.Background(), "idle"), "a held session is left alone")
	assert.False(t, inst.IsHibernated())
	release()
	release() // idempotent
	assert.False(t, inst.HasTerminalViewers())
	assert.GreaterOrEqual(t, inst.HibernationIdleDuration(), time.Hour, "a warm is not activity")

	view, err := inst.AcquireTerminalView()
	require.NoError(t, err)
	view()
	assert.Less(t, inst.HibernationIdleDuration(), time.Minute, "a real view restarts the idle clock")
}

func TestAcquireHibernationHold_should_Refuse_When_TheSessionIsBeingHibernated(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "hold-refused"})
	inst.terminalViewers.Store(-1)

	_, err := inst.AcquireHibernationHold()

	require.Error(t, err)
}
