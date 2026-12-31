package backlogkernel

import (
	"fmt"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlogaux"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// cumulativeItemSpendUSD sums EstimatedCostUsd across sessions and counts how
// many of them are unpriced (cost_priced == false). Per Epic 2.5, an unpriced
// session's EstimatedCostUsd is always 0 by construction (never incremented),
// so summing every session's EstimatedCostUsd unconditionally already yields
// the correct known-spend total — unpricedCount exists only so callers can
// surface the gap in a log line rather than silently treating it as "under
// threshold" (Task 4.2.2b).
func cumulativeItemSpendUSD(sessions []backlogdto.ItemSessionSummary) (totalUSD float64, unpricedCount int) {
	for _, is := range sessions {
		totalUSD += is.EstimatedCostUsd
		if !is.CostPriced {
			unpricedCount++
		}
	}
	return totalUSD, unpricedCount
}

// EffectiveBudgetThreshold resolves the soft budget for an item: its own
// threshold wins, otherwise the live global quota.default_cost_budget_threshold_usd
// (read per call so edits apply without restart). nil = off; 0.0 is a valid
// threshold. Resolution lives here so backlogaux.EvaluateBudgetThreshold stays pure.
// Crossing is log-only ([BudgetWarning]); no notification is sent.
func EffectiveBudgetThreshold(itemThresholdUSD *float64) *float64 {
	if itemThresholdUSD != nil {
		return itemThresholdUSD
	}
	return config.LoadConfig().Quota.DefaultCostBudgetThresholdUSD
}

// LogBudgetWarningIfCrossed evaluates the per-item soft budget threshold
// (ADR-003) inline at cost-recording time for a headless triage/review call:
// priorSessions is that item's ItemSession set fetched before this call's own
// row was created/persisted, so priorSessions' cost sum plus callCostUSD is
// the item's new cumulative spend. Purely observational — never blocks,
// retries, or errors the call that triggered it (see EvaluateBudgetThreshold's
// own doc comment).
func LogBudgetWarningIfCrossed(itemID, stage string, thresholdUSD *float64, priorSessions []backlogdto.ItemSessionSummary, callCostUSD float64) {
	thresholdUSD = EffectiveBudgetThreshold(thresholdUSD)
	priorTotal, unpricedCount := cumulativeItemSpendUSD(priorSessions)
	cumulative := priorTotal + callCostUSD
	if !backlogaux.EvaluateBudgetThreshold(itemID, stage, thresholdUSD, cumulative) {
		return
	}
	suffix := ""
	if unpricedCount > 0 {
		suffix = fmt.Sprintf(" (excludes %d unpriced session(s))", unpricedCount)
	}
	log.WarningLog().Printf("[BudgetWarning] item=%s stage=%s threshold=%.2f spent=%.2f%s", itemID, stage, *thresholdUSD, cumulative, suffix)
}
