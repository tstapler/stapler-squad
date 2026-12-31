package session

// Story 1.5.8: an open transition_denied row parks the automatic actions behind
// it (spawn points and detectors) instead of churning sessions, and the sweep
// releases it once the engine allows the transition again.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// --- fixtures ----------------------------------------------------------------

// denLiftGates removes every operator gate, as an approval or a config edit would.
func denLiftGates(t *testing.T, h *gateHarness) {
	t.Helper()
	ctx := context.Background()
	_, err := h.repo.Client.TransitionGate.Delete().Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, h.cfg.InvalidateCache(ctx))
}

// --- predicate ---------------------------------------------------------------

func TestHasOpenTransitionDenied_should_MatchOnlyARowWhoseFromIsTheCurrentStatus(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	item := h.newItem(t, domain.BacklogStatusIdea)

	held, err := h.storage.HasOpenTransitionDenied(ctx, item.ID, domain.BacklogStatusIdea)
	require.NoError(t, err)
	assert.False(t, held, "no row")

	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatusIdea, domain.BacklogStatusReady, backlogdto.DeniedOperatorGate)
	held, err = h.storage.HasOpenTransitionDenied(ctx, item.ID, domain.BacklogStatusIdea)
	require.NoError(t, err)
	assert.True(t, held, "row from idea, item in idea")

	held, err = h.storage.HasOpenTransitionDenied(ctx, item.ID, domain.BacklogStatusReady)
	require.NoError(t, err)
	assert.False(t, held, "stale row: the item is no longer in the recorded from status")
}

func TestHasOpenTransitionDenied_should_IgnoreADefaultGuardDenial(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	item := h.newItem(t, domain.BacklogStatusReady)
	denOpenDenial(t, h, item.ID, domain.CallerAttachSessionToItem, domain.BacklogStatusReady, domain.BacklogStatusInProgress, backlogdto.DeniedDefaultGuard)

	held, err := h.storage.HasOpenTransitionDenied(context.Background(), item.ID, domain.BacklogStatusReady)

	require.NoError(t, err)
	assert.False(t, held, "a default_guard denial is the caller's own input and is retried as before")
}

func TestHasOpenTransitionDenied_should_IgnoreASnoozedRow(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	item := h.newItem(t, domain.BacklogStatusIdea)
	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatusIdea, domain.BacklogStatusReady, backlogdto.DeniedOperatorGate)
	_, err := h.storage.SnoozeStuckState(ctx, item.ID, domain.StuckReasonTransitionDenied, time.Now().Add(time.Hour))
	require.NoError(t, err)

	held, err := h.storage.HasOpenTransitionDenied(ctx, item.ID, domain.BacklogStatusIdea)

	require.NoError(t, err)
	assert.False(t, held, "an operator snooze releases the item")
}

// --- hold, release and re-drive ------------------------------------------------

func TestTransitionDenialHolds_should_HoldWhileDeniedAndResolveTheRowOnceLifted(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	denBlock(t, h, domain.BacklogStatusIdea, domain.BacklogStatusReady)
	item := h.newItem(t, domain.BacklogStatusIdea)
	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatusIdea, domain.BacklogStatusReady, backlogdto.DeniedOperatorGate)

	assert.True(t, h.storage.TransitionDenialHolds(ctx, item), "the gate is still unsatisfied")
	assert.Len(t, denOpenRows(t, h, item.ID, domain.StuckReasonTransitionDenied), 1)

	denLiftGates(t, h)
	assert.False(t, h.storage.TransitionDenialHolds(ctx, item), "the gate is satisfied: the action proceeds")
	assert.Empty(t, denOpenRows(t, h, item.ID, domain.StuckReasonTransitionDenied), "the lifted denial is resolved")
}

func TestTransitionDenialHolds_should_Release_When_TheClassIsNoLongerEnforced(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	denBlock(t, h, domain.BacklogStatusIdea, domain.BacklogStatusReady)
	item := h.newItem(t, domain.BacklogStatusIdea)
	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatusIdea, domain.BacklogStatusReady, backlogdto.DeniedOperatorGate)
	require.True(t, h.storage.TransitionDenialHolds(ctx, item))

	h.sel.Modes = allClasses(workflowengine.ModeShadow)

	assert.False(t, h.storage.TransitionDenialHolds(ctx, item), "rolling the flag back to Shadow frees the item")
}

func TestRedriveTransitionDenials_should_MoveTheItemThroughTheGate_When_TheGateIsSatisfied(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	denBlock(t, h, domain.BacklogStatusIdea, domain.BacklogStatusReady)
	item := h.newItem(t, domain.BacklogStatusIdea)
	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatusIdea, domain.BacklogStatusReady, backlogdto.DeniedOperatorGate)

	for range 3 {
		assert.Zero(t, h.storage.RedriveTransitionDenials(ctx), "a persisting denial resolves nothing")
	}
	assert.Equal(t, "idea", h.status(t, item.ID))
	assert.Len(t, denOpenRows(t, h, item.ID, domain.StuckReasonTransitionDenied), 1, "one row however many ticks")
	assert.Empty(t, h.rep.snapshot(), "the sweep reports nothing new while the reason is unchanged")

	denLiftGates(t, h)
	assert.Equal(t, 1, h.storage.RedriveTransitionDenials(ctx))

	assert.Equal(t, "ready", h.status(t, item.ID), "the pure-status caller is re-driven through the gate")
	assert.Empty(t, denOpenRows(t, h, item.ID, domain.StuckReasonTransitionDenied))
}

func TestRedriveTransitionDenials_should_OnlyResolveTheRow_When_TheCallerIsNotAPureStatusWrite(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	denBlock(t, h, domain.BacklogStatusQueued, domain.BacklogStatusInProgress)
	item := h.newItem(t, domain.BacklogStatusQueued)
	denOpenDenial(t, h, item.ID, domain.CallerClaimAndSpawn, domain.BacklogStatusQueued, domain.BacklogStatusInProgress, backlogdto.DeniedOperatorGate)

	denLiftGates(t, h)
	assert.Equal(t, 1, h.storage.RedriveTransitionDenials(ctx))

	assert.Equal(t, "queued", h.status(t, item.ID), "the claim spawns a session; only its own spawn point may write in_progress")
	assert.Empty(t, denOpenRows(t, h, item.ID, domain.StuckReasonTransitionDenied))
}

func TestRedriveTransitionDenials_should_ReReportWithTheNewReason_When_TheTargetStageWasDeleted(t *testing.T) {
	t.Parallel()
	h := newGateHarness(t, workflowengine.ModeEnforce)
	ctx := context.Background()
	rigs := denialRigs()
	item, to := rigs[len(rigs)-1].setup(t, h) // the target-stage-removed rig
	denOpenDenial(t, h, item.ID, domain.CallerAutonomousComplete, domain.BacklogStatus("gone-from"), to, backlogdto.DeniedOperatorGate)

	assert.Zero(t, h.storage.RedriveTransitionDenials(ctx))

	calls := h.rep.snapshot()
	require.Len(t, calls, 1, "the changed reason is reported, not dropped")
	assert.Equal(t, backlogdto.DeniedTargetStageRemoved, calls[0].reason)
	assert.Equal(t, to, calls[0].to)
}

// --- detector-local guards (kind D) -----------------------------------------------

// --- completeness -----------------------------------------------------------------
