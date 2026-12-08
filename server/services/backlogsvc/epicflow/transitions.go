package epicflow

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

// PromotePlan moves the epic and every child still in idea to ready. It runs once a plan passed
// validation; dispatch is still held until the owner approves the epic's plan.
func (f *Flow) PromotePlan(ctx context.Context, epicID string) error {
	children, err := f.storage.Repo.ListEpicChildren(ctx, epicID)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(children)+1)
	ids = append(ids, epicID)
	for _, c := range children {
		ids = append(ids, c.ID)
	}
	for _, id := range ids {
		if err := f.Promote(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// Promote moves one item from idea to ready; any other status is left alone.
func (f *Flow) Promote(ctx context.Context, itemID string) error {
	if !f.ports.Enabled() {
		return nil
	}
	item, err := f.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("load item to promote: %w", err)
	}
	if item.Status != string(domain.BacklogStatusIdea) {
		return nil
	}
	if _, err := f.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerEpicPlanValidated, ItemID: itemID, Observed: item, To: domain.BacklogStatusReady,
		TriggeredBy: instance.TriggeredBySystem,
	}); err != nil {
		return fmt.Errorf("promote %s to ready: %w", itemID, err)
	}
	return nil
}

// Close marks a verified epic done: the plan is validated and approved, nothing is escalated and
// the integration check passed over every child. It is a no-op otherwise.
func (f *Flow) Close(ctx context.Context, epicID string) {
	if !f.ports.Enabled() || f.Busy(epicID) {
		return
	}
	if pending, err := f.ports.EscalationPending(ctx, epicID); err != nil || pending {
		return
	}
	for f.advanceClose(ctx, epicID) {
	}
}

// advanceClose moves a closable epic one step along ready -> in_progress -> review -> done and
// reports whether another step remains.
func (f *Flow) advanceClose(ctx context.Context, epicID string) bool {
	epic, err := f.storage.GetBacklogItem(ctx, epicID)
	if err != nil || !closable(epic) || f.storage.Repo.CheckEpicDoneGate(ctx, epicID) != nil {
		return false
	}
	next := map[domain.BacklogStatus]domain.BacklogStatus{
		domain.BacklogStatusReady:      domain.BacklogStatusInProgress,
		domain.BacklogStatusInProgress: domain.BacklogStatusReview,
		domain.BacklogStatusReview:     domain.BacklogStatusDone,
	}
	from := domain.BacklogStatus(epic.Status)
	to, ok := next[from]
	if !ok {
		return false
	}
	guard := backlogdto.NewBacklogItemTransitionInput(epic, from)
	if to == domain.BacklogStatusDone {
		// The passed integration check over every child is the epic's verdict; it has no code of its own.
		guard.OverallOutcome = domain.ReviewOutcomePass
		guard.HasUnshippedCode = false
	}
	if _, err := f.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerEpicClose, ItemID: epicID, Observed: epic, To: to, Guard: &guard,
		TriggeredBy: instance.TriggeredBySystem,
	}); err != nil {
		log.Warn("[Epic] could not advance the verified epic", "epic", epicID, "from", from, "to", to, "error", err)
		return false
	}
	if to == domain.BacklogStatusDone {
		f.notifyClosed(epic)
		return false
	}
	return true
}

func closable(epic *backlogdto.BacklogItemData) bool {
	return epic.ItemType == epicplan.ItemTypeEpic && epic.PlanApproved && epic.PlanValidatedVersion == epic.PlanVersion
}

func (f *Flow) notifyClosed(epic *backlogdto.BacklogItemData) {
	f.ports.Notify(epic.ID, epic.Title, "Epic closed: every child is done and the integration check passed.")
}

// RerunIntegrationAfterFix sends a failed integration check back to ready once every fix item
// created for its latest failure is done, or the owner has answered since its last session
// (an answer that adds no work would otherwise leave it failed for good). It reports whether it did.
func (f *Flow) RerunIntegrationAfterFix(ctx context.Context, epic *backlogdto.BacklogItemData) bool {
	if !f.ports.Enabled() || epic.IntegrationChildID == "" {
		return false
	}
	check, err := f.storage.GetBacklogItem(ctx, epic.IntegrationChildID)
	if err != nil || check.Status != string(domain.BacklogStatusReview) ||
		(!f.fixedSinceLastReview(ctx, check.ID) && !f.answeredSinceLastRound(ctx, epic, check.ID)) {
		return false
	}
	f.ports.StopSessions(ctx, check.ID)
	if _, err := f.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerEpicIntegrationRerun, ItemID: check.ID, Observed: check, To: domain.BacklogStatusReady,
		TriggeredBy: instance.TriggeredBySystem,
	}); err != nil {
		log.Warn("[Epic] could not re-run the integration check", "epic", epic.ID, "check", check.ID, "error", err)
		return false
	}
	return true
}

