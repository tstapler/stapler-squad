package steer

import (
	"context"
	"sort"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/prs"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/prset"
)

// PopulatePRCounts fills each stuck row's pr_count / pr_merged_count from the
// item's derived PR set. It is a no-op unless reader:backlog is on, and a failed
// read leaves that row's counts at 0 ("not computed").
func (s *DeliveryHandlers) PopulatePRCounts(ctx context.Context, items []*sessionv1.StuckBacklogItem) {
	if !s.scopeOn() {
		return
	}
	for _, it := range items {
		views, err := s.storage.ItemPRs(ctx, it.ItemId)
		if err != nil {
			log.WarningLog().Printf("[ListStuckBacklogItems] item PR set unreadable for %s: %v", it.ItemId, err)
			continue
		}
		it.PrCount, it.PrMergedCount = countItemPRs(views)
	}
}

// countItemPRs returns the set size and how many of its PRs are merged.
func countItemPRs(views []domain.PRView) (total, merged int32) {
	for _, v := range views {
		total++
		if v.State == domain.PRStateMerged {
			merged++
		}
	}
	return total, merged
}

// PRHolds derives the held lines from the same facts the gate reads: non-terminal PRs
// of the derived set, superseded rounds' non-terminal PRs, a live work session, and a
// live session past the max hold. The client never recomputes a hold.
func (s *DeliveryHandlers) PRHolds(ctx context.Context, item *backlogdto.BacklogItemData, views []domain.PRView) []*sessionv1.PrHold {
	holds := prs.NonTerminalPRHolds(views, "")
	inSet := map[domain.PRRef]bool{}
	for _, v := range views {
		inSet[v.Ref] = true
	}
	sessions, err := s.storage.ListItemSessions(ctx, item.ID)
	if err != nil {
		return holds
	}
	holds = append(holds, s.supersededRoundHolds(ctx, sessions, inSet)...)
	return append(holds, s.liveWorkHolds(ctx, sessions, views)...)
}

// supersededRoundHolds names non-terminal PRs only an earlier round's session links:
// the verdict ignores them but they still hold that round's worktree.
func (s *DeliveryHandlers) supersededRoundHolds(ctx context.Context, sessions []backlogdto.ItemSessionSummary, inSet map[domain.PRRef]bool) []*sessionv1.PrHold {
	var uuids []string
	for _, is := range sessions {
		if is.Role == instance.SessionRoleWork && is.SessionUUID != "" {
			uuids = append(uuids, is.SessionUUID)
		}
	}
	views, err := s.storage.ListSessionPRViewsByUUIDs(ctx, uuids)
	if err != nil {
		return nil
	}
	var holds []*sessionv1.PrHold
	for _, id := range uuids {
		for _, v := range views[id] {
			if !inSet[v.Ref] && !v.Terminal() {
				holds = append(holds, &sessionv1.PrHold{Kind: sessionv1.PrHold_KIND_SUPERSEDED_ROUND, Pr: prs.PRRefToProto(v.Ref), OwnerSessionId: id})
			}
		}
	}
	sort.SliceStable(holds, func(i, j int) bool { return holds[i].OwnerSessionId < holds[j].OwnerSessionId })
	return holds
}

// liveWorkHolds reports SESSION_ACTIVE while the newest work session is live, and
// MAX_HOLD instead once the first merge is older than the max hold.
func (s *DeliveryHandlers) liveWorkHolds(ctx context.Context, sessions []backlogdto.ItemSessionSummary, views []domain.PRView) []*sessionv1.PrHold {
	probe := s.ruleLProbe()
	if probe == nil {
		return nil
	}
	now := time.Now()
	for _, is := range session.NewestWorkSession(sessions) {
		live, err := probe.IsLive(ctx, is.SessionUUID, now)
		if err != nil || !live {
			continue
		}
		kind := sessionv1.PrHold_KIND_SESSION_ACTIVE
		if start := prset.LiveWorkHoldStart(views, time.Time{}); prset.LiveWorkHoldExpired(now, start, prset.LiveWorkMaxHold) {
			kind = sessionv1.PrHold_KIND_MAX_HOLD
		}
		return []*sessionv1.PrHold{{Kind: kind, OwnerSessionId: is.SessionUUID, IdleWindowSeconds: int32(prset.LiveWorkIdleWindow / time.Second)}}
	}
	return nil
}
