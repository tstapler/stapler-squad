package backlogsvc

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// ---------------------------------------------------------------------------
// Epic 2.1: reasonSignature type and builder
// ---------------------------------------------------------------------------

func openStuckReasons(t *testing.T, svc *BacklogService) map[domain.StuckReason]bool {
	t.Helper()
	open, err := svc.storage.FindOpenStuckStates(context.Background())
	require.NoError(t, err)
	reasons := make(map[domain.StuckReason]bool, len(open))
	for _, row := range open {
		reasons[row.Reason] = true
	}
	return reasons
}

// requireNotificationEvent drains ch for a single notification event within
// a bounded timeout, failing the test loudly if none arrives — same pattern
// as TestNotifyReworkCapHit_should_stillPublishNotification_When_MarkStuckReturnsError.
func requireNotificationEvent(t *testing.T, ch <-chan *events.Event) *events.Event {
	t.Helper()
	select {
	case ev := <-ch:
		require.Equal(t, events.EventNotification, ev.Type)
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("expected a notification event")
		return &events.Event{}
	}
}

func pinnedBaselineSteer(t *testing.T, svc *BacklogService, itemID, fixContext string) {
	t.Helper()
	svc.SteerActiveSessionForPRFix(context.Background(), itemID, "pinned item", domain.BacklogStatusPRPending,
		&backlogdto.ItemSessionSummary{SessionUUID: activeSessionUUIDPrimary, Role: instance.SessionRoleWork}, fixContext)
}

func TestSteerActiveSessionForPRFix_should_DeliverWhenReady_When_PinnedBaseline(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

	calls := steerer.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, activeSessionUUIDPrimary, calls[0].uuid)
	assert.Contains(t, calls[0].message, "## Failing CI checks")
	assert.Empty(t, openStuckReasons(t, svc))
}

func TestSteerActiveSessionForPRFix_should_DedupByItem_When_SameSignatureTwice_PinnedBaseline(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)
	pinnedBaselineSteer(t, svc, itemID, "## Failing CI checks\n- a different check name\n")

	assert.Len(t, steerer.calls(), 1, "same reason signature within the cooldown must be delivered once")
}

func TestSteerActiveSessionForPRFix_should_MarkSteerFailedNotRespawnBlocked_When_GenuineDeliveryError_PinnedBaseline(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
	steerer.steerErr[activeSessionUUIDPrimary] = fmt.Errorf("SendKeys failed: pty closed")

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

	assert.Len(t, steerer.calls(), 1)
	reasons := openStuckReasons(t, svc)
	assert.True(t, reasons[domain.StuckReasonSteerFailed])
	assert.False(t, reasons[domain.StuckReasonRespawnBlockedActive])
}

func TestSteerActiveSessionForPRFix_should_NotWriteAndDegradeToRespawnBlocked_When_SessionNotReady_PinnedBaseline(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
	steerer.notReady = map[string]bool{activeSessionUUIDPrimary: true}

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

	assert.Empty(t, steerer.calls())
	reasons := openStuckReasons(t, svc)
	assert.True(t, reasons[domain.StuckReasonRespawnBlockedActive])
	assert.False(t, reasons[domain.StuckReasonSteerFailed])
}

// guardBackedSteerer is a mockSessionSteerer whose SteerSessionGuarded runs a
// real sessionNudgeGuard, standing in for SessionService's shared guard.
type guardBackedSteerer struct {
	*mockSessionSteerer
	guard *access.SessionNudgeGuard
}

func (g *guardBackedSteerer) SteerSessionGuarded(ctx context.Context, uuid, sig, message string) (access.SteerOutcome, error) {
	release, outcome := g.guard.TryBegin(uuid, sig)
	switch outcome {
	case access.GuardBusy:
		return access.SteerGuardBusy, nil
	case access.GuardDuplicate:
		return access.SteerDuplicate, nil
	case access.GuardCoolingDown:
		return access.SteerCoolingDown, nil
	}
	err := g.recordSteer(ctx, uuid, message)
	release(err == nil)
	if err != nil {
		return access.SteerFailed, err
	}
	return access.SteerDelivered, nil
}

