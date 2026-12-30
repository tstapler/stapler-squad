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
	confirm time.Duration
	// suspects holds last sweep's pane verdicts; only the Run goroutine touches it.
	suspects map[string]questionkit.DialogVerdict
}

// NewStaleRequestCloser builds the closer; capture, mirror and cleared may be nil.
func NewStaleRequestCloser(store staleStore, capture func(context.Context, string) (string, error), mirror *questionkit.GuidanceHookMirror, cleared func(reason string)) *StaleRequestCloser {
	return &StaleRequestCloser{
		store: store, capture: capture, mirror: mirror, cleared: cleared, now: time.Now, grace: questionkit.SupersedeGrace,
		confirm:  staleConfirmAfter,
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
	next := time.NewTimer(c.confirm)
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

// closedState is when an item closed. The zero time with closed set means
// unknown or deleted: every request on it is stale.
type closedState struct {
	closed bool
	at     time.Time
}

// covers reports a request that predates the close. One asked after an item was
// done (a post-merge owner action) is deliberate and stays until it is archived.
func (s closedState) covers(row *domain.GuidanceRequestData) bool {
	return s.closed && (s.at.IsZero() || !row.CreatedAt.After(s.at))
}

func closedAt(item *backlogdto.BacklogItemData) time.Time {
	if item.ArchivedAt != nil {
		return *item.ArchivedAt
	}
	var at time.Time
	for _, ev := range item.StatusEvents {
		if ev.ToStatus == item.Status && ev.CreatedAt.After(at) {
			at = ev.CreatedAt
		}
	}
	return at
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
	rows = slices.DeleteFunc(rows, func(row *domain.GuidanceRequestData) bool {
		return row.Scope != domain.RequestScopeBacklogItem || row.ItemID == nil || row.ItemID.String() != item.ID
	})
	if len(rows) == 0 {
		return
	}
	// The payload carries no status history, so read the item for its close time.
	state := c.closedState(ctx, item.ID)
	for _, row := range rows {
		if state.covers(row) {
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
	closed := map[uuid.UUID]closedState{}
	for _, row := range rows {
		switch {
		case row.Scope == domain.RequestScopeBacklogItem && row.ItemID != nil:
			id := *row.ItemID
			if _, seen := closed[id]; !seen {
				closed[id] = c.closedState(ctx, id.String())
			}
			if closed[id].covers(row) {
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

// sweepSession judges a session's dialogs against one capture of its pane. An
// older dialog goes at once when the pane proves the session moved past it: its
// own dialog is gone or replaced, or the newest question is the one showing.
func (c *StaleRequestCloser) sweepSession(ctx context.Context, sessionUUID string, open []*domain.GuidanceRequestData, suspects map[string]questionkit.DialogVerdict) {
	newest := slices.MaxFunc(open, func(a, b *domain.GuidanceRequestData) int { return a.CreatedAt.Compare(b.CreatedAt) })
	var capture string
	captureErr := errors.New("no pane capture")
	if c.capture != nil {
		capture, captureErr = c.capture(ctx, sessionUUID)
	}
	newestShowing := questionkit.JudgeRow(newest, capture, captureErr) == questionkit.VerdictMatch
	for _, row := range open {
		verdict := questionkit.JudgeRow(row, capture, captureErr)
		if verdict == questionkit.VerdictMatch {
			continue
		}
		moved := newestShowing || verdict == questionkit.VerdictGone || verdict == questionkit.VerdictReplaced
		if moved && newest.CreatedAt.Sub(row.CreatedAt) > c.grace {
			c.cancel(ctx, row, domain.CancelReasonDialogReplaced)
			continue
		}
		if c.now().Sub(row.CreatedAt) >= c.grace {
			c.confirmVerdict(ctx, row, verdict, suspects)
		}
	}
}

// confirmVerdict cancels on the second sweep in a row that reads the same verdict.
func (c *StaleRequestCloser) confirmVerdict(ctx context.Context, row *domain.GuidanceRequestData, verdict questionkit.DialogVerdict, suspects map[string]questionkit.DialogVerdict) {
	var reason domain.CancelReason
	switch verdict {
	case questionkit.VerdictGone:
		reason = domain.CancelReasonDialogGone
	case questionkit.VerdictReplaced:
		reason = domain.CancelReasonDialogReplaced
	case questionkit.VerdictIndeterminate, questionkit.VerdictMatch:
		return
	}
	if c.suspects[row.ID] == verdict {
		c.cancel(ctx, row, reason)
		return
	}
	suspects[row.ID] = verdict
}

// closedState reads when an item closed. A deleted item counts as closed; a
// read error keeps the request.
func (c *StaleRequestCloser) closedState(ctx context.Context, itemID string) closedState {
	item, err := c.store.GetBacklogItem(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		return closedState{closed: true}
	}
	if err != nil {
		log.Warn("[StaleRequests] item read failed", "item", itemID, "err", err)
		return closedState{}
	}
	if !itemClosed(item) {
		return closedState{}
	}
	return closedState{closed: true, at: closedAt(item)}
}

func (c *StaleRequestCloser) cancel(ctx context.Context, row *domain.GuidanceRequestData, reason domain.CancelReason) {
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return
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
		return // answered meanwhile: its wake must still fire
	}
	// A silent cancel never satisfies the wake, so drop it before it alerts as missed.
	if reason.Silent() {
		c.cancelAnswerWakes(ctx, row.ID)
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
