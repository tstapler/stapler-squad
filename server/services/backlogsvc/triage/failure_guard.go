package triage

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/domain"
)

// endReasonTriageCircuitTripped is the ItemSession.end_reason written when the triage
// breaker trips (itemlink.FailureEndReasons lists it).
const endReasonTriageCircuitTripped = "triage_circuit_tripped"

// triageFailureGuard is the in-memory half of the triage circuit breaker: consecutive
// parse_error counts and pool_saturated holds per item. State is lost on restart; the
// durable orphaned_triage stuck row written on a trip survives and gates retries, so a
// restart costs at most one extra attempt. The zero value is ready to use.
type triageFailureGuard struct {
	mu        sync.Mutex
	now       func() time.Time
	parseErrs map[string]int
	satHolds  map[string]time.Time
	satTimes  map[string][]time.Time
}

func (g *triageFailureGuard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// RecordParseError counts a consecutive parse_error; trip is true (and the count resets)
// once the cap is reached.
func (g *triageFailureGuard) RecordParseError(itemID string, cfg config.BacklogCircuitBreakerConfig) (trip bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.parseErrs == nil {
		g.parseErrs = map[string]int{}
	}
	delete(g.satTimes, itemID) // a different failure kind breaks the pool_saturated streak
	g.parseErrs[itemID]++
	if g.parseErrs[itemID] >= cfg.TriageParseErrorCapOrDefault() {
		delete(g.parseErrs, itemID)
		return true
	}
	return false
}

// RecordPoolSaturated holds the item and reports whether failures inside the window
// reached the chronic cap (which clears the item's pool state).
func (g *triageFailureGuard) RecordPoolSaturated(itemID string, cfg config.BacklogCircuitBreakerConfig) (trip bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.satHolds == nil {
		g.satHolds = map[string]time.Time{}
		g.satTimes = map[string][]time.Time{}
	}
	delete(g.parseErrs, itemID) // a different failure kind breaks the parse_error streak
	now := g.clock()
	kept := g.satTimes[itemID][:0]
	for _, at := range g.satTimes[itemID] {
		if now.Sub(at) <= cfg.TriagePoolSaturatedWindow() {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	if len(kept) >= cfg.TriagePoolSaturatedCapOrDefault() {
		delete(g.satTimes, itemID)
		delete(g.satHolds, itemID)
		return true
	}
	g.satTimes[itemID] = kept
	g.satHolds[itemID] = now.Add(cfg.TriagePoolSaturatedHold())
	return false
}

// IsHeld reports whether auto re-triggers for itemID must wait.
func (g *triageFailureGuard) IsHeld(itemID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.satHolds[itemID]
	if ok && !g.clock().Before(until) {
		delete(g.satHolds, itemID)
		return false
	}
	return ok
}

// OnTriageSuccess clears all of itemID's state.
func (g *triageFailureGuard) OnTriageSuccess(itemID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.parseErrs, itemID)
	delete(g.satHolds, itemID)
	delete(g.satTimes, itemID)
}

// tripTriageCircuit parks the item on an orphaned_triage stuck row (so RemediationDue
// gates every later auto-trigger without waiting for the detection sweep) and tells the owner.
func (h *TriageHandlers) tripTriageCircuit(ctx context.Context, itemID, itemTitle string, status domain.BacklogStatus, why string) {
	msg := fmt.Sprintf("triage circuit breaker tripped: %s", why)
	if _, err := h.storage.MarkStuck(ctx, itemID, domain.StuckReasonOrphanedTriage, status, msg); err != nil {
		log.Warn("[TriggerTriage] MarkStuck(orphaned_triage) failed on circuit trip", "item", itemID, "error", err)
	}
	log.Warn("[TriggerTriage] triage circuit breaker tripped", "item", itemID, "reason", why)
	bus := h.eventBus()
	if bus == nil {
		return
	}
	bus.Publish(events.NewNotificationEvent(
		itemID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR),
		notify.DerivePriority(true, true),
		"Auto-triage stopped",
		fmt.Sprintf("%s — automatic triage stopped: %s. Manual review required; fix the cause, then re-trigger triage.", itemTitle, why),
		map[string]string{"item_id": itemID, "reason": endReasonTriageCircuitTripped},
	))
}

// TriageHeld reports whether auto re-triggers for itemID are held by the triage breaker.
func (h *TriageHandlers) TriageHeld(itemID string) bool { return h.triageGuard.IsHeld(itemID) }
