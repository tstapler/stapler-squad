package backlogsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/epicflow"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

// planInvalidReasonPrefix starts the plan_log reason of a re-plan caused by a rule violation, so
// repeated violations can be counted and a stubborn planner escalated.
const planInvalidReasonPrefix = "plan invalid: "

const (
	epicFinalizeTimeout = time.Minute
	epicDispatchTimeout = 5 * time.Minute
)

// epicItemsEnabled reads the flag from a fresh config so a flip through the feature-flag RPC
// applies at once.
func (s *BacklogService) epicItemsEnabled() bool {
	if s.epicItemsFlag != nil {
		return s.epicItemsFlag()
	}
	return config.LoadConfig().GetFeatureFlag(featureflags.EpicItemsFlagName)
}

func (s *BacklogService) epicPorts() epicflow.Ports {
	return epicflow.Ports{
		Enabled:           s.epicItemsEnabled,
		PlannerLive:       func(id string) bool { return s.IsTriageLive(id) },
		HeadlessAvailable: func() bool { return s.HeadlessAvailable() },
		StartPlanner:      s.respawnEpicPlanner,
		Finalize:          s.afterEpicPlannerRan,
		Replan:            s.replanForOwner,
		EscalationPending: s.pendingEscalation,
		Escalate: func(ctx context.Context, epic *backlogdto.BacklogItemData, kind, question string) {
			s.escalateEpic(ctx, epic, kind, question)
		},
		StopSessions: func(ctx context.Context, itemID string) { s.stopLiveWorkAndReviewSessions(ctx, itemID) },
		Notify:       s.notifyEpic,
	}
}

// SetPlannerCredentials wires the source of the verified MCP identity a planner run uses.
func (s *BacklogService) SetPlannerCredentials(fn epicflow.CredentialFunc) {
	s.epicFlow.SetCredentials(fn)
}

// IsLivePlannerSession reports whether sessionUUID is a planner run of this process.
func (s *BacklogService) IsLivePlannerSession(sessionUUID string) bool {
	return s.epicFlow.IsPlannerSession(sessionUUID)
}

// epicPromptSuffix describes the epic's current plan state for a planner session: the version,
// why it was last revised, the owner's answers, and every child with its subtype, status and
// dependencies. It returns "" for a non-epic. Child titles are quoted because they are
// agent-written text.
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
	b.WriteString(s.epicFlow.AnswersForPrompt(ctx, item.ID))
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

// epicChildPromptSuffix tells an epic child's work session how to report unclear criteria.
func epicChildPromptSuffix(item *backlogdto.BacklogItemData) string {
	if item.ParentID == "" {
		return ""
	}
	return "\n\nThis item is part of an epic. If you cannot tell what \"done\" means from its acceptance criteria, call create_guidance_request with scope=backlog-item and criteria_ambiguity=true. " +
		"If you find work outside this item's scope, call create_backlog_item with discovered_from_item_id set to this item.\n"
}

