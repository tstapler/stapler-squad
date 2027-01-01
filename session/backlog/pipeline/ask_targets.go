package pipeline

import (
	"errors"
	"fmt"
	"os"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// AskTargets pins every waive, plan and disposition question in spec to item as it is now.
func AskTargets(item *backlogdto.BacklogItemData, spec domain.AskSpec) (domain.AskSpec, error) {
	targets := map[string]domain.AskTarget{}
	for _, q := range spec.Questions {
		if !q.Kind.HasServerChoices() {
			continue
		}
		hash, err := AskTargetHash(item, q)
		if err != nil {
			return spec, fmt.Errorf("question %q: %w", q.ID, err)
		}
		targets[q.ID] = domain.AskTarget{ItemID: spec.ItemID, Criterion: q.Criterion, Hash: hash}
	}
	return spec.WithTargets(targets)
}

// AskTargetHash refuses an effect question that has nothing left to decide, and
// otherwise returns the hash re-checked when the answer is applied.
func AskTargetHash(item *backlogdto.BacklogItemData, q domain.AskQuestion) (string, error) {
	if status := domain.BacklogStatus(item.Status); status == domain.BacklogStatusDone || status == domain.BacklogStatusArchived {
		return "", fmt.Errorf("the item is already %s", status)
	}
	switch q.Kind {
	case domain.AskKindWaiveCriterion:
		return waiveTargetHash(item, *q.Criterion)
	case domain.AskKindPlanReview:
		if item.PlanApproved {
			return "", errors.New("the plan is already approved")
		}
		if item.PlanArtifactsPath == "" {
			return "", errors.New("the item has no plan to review")
		}
		if !PlanArtifactsDirAllowed(item.PlanArtifactsPath, item.RepoPath) {
			return "", errors.New("the item's plan path is outside the allowed directories")
		}
		return domain.PlanContentHash(os.DirFS(item.PlanArtifactsPath))
	default:
		return domain.ItemStatusHash(item.Status), nil
	}
}

func waiveTargetHash(item *backlogdto.BacklogItemData, index int) (string, error) {
	criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	if err != nil {
		return "", fmt.Errorf("unreadable acceptance criteria: %w", err)
	}
	pos := domain.AcPosition(criteria, index)
	if pos < 0 {
		return "", fmt.Errorf("criterion %d is not on this item (it has %d)", index, len(criteria))
	}
	c := criteria[pos]
	switch {
	case c.Status == domain.AcStatusDone || c.Status == domain.AcStatusWaived:
		return "", fmt.Errorf("criterion %d is already %s; nothing to waive", index, c.Status)
	case c.IsOwnerKept():
		return "", fmt.Errorf("the owner already chose to keep criterion %d; meet it", index)
	}
	return domain.CriterionTextHash(c.Text), nil
}
