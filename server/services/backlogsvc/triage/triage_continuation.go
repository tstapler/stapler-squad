package triage

import (
	"context"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/headless"
)

// continuationBudget bounds the single inline continuation call.
const continuationBudget = 8 * time.Minute

const continuationSuffix = `

---
CONTINUATION: your previous attempt ended with a status update ("waiting for agents") instead of the final JSON object, so its background work was lost. This is a fresh call. Do NOT launch any subagents or background tasks and do NOT wait for anything. Use only what is already on disk in the working directory and the item above, do any remaining analysis yourself, and output ONLY the final JSON object now.`

// isMidTaskStatus reports whether raw has no JSON object at all, i.e. the model ended
// its turn on a status line rather than the result.
func isMidTaskStatus(raw string) bool {
	return !strings.Contains(raw, "{")
}

// continueTriageAfterStatus makes one follow-up call after a "Waiting..." end of turn, returning
// its raw output (the original on error), its cost and whether that cost is known.
func (h *TriageHandlers) continueTriageAfterStatus(caller headless.PoolClient, itemID, prompt, model, workDir, priorRaw string) (raw string, cost float64, priced bool) {
	priced = true // stays true when no call runs, so nothing was spent
	ctx, cancel := context.WithTimeout(h.shutdownCtx, continuationBudget)
	defer cancel()
	raw, err := caller.CallBlocking(ctx, headless.FeatureKeyTriage, headless.HeadlessTriageSystemPrompt(),
		prompt+continuationSuffix,
		headless.CallOptions{WorkDir: workDir, Model: model, FreshSession: true},
		func(usd float64, ok bool) { cost, priced = usd, ok })
	if err != nil {
		log.Warn("[TriggerTriage] continuation call failed", "item", itemID, "error", err)
		return priorRaw, cost, priced
	}
	log.Info("[TriggerTriage] continuation call after mid-task status", "item", itemID, "rawLen", len(raw))
	return raw, cost, priced
}
