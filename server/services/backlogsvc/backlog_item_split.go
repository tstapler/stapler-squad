package backlogsvc

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
)

// splitSiblingLabelPrefix marks a sibling created by splitOversizedItem. Siblings carry
// the full original description, so the text proxy would re-split them forever;
// the label exempts them from the gate.
const splitSiblingLabelPrefix = "split-from:"

func isSplitSibling(item *backlogdto.BacklogItemData) bool {
	for _, l := range item.Labels {
		if strings.HasPrefix(l, splitSiblingLabelPrefix) {
			return true
		}
	}
	return false
}

// alreadySplit reports whether item has an open oversized_scope row, the durable
// idempotency record. An operator resolving the row is the escape hatch to re-triage.
func (s *BacklogService) alreadySplit(ctx context.Context, itemID string) (bool, error) {
	rows, err := s.storage.ListStuckStatesForItem(ctx, itemID)
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if r.Reason == domain.StuckReasonOversizedScope && r.ResolvedAt == nil {
			return true, nil
		}
	}
	return false, nil
}

// partitionACs deals acs round-robin into n groups, renumbered from 0 and reset to
// pending. A group can be empty when n > len(acs).
func partitionACs(acs []domain.AcCriterion, n int) [][]domain.AcCriterion {
	groups := make([][]domain.AcCriterion, n)
	for i, ac := range acs {
		g := i % n
		groups[g] = append(groups[g], domain.AcCriterion{Index: len(groups[g]), Text: ac.Text, Status: domain.AcStatusPending})
	}
	return groups
}

func siblingTitle(original string, k, n int) string {
	return fmt.Sprintf("%s [part %d/%d]", original, k, n)
}

func siblingDescription(item *backlogdto.BacklogItemData, acs []domain.AcCriterion, k, n int, est scopeEstimate) string {
	var b strings.Builder
	b.WriteString(item.Description)
	fmt.Fprintf(&b, "\n\n---\nScope note: split from %q (%s) because its estimated scope (%d lines, %d files, source %s) exceeded the triage diff budget. This is part %d of %d.",
		item.Title, item.ID, est.Lines, est.Files, est.Source, k, n)
	if len(acs) == 0 {
		b.WriteString(" No acceptance criteria were assigned to this part; derive its slice from the original item's description.")
	} else {
		b.WriteString(" This part owns only the acceptance criteria listed on this item; the rest belong to its sibling parts.")
	}
	return b.String()
}

// splitOversizedItem creates n sibling items, parks the original with
// StuckReasonOversizedScope, and notifies the operator. On a partial create failure
// it deletes the siblings it made and leaves the original untouched.
func (s *BacklogService) splitOversizedItem(ctx context.Context, item *backlogdto.BacklogItemData, est scopeEstimate, n int) ([]string, error) {
	acs, parseErr := item.AcceptanceCriteria.Parse()
	if parseErr != nil {
		return nil, fmt.Errorf("parse acceptance criteria: %w", parseErr)
	}
	groups := partitionACs(acs, n)

	ids := make([]string, 0, n)
	rollback := func() {
		// A cancelled request context is the usual cause of a mid-loop failure; deletes must outlive it.
		rctx := context.WithoutCancel(ctx)
		for _, id := range ids {
			if err := s.storage.DeleteBacklogItem(rctx, id); err != nil {
				log.Error("[splitOversizedItem] rollback delete failed; orphaned sibling", "sibling", id, "error", err)
			}
		}
	}
	for i, group := range groups {
		acJSON, err := domain.SerializeAcCriteria(group)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("serialize sibling acceptance criteria: %w", err)
		}
		created, err := s.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
			Title:                  siblingTitle(item.Title, i+1, n),
			Description:            siblingDescription(item, group, i+1, n, est),
			AcceptanceCriteria:     acJSON,
			Priority:               item.Priority,
			Status:                 string(domain.BacklogStatusIdea),
			RepoPath:               item.RepoPath,
			BaseBranch:             item.BaseBranch,
			Category:               item.Category,
			AutoSpawnSession:       item.AutoSpawnSession,
			AutoCreatePR:           item.AutoCreatePR,
			AutoApprovePlan:        item.AutoApprovePlan,
			SkipReviewGate:         item.SkipReviewGate,
			SkipPlanning:           item.SkipPlanning,
			CostBudgetThresholdUsd: item.CostBudgetThresholdUsd,
			ReworkCapOverride:      item.ReworkCapOverride,
			Labels:                 []string{splitSiblingLabelPrefix + item.ID},
		})
		if err != nil {
			rollback()
			return nil, fmt.Errorf("create sibling %d/%d: %w", i+1, n, err)
		}
		ids = append(ids, created.ID)
	}

	if err := s.parkOriginal(ctx, item, est, ids); err != nil {
		rollback()
		return nil, err
	}
	s.notifyOversizedSplit(item, est, ids)
	return ids, nil
}

