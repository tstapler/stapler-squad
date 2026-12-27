package backlogsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// T-RO-39 (Task 5.1d-d): the PR-fix steer and the verdict steer, the two
// interface-dispatched callers of SteerActiveSession/SteerSessionGuarded, never
// write to a hidden session; they degrade to their notify-only branch.
func TestPrFixSteerAndVerdictSteer_ShouldRefuseAHiddenTargetAndDegradeToNotifyOnly_WhenTheSessionIsHidden(t *testing.T) {
	t.Run("PR-fix steer", func(t *testing.T) {
		svc, steerer, _ := newTestBacklogServiceForSteerIntegration(t, activeSessionUUIDPrimary, "claude")
		steerer.hidden = map[string]bool{activeSessionUUIDPrimary: true}
		itemID := createPRPendingItemWithActiveSession(t, svc.storage, activeSessionUUIDPrimary)

		require.NoError(t, svc.AutoReopenForPRFix(context.Background(), itemID, ciOnlyFixContext))

		assert.Empty(t, steerer.calls(), "no write to a hidden session")
		assert.Empty(t, steerer.guardedSigs, "not even the guarded steer is attempted")
		assert.True(t, openStuckReasons(t, svc)[domain.StuckReasonRespawnBlockedActive], "degraded to notify-only")
	})

	t.Run("verdict steer", func(t *testing.T) {
		svc, steerer, bus, item := newVerdictSteerFixture(t)
		steerer.hidden = map[string]bool{verdictSteerSessionUUID: true}
		svc.StartVerdictSteering()

		publishVerdict(bus, item, domain.ReviewOutcomePass, "all criteria met")

		assert.Never(t, func() bool { return len(steerer.calls()) > 0 }, 300*time.Millisecond, 20*time.Millisecond,
			"no write to a hidden session")
	})

	t.Run("both still steer a visible session", func(t *testing.T) {
		svc, steerer, bus, item := newVerdictSteerFixture(t)
		svc.StartVerdictSteering()
		publishVerdict(bus, item, domain.ReviewOutcomePass, "ok")
		require.Eventually(t, func() bool { return len(steerer.calls()) == 1 }, 3*time.Second, 10*time.Millisecond)
	})
}

const verdictSteerSessionUUID = "verdict-steer-work-uuid"

// newVerdictSteerFixture is a BacklogService with a live work session on an item in review.
func newVerdictSteerFixture(t *testing.T) (*BacklogService, *mockSessionSteerer, *events.EventBus, *backlogdto.BacklogItemData) {
	t.Helper()
	svc, steerer, bus := newTestBacklogServiceForSteerIntegration(t, verdictSteerSessionUUID, "claude")
	t.Cleanup(svc.Shutdown)

	item, err := svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{
		Title:  "Awaiting review",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)
	_, err = svc.storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: verdictSteerSessionUUID,
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	return svc, steerer, bus, item
}

func publishVerdict(bus *events.EventBus, item *backlogdto.BacklogItemData, outcome domain.ReviewOutcome, summary string) {
	bus.Publish(events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{
		Kind:    events.BacklogChangeVerdictRecorded,
		Item:    item,
		Verdict: &backlogdto.ReviewVerdictData{OverallOutcome: outcome, Summary: summary},
	}))
}
