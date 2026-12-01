package backlogsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

// planInvalidReasonPrefix starts the plan_log reason of a re-plan caused by a rule violation, so
// repeated violations can be counted and a stubborn planner escalated.
const planInvalidReasonPrefix = "plan invalid: "

// epicPromptSuffix describes the epic's current plan state for a planner session: the version,
// why it was last revised, and every child with its subtype, status and dependencies. It returns
// "" for a non-epic. Child titles are quoted because they are agent-written text.
func (s *BacklogService) epicPromptSuffix(item *backlogdto.BacklogItemData) string {
	if item == nil || item.ItemType != epicplan.ItemTypeEpic || s.storage == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n## Epic state\nplan_version: %d\n", item.PlanVersion)
	if entries := epicplan.ParseLog(item.PlanLog); len(entries) > 0 {
		last := entries[len(entries)-1]
		fmt.Fprintf(&b, "This is a re-plan. Reason: %q\nChanged children: %s\n", last.Reason, strings.Join(last.ChangedChildren, ", "))
	}
	children, err := s.storage.Repo.ListEpicChildren(ctx, item.ID)
	if err != nil {
		log.Warn("[Epic] could not list children for the planner prompt", "epic", item.ID, "error", err)
		b.WriteString("The current children could not be loaded: call list_backlog_items with parent_id before creating any child.\n")
		return b.String()
	}
	if len(children) == 0 {
		b.WriteString("No children exist yet.\n")
		return b.String()
	}
	b.WriteString("Children so far:\n")
	for _, c := range children {
		blockedBy, _, depErr := s.storage.ListBacklogItemDependencies(ctx, c.ID)
		if depErr != nil {
			log.Warn("[Epic] could not list dependencies for the planner prompt", "child", c.ID, "error", depErr)
		}
		deps := make([]string, len(blockedBy))
		for i, d := range blockedBy {
			deps[i] = d.ItemID
		}
		split := ""
		if c.NeedsSplit {
			split = " NEEDS SPLIT"
		}
		fmt.Fprintf(&b, "- %s subtype=%q status=%s%s title=%q depends_on=[%s]\n", c.ID, c.ItemSubtype, c.Status, split, c.Title, strings.Join(deps, ", "))
	}
	return b.String()
}

// afterEpicPlannerRan runs when an epic's planner session has finished: it validates the plan and
// creates the integration child. A plan that breaks a rule is sent back to the planner through a
// re-plan; a second consecutive violation escalates to the owner instead of looping.
func (s *BacklogService) afterEpicPlannerRan(ctx context.Context, epicID string, startedAtVersion int) {
	outcome, err := s.CompleteEpicPlanning(ctx, epicID)
	if err == nil {
		log.Info("[Epic] plan accepted", "epic", epicID, "children", outcome.ChildCount, "integration_child", outcome.IntegrationChildID)
		s.respawnIfReplanned(ctx, epicID, startedAtVersion)
		s.epicValidating.Delete(epicID) // failure paths keep the hold until TriggerTriage returns
		// Children were held while the planner ran: start the first wave now, not at the next sweep.
		if dequeueErr := s.DequeueNextQueuedItems(ctx); dequeueErr != nil {
			log.Warn("[Epic] dequeue after planning failed", "epic", epicID, "error", dequeueErr)
		}
		return
	}
	if !errors.Is(err, ErrEpicPlanInvalid) {
		log.Warn("[Epic] could not complete planning", "epic", epicID, "error", err)
		return
	}
	epic, getErr := s.storage.GetBacklogItem(ctx, epicID)
	if getErr != nil || s.epicEscalationPending(ctx, epicID) {
		return
	}
	if lastReplanWasInvalid(epic.PlanLog) {
		s.escalateEpic(ctx, epic, "plan invalid", fmt.Sprintf("The planner twice produced a plan that breaks the rules (%v). How should the epic be decomposed?", err))
		return
	}
	if replanErr := s.TriggerReplan(ctx, epicID, planInvalidReasonPrefix+err.Error(), nil); replanErr != nil {
		log.Warn("[Epic] re-plan after invalid plan failed", "epic", epicID, "error", replanErr)
	}
}

// respawnIfReplanned starts another planner when the epic was re-planned while this one was running:
// TriggerReplan could not respawn then (one planner per epic), so the new trigger would be lost.
func (s *BacklogService) respawnIfReplanned(ctx context.Context, epicID string, startedAtVersion int) {
	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil || epic.PlanVersion <= startedAtVersion || s.epicEscalationPending(ctx, epicID) {
		return
	}
	if err := s.respawnEpicPlanner(ctx, epic); err != nil {
		log.Warn("[Epic] could not start the planner for a re-plan requested mid-run", "epic", epicID, "error", err)
	}
}

func lastReplanWasInvalid(planLog string) bool {
	entries := epicplan.ParseLog(planLog)
	return len(entries) > 0 && strings.HasPrefix(entries[len(entries)-1].Reason, planInvalidReasonPrefix)
}

// StartEpicSubscriber re-evaluates an epic's siblings as soon as one of its children reaches
// done, instead of waiting for the next dequeue sweep. It returns a channel closed on exit.
func (s *BacklogService) StartEpicSubscriber(ctx context.Context, bus *events.EventBus) <-chan struct{} {
	done := make(chan struct{})
	if bus == nil {
		close(done)
		return done
	}
	ch, _ := bus.Subscribe(ctx)
	go func() {
		defer close(done)
		defer func() {
			if rec := recover(); rec != nil {
				log.Warn("[Epic] subscriber panic recovered, subscriber stopped", "panic", fmt.Sprint(rec))
			}
		}()
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return
				}
				s.handleEpicEvent(ctx, ev)
			case <-ctx.Done():
				return
			}
		}
	}()
	return done
}

func (s *BacklogService) handleEpicEvent(ctx context.Context, ev *events.Event) {
	if ev == nil || ev.Type != events.EventBacklogItemChanged {
		return
	}
	p := ev.BacklogItemPayload
	if p == nil || p.Item == nil || p.Item.ParentID == "" ||
		p.Kind != events.BacklogChangeStatusTransition || p.NewStatus != string(domain.BacklogStatusDone) {
		return
	}
	if p.Item.IsIntegrationChild {
		go s.safeEpicChildDone(ctx, p.Item)
		return
	}
	// A burst of done events needs one sweep, not one each.
	if s.epicSweepQueued.CompareAndSwap(false, true) {
		go func() {
			s.epicSweepQueued.Store(false)
			s.safeEpicChildDone(ctx, p.Item)
		}()
	}
}

func (s *BacklogService) safeEpicChildDone(ctx context.Context, child *backlogdto.BacklogItemData) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Warn("[Epic] child-done handler panic recovered", "child", child.ID, "panic", fmt.Sprint(rec))
		}
	}()
	s.OnEpicChildDone(ctx, child)
}

// reviewRoundsWithVerdict counts the review rounds that recorded a verdict. The caller runs it on
// a failed review, so for an item not yet done each such round has failed.
func reviewRoundsWithVerdict(sessions []backlogdto.ItemSessionSummary) int {
	n := 0
	for _, is := range sessions {
		if is.Role == instance.SessionRoleReview && is.ReviewVerdict != nil {
			n++
		}
	}
	return n
}