// parkOriginal writes the oversized_scope row. It is the idempotency record, so a
// failed or not-applied write fails the whole split (siblings are rolled back).
func (s *BacklogService) parkOriginal(ctx context.Context, item *backlogdto.BacklogItemData, est scopeEstimate, siblingIDs []string) error {
	msg := fmt.Sprintf("estimated scope %d lines / %d files (%s) exceeded the triage diff budget; split into %d sibling items: %s. Triage the siblings instead.",
		est.Lines, est.Files, est.Source, len(siblingIDs), strings.Join(siblingIDs, ", "))
	applied, err := s.storage.MarkStuck(ctx, item.ID, domain.StuckReasonOversizedScope, domain.BacklogStatus(item.Status), msg)
	if err != nil {
		return fmt.Errorf("park original: %w", err)
	}
	if !applied {
		return fmt.Errorf("park original: item %s status changed during split", item.ID)
	}
	if _, nerr := s.storage.MarkStuckNotified(ctx, item.ID, domain.StuckReasonOversizedScope); nerr != nil {
		log.Warn("[parkOriginal] MarkStuckNotified failed", "item", item.ID, "error", nerr)
	}
	return nil
}

// notifyOversizedSplit logs and publishes the operator notification (best-effort, like
// notifyReworkCapHit).
func (s *BacklogService) notifyOversizedSplit(item *backlogdto.BacklogItemData, est scopeEstimate, siblingIDs []string) {
	log.Info("[TriggerTriage] split oversized item", "item", item.ID, "siblings", len(siblingIDs),
		"lines", est.Lines, "files", est.Files, "source", est.Source)
	if s.eventBus == nil {
		return
	}
	// item.ID as sessionID keeps the coalescing key distinct per item (see notifyReworkCapHit).
	s.eventBus.Publish(events.NewNotificationEvent(
		item.ID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		notify.DerivePriority(true, true),
		"Backlog item split: scope over budget",
		fmt.Sprintf("%s — estimated scope %d lines / %d files (%s); split into %d sibling items: %s",
			item.Title, est.Lines, est.Files, est.Source, len(siblingIDs), strings.Join(siblingIDs, ", ")),
		map[string]string{"item_id": item.ID, "scope_source": est.Source},
	))
}

// maybeSplitOversized runs the size gate. It reports true when it split the item (the
// caller must not start a triage session), and returns FailedPrecondition when the
// item was already split so AutoRespawnTriage and repeat triggers do not loop.
func (s *BacklogService) maybeSplitOversized(ctx context.Context, item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) (bool, error) {
	if isSplitSibling(item) {
		return false, nil
	}
	already, err := s.alreadySplit(ctx, item.ID)
	if err != nil {
		return false, connect.NewError(connect.CodeInternal, fmt.Errorf("check split state: %w", err))
	}
	if already {
		return false, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("item %s was already split into sibling items; triage the siblings instead", item.ID))
	}
	maxLines, maxFiles := s.triageSplitBudget()
	est := estimateItemScope(item, sessions, git.FileStatsBetween)
	n := siblingCount(est, maxLines, maxFiles)
	if n < 2 {
		return false, nil
	}
	if _, err := s.splitOversizedItem(ctx, item, est, n); err != nil {
		return false, connect.NewError(connect.CodeInternal, fmt.Errorf("split oversized item: %w", err))
	}
	return true, nil
}
