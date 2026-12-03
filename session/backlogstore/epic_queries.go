package backlogstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/backlogitem"
	"github.com/tstapler/stapler-squad/session/ent/backlogitemdependency"
	"github.com/tstapler/stapler-squad/session/epicplan"
)

// applyParentFilter narrows q to an epic's children; "" and a malformed ID leave a bad value
// matching nothing rather than everything.
func applyParentFilter(q *ent.BacklogItemQuery, parentID string) *ent.BacklogItemQuery {
	if parentID == "" {
		return q
	}
	id, err := uuid.Parse(parentID)
	if err != nil {
		return q.Where(backlogitem.IDIn()) // IN () matches nothing
	}
	return q.Where(backlogitem.ParentID(id))
}

// applyEpicCreateFields copies the epic-decomposition columns of data onto a create builder.
// A non-empty ParentID or DiscoveredFromItemID that is not a UUID is an error, never silently dropped.
func applyEpicCreateFields(c *ent.BacklogItemCreate, data backlogdto.BacklogItemData) error {
	c.SetItemType(data.ItemType).
		SetItemSubtype(data.ItemSubtype).
		SetFileBoundaries(epicplan.NormalizeBoundaries(data.FileBoundaries)).
		SetEpicConcurrencyCap(data.EpicConcurrencyCap).
		SetEpicBudgetTokens(data.EpicBudgetTokens)
	if data.PlanVersion > 0 {
		c.SetPlanVersion(data.PlanVersion)
	}
	if data.ParentID != "" {
		id, err := uuid.Parse(data.ParentID)
		if err != nil {
			return fmt.Errorf("parent_id %q is not a valid id: %w", data.ParentID, err)
		}
		c.SetParentID(id)
	}
	if data.DiscoveredFromItemID != "" {
		id, err := uuid.Parse(data.DiscoveredFromItemID)
		if err != nil {
			return fmt.Errorf("discovered_from_item_id %q is not a valid id: %w", data.DiscoveredFromItemID, err)
		}
		c.SetDiscoveredFromItemID(id)
	}
	return nil
}

// ListEpicChildren returns every child of the epic, integration child included, oldest first.
func (b *Backlog) ListEpicChildren(ctx context.Context, epicID string) ([]backlogdto.BacklogItemData, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return nil, fmt.Errorf("parse epic id: %w", err)
	}
	// An integration child created before parent_id was set on it is found through the epic's link.
	match := backlogitem.ParentID(id)
	if epic, getErr := b.client.BacklogItem.Get(ctx, id); getErr == nil && epic.IntegrationChildID != nil {
		match = backlogitem.Or(match, backlogitem.ID(*epic.IntegrationChildID))
	}
	rows, err := b.client.BacklogItem.Query().
		Where(match).
		Order(ent.Asc(backlogitem.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list epic children: %w", err)
	}
	out := make([]backlogdto.BacklogItemData, len(rows))
	for i, r := range rows {
		out[i] = BacklogItemToData(r)
	}
	return out, nil
}

// epicActiveStatuses are the statuses in which a child's session may still be changing files.
var epicActiveStatuses = []string{
	string(domain.BacklogStatusInProgress),
	string(domain.BacklogStatusReview),
	string(domain.BacklogStatusPRPending),
}

// ListOpenEpics returns every epic that is neither done nor archived.
func (b *Backlog) ListOpenEpics(ctx context.Context) ([]backlogdto.BacklogItemData, error) {
	rows, err := b.client.BacklogItem.Query().
		Where(backlogitem.ItemType(epicplan.ItemTypeEpic),
			backlogitem.StatusNotIn(string(domain.BacklogStatusDone), string(domain.BacklogStatusArchived))).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list open epics: %w", err)
	}
	return itemsToData(rows), nil
}

// ListEpicPlanChildren returns the children that make up the epic's plan: no integration child,
// and no child that was archived without ever passing.
func (b *Backlog) ListEpicPlanChildren(ctx context.Context, epicID string) ([]backlogdto.BacklogItemData, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return nil, fmt.Errorf("parse epic id: %w", err)
	}
	rows, err := b.epicPlanRows(ctx, id)
	if err != nil {
		return nil, err
	}
	return itemsToData(rows), nil
}

