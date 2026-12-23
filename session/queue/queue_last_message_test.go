package queue_test

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/queue"
)

type updateCounter struct{ updated int }

func (*updateCounter) OnItemAdded(*queue.ReviewItem)           {}
func (*updateCounter) OnItemRemoved(string, queue.RemovalInfo) {}
func (c *updateCounter) OnQueueUpdated([]*queue.ReviewItem)    { c.updated++ }

func TestAdd_should_NotifyUpdated_When_OnlyLastMessageChanges(t *testing.T) {
	t.Parallel()
	rq := queue.NewReviewQueue()
	obs := &updateCounter{}
	rq.Subscribe(obs)
	now := time.Now()
	base := queue.ReviewItem{SessionID: "s1", Reason: queue.ReasonIdle, Priority: queue.PriorityLow, Context: "c", DetectedAt: now, LastActivity: now, LastMessage: "first"}
	first, second := base, base
	second.LastMessage = "second"
	rq.Add(&first)
	rq.Add(&second)
	if obs.updated != 1 {
		t.Fatalf("a changed last message must notify observers once, got %d", obs.updated)
	}
	third := second
	rq.Add(&third)
	if obs.updated != 1 {
		t.Fatalf("an identical re-add must not notify, got %d", obs.updated)
	}
}
