package flowstore

import (
	"context"

	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/backlogitem"
	"github.com/tstapler/stapler-squad/session/ent/itemsession"
	"github.com/tstapler/stapler-squad/session/flow"
)

var _ flow.ExitSource = (*Reader)(nil)

// Exits returns the item sessions whose ended_at falls inside w, one row per
// session with its role and end_reason. A single range SELECT (ended_at is unindexed) with the
// owning item id eager-loaded, no per-row lookups.
func (r *Reader) Exits(ctx context.Context, w flow.FlowWindow) ([]flow.SessionExit, error) {
	rows, err := r.client.ItemSession.Query().
		Where(
			itemsession.EndedAtGTE(w.Start().UTC().Add(-maxOffsetSkew)),
			itemsession.EndedAtLT(w.End().UTC().Add(maxOffsetSkew)),
		).
		WithBacklogItem(func(q *ent.BacklogItemQuery) { q.Select(backlogitem.FieldID) }).
		All(ctx)
	if err != nil {
		return nil, flowReadErr("session_exits", err)
	}
	out := make([]flow.SessionExit, 0, len(rows))
	for _, row := range rows {
		if row.EndedAt == nil || !w.Contains(*row.EndedAt) {
			continue
		}
		if item := itemOf(row); item != "" {
			out = append(out, flow.SessionExit{ItemID: item, Role: string(row.SessionRole), EndReason: row.EndReason})
		}
	}
	return out, nil
}

func itemOf(row *ent.ItemSession) flow.ItemID {
	if row.Edges.BacklogItem == nil {
		return ""
	}
	return flow.ItemID(row.Edges.BacklogItem.ID.String())
}