func (b *Backlog) epicPlanRows(ctx context.Context, epicID uuid.UUID) ([]*ent.BacklogItem, error) {
	rows, err := b.client.BacklogItem.Query().
		Where(backlogitem.ParentID(epicID), backlogitem.IsIntegrationChild(false)).
		Order(ent.Asc(backlogitem.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list epic plan children: %w", err)
	}
	out := rows[:0]
	for _, r := range rows {
		if r.Status == string(domain.BacklogStatusArchived) {
			passed, passErr := integrationChildPassed(ctx, b.client.BacklogStatusEvent, r)
			if passErr != nil {
				return nil, passErr
			}
			if !passed {
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func itemsToData(rows []*ent.BacklogItem) []backlogdto.BacklogItemData {
	out := make([]backlogdto.BacklogItemData, len(rows))
	for i, r := range rows {
		out[i] = BacklogItemToData(r)
	}
	return out
}

// InvalidateEpicPlan marks the epic's plan unvalidated and unapproved, so none of its children
// dispatch until a planner run validates it again and the owner re-approves it.
func (b *Backlog) InvalidateEpicPlan(ctx context.Context, epicID string) error {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return fmt.Errorf("parse epic id: %w", err)
	}
	if _, err := b.client.BacklogItem.Update().
		Where(backlogitem.ID(id), backlogitem.ItemType(epicplan.ItemTypeEpic)).
		SetPlanValidatedVersion(0).
		SetPlanApproved(false).
		ClearPlanApprovedAt().
		Save(ctx); err != nil {
		return fmt.Errorf("invalidate epic plan: %w", err)
	}
	return nil
}

// SetEpicPlanValidated records that plan_version version passed validation. ok is false when the
// epic has since been re-planned.
func (b *Backlog) SetEpicPlanValidated(ctx context.Context, epicID string, version int) (ok bool, err error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return false, fmt.Errorf("parse epic id: %w", err)
	}
	n, err := b.client.BacklogItem.Update().
		Where(backlogitem.ID(id), backlogitem.PlanVersion(version)).
		SetPlanValidatedVersion(version).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("record validated plan: %w", err)
	}
	return n > 0, nil
}

// DetachIntegrationChild unlinks childID as the epic's integration child so a fresh one can be
// created. It is a compare-and-swap: ok is false when the epic no longer points at childID.
func (b *Backlog) DetachIntegrationChild(ctx context.Context, epicID, childID string) (ok bool, err error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return false, fmt.Errorf("parse epic id: %w", err)
	}
	child, err := uuid.Parse(childID)
	if err != nil {
		return false, fmt.Errorf("parse integration child id: %w", err)
	}
	n, err := b.client.BacklogItem.Update().
		Where(backlogitem.ID(id), backlogitem.IntegrationChildID(child)).
		ClearIntegrationChildID().
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("detach integration child: %w", err)
	}
	return n > 0, nil
}

// CheckEpicDoneGate reports why the item cannot be marked done yet (nil when it can).
func (b *Backlog) CheckEpicDoneGate(ctx context.Context, epicID string) error {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return fmt.Errorf("parse epic id: %w", err)
	}
	epic, err := b.client.BacklogItem.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("load epic: %w", err)
	}
	return b.integrationGate(ctx, epic)
}

// epicDoneGate fails closed: an epic closes only on a validated plan whose every child is done
// and was a blocker of the integration child that passed.
func (b *Backlog) epicDoneGate(ctx context.Context, epic *ent.BacklogItem) error {
	pending := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{backlogdto.ErrIntegrationCheckPending}, args...)...)
	}
	if epic.PlanValidatedVersion != epic.PlanVersion {
		return pending("plan_version %d of epic %s has not been validated", epic.PlanVersion, epic.ID)
	}
	if epic.IntegrationChildID == nil {
		return pending("epic %s has no integration child", epic.ID)
	}
	child, err := b.client.BacklogItem.Get(ctx, *epic.IntegrationChildID)
	if ent.IsNotFound(err) {
		return pending("the integration child of epic %s was deleted", epic.ID)
	}
	if err != nil {
		return fmt.Errorf("check integration child of %s: %w", epic.ID, err)
	}
	passed, err := integrationChildPassed(ctx, b.client.BacklogStatusEvent, child)
	if err != nil {
		return fmt.Errorf("check integration child of %s: %w", epic.ID, err)
	}
	if !passed {
		return pending("integration child %s is %s", child.ID, child.Status)
	}
	return b.epicChildrenCovered(ctx, epic.ID, child.ID, pending)
}

