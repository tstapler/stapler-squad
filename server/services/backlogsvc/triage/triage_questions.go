package triage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// askTriageQuestions files the triage result's questions as one ask. Whatever does not
// make it into a new ask is appended to the result's suggestions so it is not lost.
// It reports whether the result changed and needs to be saved again.
func (h *TriageHandlers) askTriageQuestions(ctx context.Context, itemID string, result *pipeline.HeadlessTriageResult) bool {
	if len(result.Questions) == 0 {
		return false
	}
	var questions []domain.AskQuestion
	if err := json.Unmarshal(result.Questions, &questions); err != nil {
		log.Warn("[TriggerTriage] unreadable triage questions", "item", itemID, "error", err)
		return false
	}
	asked, err := h.createTriageAsk(ctx, itemID, questions)
	if err != nil {
		log.Warn("[TriggerTriage] could not ask the owner the triage questions", "item", itemID, "error", err)
	}
	changed := false
	for i, q := range questions {
		if !slices.Contains(asked, i) && q.Prompt != "" {
			result.Suggestions = append(result.Suggestions, pipeline.TriageSuggestion{Text: q.Prompt, Rationale: "question"})
			changed = true
		}
	}
	return changed
}

// createTriageAsk returns the indexes of the questions that went into a new ask. Invalid
// questions are left out one by one, as are ones the owner already answered on the item.
func (h *TriageHandlers) createTriageAsk(ctx context.Context, itemID string, questions []domain.AskQuestion) ([]int, error) {
	if !h.cfg.AskOwner(config.AskOwnerStageTool) {
		return nil, nil
	}
	// Reloaded after the status transition: a disposition's stale check hashes the status.
	item, err := h.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("load item: %w", err)
	}
	spec := domain.AskSpec{ItemID: item.ID, Title: triageAskTitle(item)}
	targets := map[string]domain.AskTarget{}
	var picked []int
	for i, q := range questions {
		if len(picked) == domain.MaxAskQuestions {
			break
		}
		next, target, err := h.addTriageQuestion(item, spec, q, fmt.Sprintf("q%d", i+1))
		if err != nil {
			log.Warn("[TriggerTriage] dropped a triage question", "item", itemID, "index", i, "error", err)
			continue
		}
		spec = next
		if target != nil {
			targets[spec.Questions[len(spec.Questions)-1].ID] = *target
		}
		picked = append(picked, i)
	}

	for len(spec.Questions) > 0 {
		withTargets, err := spec.WithTargets(targets)
		if err != nil {
			return nil, fmt.Errorf("attach targets: %w", err)
		}
		_, created, err := h.storage.CreateAsk(ctx, domain.CreateAskInput{Spec: withTargets})
		var repeated *domain.AskRepeatedError
		switch {
		case errors.As(err, &repeated):
			kept := spec.Questions[:0:0]
			var keptPicked []int
			for i, q := range spec.Questions {
				if slices.Contains(repeated.IDs, q.ID) {
					delete(targets, q.ID)
					continue
				}
				kept = append(kept, q)
				keptPicked = append(keptPicked, picked[i])
			}
			if len(kept) == len(spec.Questions) {
				return nil, fmt.Errorf("create ask: %w", err)
			}
			spec.Questions, picked = kept, keptPicked
		case err != nil:
			return nil, fmt.Errorf("create ask: %w", err)
		case !created: // an ask is already open on the item; ours were not added to it
			return nil, nil
		default:
			return picked, nil
		}
	}
	return nil, nil
}

// addTriageQuestion returns spec with q appended, and the target its effect applies to.
func (h *TriageHandlers) addTriageQuestion(item *backlogdto.BacklogItemData, spec domain.AskSpec, q domain.AskQuestion, id string) (domain.AskSpec, *domain.AskTarget, error) {
	q.ID, q.Target = id, nil
	if q.Kind.HasServerChoices() {
		if !h.cfg.AskOwner(config.AskOwnerStageEffects) {
			return spec, nil, fmt.Errorf("kind %s needs %s", q.Kind, config.AskOwnerStageEffects)
		}
		q.Options = nil
	}
	in := spec
	in.Questions = append(slices.Clone(spec.Questions), q)
	next, err := domain.NewAskSpec(in)
	if err != nil {
		return spec, nil, fmt.Errorf("invalid question: %w", err)
	}
	if !q.Kind.HasServerChoices() {
		return next, nil, nil
	}
	hash, err := pipeline.AskTargetHash(item, q)
	if err != nil {
		return spec, nil, fmt.Errorf("nothing to decide: %w", err)
	}
	return next, &domain.AskTarget{ItemID: item.ID, Criterion: q.Criterion, Hash: hash}, nil
}

// triageAskTitle stays within the ask's 200-byte title limit and never starts with a marker.
func triageAskTitle(item *backlogdto.BacklogItemData) string {
	title := "Triage questions: " + item.Title
	if len(title) > 200 {
		title = strings.ToValidUTF8(title[:200], "")
	}
	return title
}
