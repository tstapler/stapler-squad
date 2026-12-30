package guidance

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// stale_request_closer.go cancels pending requests nothing will ever answer:
// those of a closed backlog item, and mirrored dialogs that are no longer on
// screen. It never answers, types into or wakes a session.

const (
	staleSweepEvery = 5 * time.Minute
	// staleConfirmAfter is the second startup pass, which confirms pane verdicts.
	staleConfirmAfter = 30 * time.Second
)

type staleStore interface {
	ListAllPendingGuidanceRequests(ctx context.Context) ([]*domain.GuidanceRequestData, error)
	CancelGuidanceRequest(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	GetBacklogItem(ctx context.Context, id string) (*backlogdto.BacklogItemData, error)
	ListPendingWakeTriggers(ctx context.Context) ([]*domain.WakeTriggerData, error)
	CancelWakeTrigger(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
}

// StaleRequestCloser cancels stale pending requests on item events and by periodic sweep.
type StaleRequestCloser struct {
	store   staleStore
	capture func(ctx context.Context, sessionUUID string) (string, error)
	mirror  *questionkit.GuidanceHookMirror
	cleared func(reason string)
	retire  func(rowID string)
	now     func() time.Time
	grace   time.Duration
	// suspects holds last sweep's pane verdicts; only the Run goroutine touches it.
	suspects map[string]questionkit.DialogVerdict
}

// NewStaleRequestCloser builds the closer; capture, mirror and cleared may be nil.
func NewStaleRequestCloser(store staleStore, capture func(context.Context, string) (string, error), mirror *questionkit.GuidanceHookMirror, cleared func(reason string)) *StaleRequestCloser {
	return &StaleRequestCloser{
		store: store, capture: capture, mirror: mirror, cleared: cleared, now: time.Now, grace: questionkit.SupersedeGrace,
		suspects: map[string]questionkit.DialogVerdict{},
	}
}

// SetCardRetirer installs what moves a cancelled request's notification out of Needs you.
func (c *StaleRequestCloser) SetCardRetirer(fn func(rowID string)) { c.retire = fn }

// Run sweeps at startup and periodically, and closes an item's requests as soon
// as the item changes to a closed state.
func (c *StaleRequestCloser) Run(ctx context.Context, bus *events.EventBus) {
	eventCh, subID := bus.Subscribe(ctx)
	defer bus.Unsubscribe(subID)
	c.Sweep(ctx)
	next := time.NewTimer(staleConfirmAfter)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-eventCh:
			if !ok {
				return
			}
			c.HandleEvent(ctx, ev)
		case <-next.C:
			c.Sweep(ctx)
			next.Reset(staleSweepEvery)
		}
	}
}

func itemClosed(item *backlogdto.BacklogItemData) bool {
	status := domain.BacklogStatus(item.Status)
	return item.ArchivedAt != nil || status == domain.BacklogStatusDone || status == domain.BacklogStatusArchived
}

// HandleEvent cancels the requests of an item that just became done or archived.
func (c *StaleRequestCloser) HandleEvent(ctx context.Context, ev *events.Event) {
	if ev == nil || ev.Type != events.EventBacklogItemChanged || ev.BacklogItemPayload == nil {
		return
	}
	item := ev.BacklogItemPayload.Item
	if item == nil || !itemClosed(item) {
		return
	}
	rows, err := c.store.ListAllPendingGuidanceRequests(ctx)
	if err != nil {
		log.Warn("[StaleRequests] list failed", "err", err)
		return
	}
	for _, row := range rows {
		if row.Scope == domain.RequestScopeBacklogItem && row.ItemID != nil && row.ItemID.String() == item.ID {
			c.cancel(ctx, row, domain.CancelReasonItemClosed)
		}
	}
}