// answeredSinceLastRound reports whether the owner's answer re-planned the epic after the check's
// newest session. A work session counts too, so a rerun round is not sent back before its review.
func (f *Flow) answeredSinceLastRound(ctx context.Context, epic *backlogdto.BacklogItemData, checkID string) bool {
	sessions, err := f.storage.ListItemSessions(ctx, checkID)
	if err != nil {
		return false
	}
	var newest time.Time
	reviewed := false
	for _, s := range sessions {
		reviewed = reviewed || s.Role == instance.SessionRoleReview
		if s.CreatedAt.After(newest) {
			newest = s.CreatedAt
		}
	}
	return reviewed && slices.ContainsFunc(epicplan.ParseLog(epic.PlanLog), func(e epicplan.LogEntry) bool {
		return strings.HasPrefix(e.Reason, ownerAnsweredPrefix) && e.Timestamp.After(newest)
	})
}

// fixedSinceLastReview reports whether at least one fix item was created after the check's
// latest review round and all such fix items are done.
func (f *Flow) fixedSinceLastReview(ctx context.Context, checkID string) bool {
	sessions, err := f.storage.ListItemSessions(ctx, checkID)
	if err != nil {
		return false
	}
	var reviewed time.Time
	for _, s := range sessions {
		if s.Role == instance.SessionRoleReview && s.CreatedAt.After(reviewed) {
			reviewed = s.CreatedAt
		}
	}
	blockedBy, _, err := f.storage.ListBacklogItemDependencies(ctx, checkID)
	if err != nil {
		return false
	}
	fixes := 0
	for _, ref := range blockedBy {
		fix, err := f.storage.GetBacklogItem(ctx, ref.ItemID)
		if err != nil {
			return false
		}
		if !slices.Contains(fix.Labels, epicplan.IntegrationFixLabel) || !fix.CreatedAt.After(reviewed) {
			continue
		}
		if fix.Status != string(domain.BacklogStatusDone) {
			return false
		}
		fixes++
	}
	return fixes > 0
}

// SupersedeStaleIntegration unlinks an integration check that already started without waiting on
// every child of the plan, so a new one verifies the whole plan.
func (f *Flow) SupersedeStaleIntegration(ctx context.Context, epic *backlogdto.BacklogItemData) error {
	if epic.IntegrationChildID == "" {
		return nil
	}
	check, err := f.storage.GetBacklogItem(ctx, epic.IntegrationChildID)
	if err != nil {
		return fmt.Errorf("load integration child: %w", err)
	}
	switch domain.BacklogStatus(check.Status) {
	case domain.BacklogStatusIdea, domain.BacklogStatusReady, domain.BacklogStatusQueued:
		return nil // not started: it simply gains the new children as blockers
	}
	if covered, err := f.waitsOnWholePlan(ctx, epic.ID, check.ID); err != nil || covered {
		return err
	}
	if ok, err := f.storage.Repo.DetachIntegrationChild(ctx, epic.ID, check.ID); err != nil || !ok {
		return err
	}
	return f.retireIntegration(ctx, check)
}

// waitsOnWholePlan reports whether every child of the epic's plan blocks the check.
func (f *Flow) waitsOnWholePlan(ctx context.Context, epicID, checkID string) (bool, error) {
	children, err := f.storage.Repo.ListEpicPlanChildren(ctx, epicID)
	if err != nil {
		return false, fmt.Errorf("list plan children: %w", err)
	}
	blockedBy, _, err := f.storage.ListBacklogItemDependencies(ctx, checkID)
	if err != nil {
		return false, fmt.Errorf("list integration child dependencies: %w", err)
	}
	blockers := make(map[string]bool, len(blockedBy))
	for _, ref := range blockedBy {
		blockers[ref.ItemID] = true
	}
	return !slices.ContainsFunc(children, func(c backlogdto.BacklogItemData) bool { return !blockers[c.ID] }), nil
}

// retireIntegration stops and archives a superseded check that had not finished.
func (f *Flow) retireIntegration(ctx context.Context, check *backlogdto.BacklogItemData) error {
	if st := domain.BacklogStatus(check.Status); st == domain.BacklogStatusDone || st == domain.BacklogStatusArchived {
		return nil
	}
	f.ports.StopSessions(ctx, check.ID)
	if _, err := f.storage.GatedArchive(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerEpicIntegrationSuperseded, ItemID: check.ID, TriggeredBy: instance.TriggeredBySystem,
	}); err != nil {
		return fmt.Errorf("archive superseded integration child %s: %w", check.ID, err)
	}
	return nil
}
