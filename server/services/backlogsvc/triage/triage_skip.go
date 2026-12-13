package triage

// triage_skip.go — cost-reduction policy for automatic triage: which model a
// triage call runs on, and when an automatic trigger is skipped instead of spending an
// agentic call. Manual TriggerTriage (incl. feedback refine) never consults the skip rules.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
)

const triageGateNoteAuthor = "Triage gate"

// resolveTriageModel returns the concrete model for a triage call. A model pinned by the
// pipeline mode always wins; otherwise the configured triage default applies, but only for
// the claude program (a non-claude executor would receive a Claude model ID). A configured
// default that fails to resolve falls back to the built-in default; a failed pipeline pin
// resolves to "" (account default), as before.
func resolveTriageModel(cfg *config.Config, families map[string]string, program, pinnedModel string) string {
	if pinnedModel != "" {
		resolved, err := session.ResolveModel(families, pinnedModel)
		if err != nil {
			log.Warn("[PipelineEngine] failed to resolve triage model family alias, using empty model", "model", pinnedModel, "err", err)
			return ""
		}
		return resolved
	}
	if program != "" && program != "claude" {
		return ""
	}
	configured := cfg.HeadlessTriageModelOrDefault()
	if configured == "" {
		return ""
	}
	resolved, err := session.ResolveModel(families, configured)
	if err != nil {
		log.Warn("[TriggerTriage] configured headless_triage_model unresolvable, using built-in default", "model", configured, "err", err)
		resolved, err = session.ResolveModel(families, config.DefaultHeadlessTriageModel)
		if err != nil {
			return ""
		}
	}
	return resolved
}

// triageInputHash fingerprints the content triage reasons about: title, description and AC
// text only. AC index/status/notes are excluded — they mutate during work and would make
// the hash unstable.
func triageInputHash(title, description string, criteria []domain.AcCriterion) string {
	h := sha256.New()
	h.Write([]byte(title))
	h.Write([]byte{0})
	h.Write([]byte(description))
	for _, c := range criteria {
		h.Write([]byte{0})
		h.Write([]byte(c.Text))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func itemTriageInputHash(item *backlogdto.BacklogItemData) string {
	criteria, _ := item.AcceptanceCriteria.Parse()
	return triageInputHash(item.Title, item.Description, criteria)
}

// NewItemTriageSkipReason returns why a freshly created item needs no triage call ("" = run):
// it already carries acceptance criteria or an approved plan.
func NewItemTriageSkipReason(item *backlogdto.BacklogItemData) string {
	if item.ItemType == epicplan.ItemTypeEpic {
		return "" // an epic always runs its planner, whatever criteria it already carries
	}
	if criteria, _ := item.AcceptanceCriteria.Parse(); len(criteria) > 0 {
		return "item already has acceptance criteria"
	}
	if item.PlanApproved {
		return "item already has an approved plan"
	}
	return ""
}

// UnchangedRetriageSkipReason returns why re-triaging is pointless ("" = run): the last
// completed triage result was produced from input identical to the item's current content.
func UnchangedRetriageSkipReason(item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) string {
	if item.ItemType == epicplan.ItemTypeEpic && item.PlanValidatedVersion != item.PlanVersion {
		return "" // a re-plan changes nothing in the item's text but still needs its planner run
	}
	prior, ok := findPriorTriageResult(sessions)
	if !ok || prior.InputHash == "" || prior.InputHash != itemTriageInputHash(item) {
		return ""
	}
	return "title, description and criteria are unchanged since the last completed triage"
}

// IsRetriagePointless implements session.TriageRespawner (crossing the
// session/server-services package boundary the same way IsTriageLive does):
// it reports whether itemID would hit UnchangedRetriageSkipReason right now,
// so session.BacklogLifecycleListener's orphaned-triage reconciler can treat it
// as a deterministic dead end — see TriageRespawner's doc comment for why that
// matters. Best-effort: a lookup failure returns false (not pointless) rather
// than block the retry, matching this file's other skip checks' fail-open style.
func (h *TriageHandlers) IsRetriagePointless(ctx context.Context, itemID string) bool {
	if h.storage == nil {
		return false
	}
	item, err := h.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return false
	}
	sessions, err := h.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		return false
	}
	return UnchangedRetriageSkipReason(item, sessions) != ""
}

// RecordTriageSkip makes a skip visible on the item (activity note) and in the log.
// Idempotent: the orphan sweeper can re-reach the same skip every tick, so an identical
// latest gate note is not repeated.
func (h *TriageHandlers) RecordTriageSkip(ctx context.Context, itemID, reason string) {
	log.Info("[TriageGate] triage skipped", "item", itemID, "reason", reason)
	msg := "Triage skipped: " + reason + ". Trigger triage manually to override."
	if notes, err := h.storage.ListActivityNotesForItem(ctx, itemID); err == nil {
		for i := len(notes) - 1; i >= 0; i-- {
			if notes[i].AuthorSessionTitle == triageGateNoteAuthor {
				if notes[i].Message == msg {
					return
				}
				break
			}
		}
	}
	if err := h.storage.AppendActivityNote(ctx, itemID, "", triageGateNoteAuthor, msg); err != nil {
		log.Warn("[TriageGate] failed to record skip note", "item", itemID, "error", err)
	}
}

// triageResultInputHash hashes the item as it will look once result's criteria are applied,
// so a later automatic retriage of the unmodified item matches.
func triageResultInputHash(item *backlogdto.BacklogItemData, result *pipeline.HeadlessTriageResult) string {
	criteria := result.AcceptanceCriteria
	if len(criteria) == 0 {
		criteria, _ = item.AcceptanceCriteria.Parse()
	}
	return triageInputHash(item.Title, item.Description, criteria)
}
