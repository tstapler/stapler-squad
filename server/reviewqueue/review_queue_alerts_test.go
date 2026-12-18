package reviewqueue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/pkg/events"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"
)

// alertCollector subscribes to the bus and returns a function that counts the
// notification events seen after letting the bus drain.
func alertCollector(t *testing.T, bus *events.EventBus) func() []*events.Event {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, _ := bus.Subscribe(ctx)
	return func() []*events.Event {
		var got []*events.Event
		for {
			select {
			case e := <-ch:
				if e.Type == events.EventNotification {
					got = append(got, e)
				}
			case <-time.After(150 * time.Millisecond):
				return got
			}
		}
	}
}

func queued(reason queuepkg.AttentionReason, prio queuepkg.Priority) *queuepkg.ReviewItem {
	return &queuepkg.ReviewItem{SessionID: "s", SessionName: "s", Reason: reason, Priority: prio, DetectedAt: time.Now()}
}

func TestAlerts_should_AlertOnce_When_QueuedItemEscalatesToDecision(t *testing.T) {
	t.Parallel()
	mgr, _, bus := newReactiveQueueTestSetup(t)
	mgr.queue.Subscribe(mgr)
	drain := alertCollector(t, bus)

	mgr.queue.Add(queued(queuepkg.ReasonStale, queuepkg.PriorityLow))
	require.Empty(t, drain(), "informational entry must not alert")

	mgr.queue.Add(queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium))
	got := drain()
	require.Len(t, got, 1, "STALE -> INPUT_REQUIRED escalation must alert")
	require.Contains(t, got[0].NotificationID, "-r-")

	// Same reason with a new context is not a new transition.
	again := queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium)
	again.Context = "still waiting"
	mgr.queue.Add(again)
	require.Empty(t, drain(), "repeat update of the same reason must not re-alert")
}

func TestAlerts_should_AlertAgain_When_ReasonReturnsAfterRemoval(t *testing.T) {
	t.Parallel()
	mgr, _, bus := newReactiveQueueTestSetup(t)
	mgr.queue.Subscribe(mgr)
	drain := alertCollector(t, bus)

	mgr.queue.Add(queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium))
	require.Len(t, drain(), 1)
	mgr.queue.Remove("s")
	mgr.queue.Add(queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium))
	require.Len(t, drain(), 1, "resolved then re-raised is a new alert")
}

func TestAlerts_should_NotAlert_When_ItemIsInformational(t *testing.T) {
	t.Parallel()
	for _, r := range []queuepkg.AttentionReason{queuepkg.ReasonStale, queuepkg.ReasonIdle, queuepkg.ReasonIdleTimeout} {
		mgr, _, bus := newReactiveQueueTestSetup(t)
		mgr.queue.Subscribe(mgr)
		drain := alertCollector(t, bus)
		mgr.queue.Add(queued(r, queuepkg.PriorityLow))
		require.Empty(t, drain(), r.String())
	}
}

func TestAlerts_should_NotDoubleAlert_When_ApprovalReasonQueued(t *testing.T) {
	t.Parallel()
	mgr, _, bus := newReactiveQueueTestSetup(t)
	mgr.queue.Subscribe(mgr)
	drain := alertCollector(t, bus)
	mgr.queue.Add(queued(queuepkg.ReasonStale, queuepkg.PriorityLow))
	mgr.queue.Add(queued(queuepkg.ReasonApprovalPending, queuepkg.PriorityHigh))
	require.Empty(t, drain(), "approvals alert through the approval store, not the queue")
}

func TestAlerts_should_RetireOnlyThisSessionsAlerts_When_ItemLeavesOrDropsToInformational(t *testing.T) {
	t.Parallel()
	mgr, _, bus := newReactiveQueueTestSetup(t)
	mgr.queue.Subscribe(mgr)
	drain := alertCollector(t, bus)
	var retired []string
	var decoys = []string{"review-queue-s-5-r-x-1", "review-queue-s2-1", "review-queue-s-x-1"}
	var raised []string
	mgr.SetNotificationRetirer(func(match func(id string) bool) {
		for _, id := range append(append([]string{}, raised...), decoys...) {
			if match(id) {
				retired = append(retired, id)
			}
		}
	})
	collect := func() {
		for _, e := range drain() {
			raised = append(raised, e.NotificationID)
		}
	}

	mgr.queue.Add(queued(queuepkg.ReasonStale, queuepkg.PriorityLow))
	mgr.queue.Add(queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium))
	collect()
	require.Len(t, raised, 1)
	require.Empty(t, retired, "an escalation to a decision retires nothing")

	mgr.queue.Add(queued(queuepkg.ReasonStale, queuepkg.PriorityLow))
	require.Equal(t, raised, retired, "dropping to informational retires only this session's alerts")

	// The same reason returning is a new alert with a new id, even after retirement.
	retired = nil
	time.Sleep(2 * time.Millisecond)
	mgr.queue.Add(queued(queuepkg.ReasonInputRequired, queuepkg.PriorityMedium))
	collect()
	require.Len(t, raised, 2)
	require.NotEqual(t, raised[0], raised[1], "a re-escalation must not reuse the retired alert's id")
	mgr.queue.Remove("s")
	require.Equal(t, raised[1:], retired, "leaving the queue retires the live alert")
}

// Not parallel: setTestSlackConfig mutates process-global config.
func TestAlerts_should_NotSendSlack_When_ItemIsInformational(t *testing.T) {
	setTestSlackConfig(t, true, 0)
	for reason, want := range map[queuepkg.AttentionReason]int{
		queuepkg.ReasonStale: 0, queuepkg.ReasonIdle: 0, queuepkg.ReasonIdleTimeout: 0, queuepkg.ReasonInputRequired: 1,
	} {
		mgr, _, _ := newReactiveQueueTestSetup(t)
		fake := &fakeSlackNotifierWiring{}
		mgr.SetSlackNotifier(fake)
		mgr.OnItemAdded(queued(reason, queuepkg.PriorityMedium))
		notify, _ := fake.counts()
		require.Equal(t, want, notify, string(reason))
	}
}