// Sweep cancels every stale pending request that exists now. A verdict read from
// a pane cancels only when two consecutive sweeps agree.
func (c *StaleRequestCloser) Sweep(ctx context.Context) {
	rows, err := c.store.ListAllPendingGuidanceRequests(ctx)
	if err != nil {
		log.Warn("[StaleRequests] list failed", "err", err)
		return
	}
	dialogs := map[string][]*domain.GuidanceRequestData{}
	closed := map[uuid.UUID]bool{}
	for _, row := range rows {
		switch {
		case row.Scope == domain.RequestScopeBacklogItem && row.ItemID != nil:
			id := *row.ItemID
			if _, seen := closed[id]; !seen {
				closed[id] = c.isClosed(ctx, id.String())
			}
			if closed[id] {
				c.cancel(ctx, row, domain.CancelReasonItemClosed)
			}
		case row.Source == domain.QuestionSourceHook && row.AskerSessionUUID != "":
			dialogs[row.AskerSessionUUID] = append(dialogs[row.AskerSessionUUID], row)
		}
	}
	suspects := map[string]questionkit.DialogVerdict{}
	for sessionUUID, open := range dialogs {
		c.sweepSession(ctx, sessionUUID, open, suspects)
	}
	c.suspects = suspects
}

// sweepSession cancels the dialogs a later one replaced, then judges the rest
// against the pane.
func (c *StaleRequestCloser) sweepSession(ctx context.Context, sessionUUID string, open []*domain.GuidanceRequestData, suspects map[string]questionkit.DialogVerdict) {
	newest := slices.MaxFunc(open, func(a, b *domain.GuidanceRequestData) int { return a.CreatedAt.Compare(b.CreatedAt) }).CreatedAt
	for _, row := range open {
		if newest.Sub(row.CreatedAt) > c.grace {
			c.cancel(ctx, row, domain.CancelReasonDialogReplaced)
			continue
		}
		if c.capture == nil || c.now().Sub(row.CreatedAt) < c.grace {
			continue
		}
		capture, err := c.capture(ctx, sessionUUID)
		var reason domain.CancelReason
		verdict := questionkit.JudgeRow(row, capture, err)
		switch verdict {
		case questionkit.VerdictGone:
			reason = domain.CancelReasonDialogGone
		case questionkit.VerdictReplaced:
			reason = domain.CancelReasonDialogReplaced
		case questionkit.VerdictIndeterminate, questionkit.VerdictMatch:
			continue
		}
		if c.suspects[row.ID] == verdict {
			c.cancel(ctx, row, reason)
			continue
		}
		suspects[row.ID] = verdict
	}
}

// isClosed reports a done, archived or deleted item; a read error keeps the request.
func (c *StaleRequestCloser) isClosed(ctx context.Context, itemID string) bool {
	item, err := c.store.GetBacklogItem(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		return true
	}
	if err != nil {
		log.Warn("[StaleRequests] item read failed", "item", itemID, "err", err)
		return false
	}
	return itemClosed(item)
}

func (c *StaleRequestCloser) cancel(ctx context.Context, row *domain.GuidanceRequestData, reason domain.CancelReason) {
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return
	}
	// Wakes go first: a pending answer wake would otherwise outlive its request
	// and later alert as missed.
	if reason.Silent() {
		c.cancelAnswerWakes(ctx, row.ID)
	}
	applied, err := c.store.CancelGuidanceRequest(ctx, id, reason.String())
	if err != nil {
		log.Warn("[StaleRequests] cancel failed", "row", row.ID, "reason", reason, "err", err)
		return
	}
	if c.mirror != nil {
		c.mirror.ForgetPending(questionkit.QuestionKey{SessionUUID: row.AskerSessionUUID, QuestionID: row.ID})
	}
	if !applied {
		return
	}
	log.Info("[StaleRequests] cancelled", "row", row.ID, "reason", reason)
	if c.cleared != nil {
		c.cleared(reason.String())
	}
	if c.retire != nil {
		c.retire(row.ID)
	}
}

func (c *StaleRequestCloser) cancelAnswerWakes(ctx context.Context, requestID string) {
	wakes, err := c.store.ListPendingWakeTriggers(ctx)
	if err != nil {
		log.Warn("[StaleRequests] wake list failed", "row", requestID, "err", err)
		return
	}
	for _, w := range wakes {
		spec, ok := w.Spec.(domain.GuidanceAnsweredSpec)
		if !ok || spec.GuidanceRequestID != requestID {
			continue
		}
		id, err := uuid.Parse(w.ID)
		if err != nil {
			continue
		}
		if _, err := c.store.CancelWakeTrigger(ctx, id, c.now()); err != nil {
			log.Warn("[StaleRequests] wake cancel failed", "trigger_id", w.ID, "err", err)
		}
	}
}
