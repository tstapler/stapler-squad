package backlogstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/backlogitem"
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

// CountEpicChildrenInProgress counts the epic's children currently in_progress: the quantity the
// per-epic concurrency cap limits.
func (b *Backlog) CountEpicChildrenInProgress(ctx context.Context, epicID string) (int, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return 0, fmt.Errorf("parse epic id: %w", err)
	}
	n, err := b.client.BacklogItem.Query().
		Where(backlogitem.ParentID(id), backlogitem.Status(string(domain.BacklogStatusInProgress))).
		Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count in-progress epic children: %w", err)
	}
	return n, nil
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