func TestSteerActiveSessionForPRFix_should_ReturnWithoutDegradingOrMarkingFailed_When_GuardDuplicateFromJustDeliveredManualNudge(t *testing.T) {
	svc, steerer, bus := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	subCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := bus.Subscribe(subCtx)
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
	steerer.guardedOutcome = map[string]access.SteerOutcome{activeSessionUUIDPrimary: access.SteerDuplicate}

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

	assert.Empty(t, steerer.calls())
	assert.Empty(t, openStuckReasons(t, svc), "neither respawn_blocked_active nor steer_failed")
	assert.Empty(t, drainNotifications(ch))
}

func TestSteerActiveSessionForPRFix_should_NotCallDegradeAndKeepItemUnblocked_When_GuardBusyOrDuplicate(t *testing.T) {
	for name, outcome := range map[string]access.SteerOutcome{"busy": access.SteerGuardBusy, "duplicate": access.SteerDuplicate} {
		t.Run(name, func(t *testing.T) {
			svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
			itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
			steerer.guardedOutcome = map[string]access.SteerOutcome{activeSessionUUIDPrimary: outcome}

			pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

			assert.Empty(t, openStuckReasons(t, svc))
			requireItemStatus(t, svc.storage, itemID, string(domain.BacklogStatusPRPending))

			// Not recorded as delivered: the next tick, once the guard clears, delivers.
			steerer.guardedOutcome = nil
			pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)
			assert.Len(t, steerer.calls(), 1)
		})
	}
}

func TestSteerActiveSessionForPRFix_should_PassFullReasonSignatureToGuard_When_Called(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

	pinnedBaselineSteer(t, svc, itemID, "## Failing CI checks\n- lint\n\n## Reviewer comments\n- nit\n")

	require.Equal(t, []string{"|FAILING_CHECKS,UNRESOLVED_THREADS"}, steerer.guardedSigs, "item has no PR URL, so the PR part is empty")
}

func TestSteerActiveSessionForPRFix_should_ReturnWithoutDegradingOrMarkingFailed_When_ManualNudgeInFlight(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	guard := &access.SessionNudgeGuard{}
	svc.SetSessionSteerer(&guardBackedSteerer{mockSessionSteerer: steerer, guard: guard})
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)
	release, outcome := guard.TryBegin(activeSessionUUIDPrimary, "manual")
	require.Equal(t, access.GuardOK, outcome)

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)

	assert.Empty(t, steerer.calls())
	assert.Empty(t, openStuckReasons(t, svc))

	release(false)
	steerer.guardedSigs = nil
	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)
	assert.Len(t, steerer.calls(), 1, "retried on the next tick after the manual nudge finished")
}

func TestSteerActiveSessionForPRFix_should_DeliverBothSignatures_When_FailingChecksThenMergeConflictWithin30s(t *testing.T) {
	svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
	clk := &svctest.FakeGuardClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	svc.SetSessionSteerer(&guardBackedSteerer{mockSessionSteerer: steerer, guard: access.NewSessionNudgeGuardWithClock(clk.Now)})
	itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

	pinnedBaselineSteer(t, svc, itemID, ciOnlyFixContext)
	clk.Advance(30 * time.Second)
	// A newly seen conflict needs two confirming ticks before it is steered.
	pinnedBaselineSteer(t, svc, itemID, conflictOnlyFixContext)
	pinnedBaselineSteer(t, svc, itemID, conflictOnlyFixContext)

	calls := steerer.calls()
	require.Len(t, calls, 2)
	assert.Contains(t, calls[0].message, "## Failing CI checks")
	assert.Contains(t, calls[1].message, "## Merge conflict")
}

func TestGuardKey_should_Match_When_GetStableIDEqualsActiveSessionUUID(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	inst := instance.NewWithData(fields.Data{UUID: "stable-uuid-1", Title: "guard-key-session", Program: "claude", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	svctest.AddInstanceToPoller(fix.poller, inst)
	active := &backlogdto.ItemSessionSummary{SessionUUID: inst.UUID, Role: instance.SessionRoleWork}

	live := fix.svc.FindLiveInstance(active.SessionUUID)

	require.NotNil(t, live, "backlog path resolves the instance by active.SessionUUID")
	assert.Equal(t, active.SessionUUID, live.GetStableID(), "manual (GetStableID) and automatic (SessionUUID) paths share one guard key")
}