func (b *Backlog) epicChildrenCovered(ctx context.Context, epicID, integrationID uuid.UUID, pending func(string, ...any) error) error {
	rows, err := b.epicPlanRows(ctx, epicID)
	if err != nil {
		return err
	}
	edges, err := b.client.BacklogItemDependency.Query().Where(backlogitemdependency.BlockedID(integrationID)).All(ctx)
	if err != nil {
		return fmt.Errorf("list integration child dependencies: %w", err)
	}
	covered := make(map[uuid.UUID]bool, len(edges))
	for _, e := range edges {
		covered[e.BlockerID] = true
	}
	for _, r := range rows {
		if r.Status != string(domain.BacklogStatusDone) && r.Status != string(domain.BacklogStatusArchived) {
			return pending("child %s is %s", r.ID, r.Status)
		}
		if !covered[r.ID] {
			return pending("child %s was added after the integration check", r.ID)
		}
	}
	return nil
}

// ListEpicActiveSiblings returns the epic's children whose work may still touch files
// (in_progress, review, pr_pending), excluding excludeID.
func (b *Backlog) ListEpicActiveSiblings(ctx context.Context, epicID, excludeID string) ([]backlogdto.BacklogItemData, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return nil, fmt.Errorf("parse epic id: %w", err)
	}
	q := b.client.BacklogItem.Query().Where(backlogitem.ParentID(id), backlogitem.StatusIn(epicActiveStatuses...))
	if ex, parseErr := uuid.Parse(excludeID); parseErr == nil {
		q = q.Where(backlogitem.IDNEQ(ex))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active epic siblings: %w", err)
	}
	out := make([]backlogdto.BacklogItemData, len(rows))
	for i, r := range rows {
		out[i] = BacklogItemToData(r)
	}
	return out, nil
}

// SetNeedsSplit flags (or clears) the child's needs_split marker. It reports whether the value
// changed, so a caller triggers the re-plan only once per child.
func (b *Backlog) SetNeedsSplit(ctx context.Context, itemID string, value bool) (changed bool, err error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return false, fmt.Errorf("parse item id: %w", err)
	}
	n, err := b.client.BacklogItem.Update().
		Where(backlogitem.ID(id), backlogitem.NeedsSplitNEQ(value)).
		SetNeedsSplit(value).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("set needs_split: %w", err)
	}
	return n > 0, nil
}

// RecordReplan atomically bumps the epic's plan_version from expectedVersion and stores the new
// log. It returns the new version, or ok=false when another re-plan won the compare-and-swap.
func (b *Backlog) RecordReplan(ctx context.Context, epicID string, expectedVersion int, newLogJSON string) (newVersion int, ok bool, err error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return 0, false, fmt.Errorf("parse epic id: %w", err)
	}
	n, err := b.client.BacklogItem.Update().
		Where(backlogitem.ID(id), backlogitem.PlanVersion(expectedVersion)).
		SetPlanVersion(expectedVersion + 1).
		SetPlanLog(newLogJSON).
		SetPlanApproved(false).
		ClearPlanApprovedAt().
		Save(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("record re-plan: %w", err)
	}
	if n == 0 {
		return 0, false, nil
	}
	return expectedVersion + 1, true, nil
}

// SetEpicTokenUsage records the epic's total token consumption across its children. It is a
// set, not an add, so recomputing the total on every sweep stays idempotent.
func (b *Backlog) SetEpicTokenUsage(ctx context.Context, epicID string, total int64) error {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return fmt.Errorf("parse epic id: %w", err)
	}
	if _, err := b.client.BacklogItem.Update().Where(backlogitem.ID(id)).SetTokenBudgetUsed(total).Save(ctx); err != nil {
		return fmt.Errorf("set epic token usage: %w", err)
	}
	return nil
}

// SetEpicBudget replaces the epic's token budget.
func (b *Backlog) SetEpicBudget(ctx context.Context, epicID string, budget int64) error {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return fmt.Errorf("parse epic id: %w", err)
	}
	if _, err := b.client.BacklogItem.Update().Where(backlogitem.ID(id)).SetEpicBudgetTokens(budget).Save(ctx); err != nil {
		return fmt.Errorf("set epic budget: %w", err)
	}
	return nil
}
