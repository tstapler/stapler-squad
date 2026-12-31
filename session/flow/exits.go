package flow

import (
	"context"
	"slices"
	"strings"
)

// DrillExitPrefix starts every exit drill key: session.end_reason.<role>.<reason>.
const DrillExitPrefix = "session.end_reason."

// DrillExit is the key for the items with a session of role that ended for reason.
func DrillExit(role, reason string) DrillKey {
	return DrillKey(DrillExitPrefix + role + "." + reason)
}

// SessionExit is one ended item session: who it belonged to, its role and why it ended.
type SessionExit struct {
	ItemID    ItemID
	Role      string
	EndReason string
}

// ExitSource reads the item sessions that ended inside a window. It is
// optional: a nil Sources.Exits leaves the exits section empty.
type ExitSource interface {
	Exits(ctx context.Context, w FlowWindow) ([]SessionExit, error)
}

// ExitBreakdownRow counts the sessions of one role that ended for one reason.
type ExitBreakdownRow struct {
	Role      string
	EndReason string
	Count     int
	// ItemCount is the distinct items behind Count: what Drill lists.
	ItemCount int
	Drill     DrillKey
}

// ExitsSection breaks session exits down by role and end_reason.
type ExitsSection struct {
	Meta  SectionMeta
	Total int
	// Unclassified counts exits whose end_reason is blank or "unknown".
	Unclassified int
	Rows         []ExitBreakdownRow
}

func (r *run) loadExits() ([]SessionExit, error) {
	return r.exits.get(func() ([]SessionExit, error) {
		if r.a.src.Exits == nil {
			return nil, nil
		}
		all, err := r.a.src.Exits.Exits(r.ctx, r.w)
		if err != nil {
			return nil, wrapRead("session exits", err)
		}
		return all, nil
	})
}

// normalizeEndReason maps a blank reason to "unknown" so a row is never unlabeled.
func normalizeEndReason(reason string) string {
	if reason == "" {
		return "unknown"
	}
	return reason
}

func (r *run) exitsSection(s *ExitsSection) error {
	all, err := r.loadExits()
	if err != nil {
		return err
	}
	type key struct{ role, reason string }
	counts := map[key]int{}
	items := map[key]map[ItemID]struct{}{}
	for _, e := range all {
		reason := normalizeEndReason(e.EndReason)
		k := key{e.Role, reason}
		counts[k]++
		if items[k] == nil {
			items[k] = map[ItemID]struct{}{}
		}
		items[k][e.ItemID] = struct{}{}
		if reason == "unknown" {
			s.Unclassified++
		}
	}
	s.Total = len(all)
	for k, n := range counts {
		s.Rows = append(s.Rows, ExitBreakdownRow{Role: k.role, EndReason: k.reason, Count: n, ItemCount: len(items[k]), Drill: DrillExit(k.role, k.reason)})
	}
	slices.SortFunc(s.Rows, func(a, b ExitBreakdownRow) int {
		if c := strings.Compare(a.Role, b.Role); c != 0 {
			return c
		}
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.EndReason, b.EndReason)
	})
	if len(all) == 0 {
		s.Meta.Status = SectionEmpty
	}
	return nil
}

func (r *run) exitDrill(sets DrillSets) error {
	all, err := r.loadExits()
	if err != nil {
		return err
	}
	byKey := map[DrillKey]map[ItemID]struct{}{}
	for _, e := range all {
		k := DrillExit(e.Role, normalizeEndReason(e.EndReason))
		if byKey[k] == nil {
			byKey[k] = map[ItemID]struct{}{}
		}
		byKey[k][e.ItemID] = struct{}{}
	}
	for k, set := range byKey {
		sets[k] = sortedItems(set)
	}
	return nil
}