// afterEpicPlannerRan runs when an epic's planner has finished successfully: it validates the
// plan, promotes it and marks it validated. A plan that breaks a rule is sent back to the planner
// through a re-plan; a second consecutive violation escalates to the owner instead of looping.
// It keeps its own deadline: the caller's is sized for one status write.
func (s *BacklogService) afterEpicPlannerRan(ctx context.Context, epicID string, startedAtVersion int) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), epicFinalizeTimeout)
	defer cancel()
	if !s.epicItemsEnabled() {
		return
	}
	outcome, err := s.CompleteEpicPlanning(ctx, epicID)
	if err == nil {
		accepted, finalizeErr := s.finalizeEpicPlan(ctx, epicID, startedAtVersion)
		switch {
		case finalizeErr != nil:
			log.Warn("[Epic] could not finalize the plan; the sweep retries", "epic", epicID, "error", finalizeErr)
		case accepted:
			log.Info("[Epic] plan accepted", "epic", epicID, "children", outcome.ChildCount, "integration_child", outcome.IntegrationChildID)
			s.dispatchEpicsSoon()
		default:
			s.respawnIfReplanned(ctx, epicID, startedAtVersion)
		}
		return
	}
	if !errors.Is(err, ErrEpicPlanInvalid) {
		log.Warn("[Epic] could not complete planning", "epic", epicID, "error", err)
		return
	}
	epic, getErr := s.storage.GetBacklogItem(ctx, epicID)
	if pending, pendingErr := s.pendingEscalation(ctx, epicID); getErr != nil || pendingErr != nil || pending {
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

// finalizeEpicPlan promotes a checked plan and marks version validated. accepted is false when
// the epic was re-planned since that version.
func (s *BacklogService) finalizeEpicPlan(ctx context.Context, epicID string, version int) (accepted bool, err error) {
	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil {
		return false, fmt.Errorf("load epic: %w", err)
	}
	if epic.PlanVersion != version {
		return false, nil
	}
	if err := s.epicFlow.PromotePlan(ctx, epicID); err != nil {
		return false, err
	}
	return s.storage.Repo.SetEpicPlanValidated(ctx, epicID, version)
}

// dispatchEpicsSoon runs a dequeue sweep off the caller's path and deadline.
func (s *BacklogService) dispatchEpicsSoon() {
	s.goBackground(func() {
		ctx, cancel := context.WithTimeout(context.Background(), epicDispatchTimeout)
		defer cancel()
		if err := s.DequeueNextQueuedItems(ctx); err != nil {
			log.Warn("[Epic] dequeue after an epic change failed", "error", err)
		}
	})
}

// respawnIfReplanned starts another planner when the epic was re-planned while this one was running:
// TriggerReplan could not respawn then (one planner per epic), so the new trigger would be lost.
func (s *BacklogService) respawnIfReplanned(ctx context.Context, epicID string, startedAtVersion int) {
	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil || epic.PlanVersion <= startedAtVersion {
		return
	}
	if pending, err := s.pendingEscalation(ctx, epicID); err != nil || pending {
		return
	}
	if err := s.respawnEpicPlanner(ctx, epicID); err != nil {
		log.Warn("[Epic] could not start the planner for a re-plan requested mid-run", "epic", epicID, "error", err)
	}
}

func lastReplanWasInvalid(planLog string) bool {
	entries := epicplan.ParseLog(planLog)
	return len(entries) > 0 && strings.HasPrefix(entries[len(entries)-1].Reason, planInvalidReasonPrefix)
}

// StartEpicSubscriber reacts to epic children reaching done and epics being archived without
// waiting for the next sweep. It returns a channel closed on exit.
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
	if p == nil || p.Item == nil {
		return
	}
	if p.Item.ItemType == epicplan.ItemTypeEpic && p.Item.Status == string(domain.BacklogStatusArchived) {
		s.goBackground(func() { s.safeEpicHandler(p.Item.ID, func() { s.onEpicArchived(ctx, p.Item.ID) }) })
		return
	}
	if p.Item.ParentID == "" || p.Kind != events.BacklogChangeStatusTransition || p.NewStatus != string(domain.BacklogStatusDone) {
		return
	}
	child := p.Item
	if child.IsIntegrationChild || len(child.Labels) > 0 {
		s.goBackground(func() { s.safeEpicHandler(child.ID, func() { s.OnEpicChildDone(ctx, child) }) })
		return
	}
	// A burst of done events needs one sweep, not one each.
	if s.epicSweepQueued.CompareAndSwap(false, true) {
		s.goBackground(func() {
			s.safeEpicHandler(child.ID, func() {
				s.epicSweepQueued.Store(false)
				s.OnEpicChildDone(ctx, child)
			})
		})
	}
}

func (s *BacklogService) safeEpicHandler(itemID string, handle func()) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Warn("[Epic] event handler panic recovered", "item", itemID, "panic", fmt.Sprint(rec))
		}
	}()
	handle()
}

// onEpicArchived stops the work of an archived epic: its plan is invalidated, so nothing new is
// dispatched, and the live sessions of its children are stopped.
func (s *BacklogService) onEpicArchived(ctx context.Context, epicID string) {
	if err := s.storage.Repo.InvalidateEpicPlan(ctx, epicID); err != nil {
		log.Warn("[Epic] could not invalidate the archived epic's plan", "epic", epicID, "error", err)
	}
	children, err := s.storage.Repo.ListEpicChildren(ctx, epicID)
	if err != nil {
		log.Warn("[Epic] could not list the archived epic's children", "epic", epicID, "error", err)
		return
	}
	for _, c := range children {
		s.stopLiveWorkAndReviewSessions(ctx, c.ID)
	}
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
