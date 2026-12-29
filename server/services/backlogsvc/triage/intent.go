package triage

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlogaux"
	"github.com/tstapler/stapler-squad/session/headless"
)

// backlogIntentCallBudget bounds ParseBacklogItemIntent's headless call. This
// is a synchronous, foreground call the omnibar's review UI awaits with a
// spinner (unlike TriggerTriage's multi-hour backstop for a backgrounded,
// multi-subagent research run) — a WorkDir-less single-shot text call that
// should return in seconds; bounded generously to absorb cold-start/backoff.
const backlogIntentCallBudget = 90 * time.Second

// maxKnownRepoPaths caps how many known repos are sent to the LLM; typical
// installs have a handful, so this only bounds pathological prompt growth.
const maxKnownRepoPaths = 20

// maxKnownRepoPathLen drops absurd entries rather than spending prompt tokens on them.
const maxKnownRepoPathLen = 4096

// cleanKnownRepoPaths trims, dedupes and caps the client-supplied list,
// dropping blanks, over-long entries and any containing control characters
// (they are interpolated one-per-line into the LLM prompt), preserving order.
func cleanKnownRepoPaths(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" || len(p) > maxKnownRepoPathLen || strings.ContainsFunc(p, unicode.IsControl) {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
		if len(out) == maxKnownRepoPaths {
			break
		}
	}
	return out
}

// ParseBacklogItemIntent runs a free-text message through an LLM to produce a
// review draft. Best-effort like MaybeTriggerTriage: failures never return a
// Connect error — the response's error field signals a fallback to
// CreateBacklogItemFromChat.
// +api: backlog:parse-item-intent
func (h *TriageHandlers) ParseBacklogItemIntent(
	ctx context.Context,
	req *connect.Request[sessionv1.ParseBacklogItemIntentRequest],
) (*connect.Response[sessionv1.ParseBacklogItemIntentResponse], error) {
	message := strings.TrimSpace(req.Msg.Message)
	if message == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("message is required"))
	}
	if h.headlessPool == nil {
		return parseIntentFailure("LLM parsing is unavailable in this deployment"), nil
	}

	knownRepoPaths := cleanKnownRepoPaths(req.Msg.KnownRepoPaths)

	callCtx, cancel := context.WithTimeout(ctx, backlogIntentCallBudget)
	defer cancel()

	raw, callErr := h.headlessPool.CallBlocking(callCtx,
		headless.FeatureKeyBacklogIntentParse,
		backlogaux.BuildBacklogIntentSystemPrompt(),
		backlogaux.BuildBacklogIntentUserPrompt(message, strings.TrimSpace(req.Msg.RepoPath), knownRepoPaths),
		headless.CallOptions{FreshSession: true},
		headless.DiscardCost,
	)
	if callErr != nil {
		log.WarningLog().Printf("[ParseBacklogItemIntent] headless call failed: %v", callErr)
		return parseIntentFailure("couldn't parse this into a structured item"), nil
	}

	draft, parseErr := backlogaux.ParseBacklogItemIntentDraft(raw)
	if parseErr != nil {
		log.WarningLog().Printf("[ParseBacklogItemIntent] parse failed: %v", parseErr)
		return parseIntentFailure("couldn't parse this into a structured item"), nil
	}

	// Server-side guard: only an exact member of the supplied list survives.
	suggested := strings.TrimSpace(draft.SuggestedRepoPath)
	if !slices.Contains(knownRepoPaths, suggested) {
		suggested = ""
	}

	return connect.NewResponse(&sessionv1.ParseBacklogItemIntentResponse{
		Draft: &sessionv1.ParsedBacklogItemDraft{
			Title:              draft.Title,
			Description:        draft.Description,
			AcceptanceCriteria: draft.AcceptanceCriteria,
			Confidence:         float32(draft.Confidence),
			SuggestedRepoPath:  suggested,
		},
	}), nil
}

// parseIntentFailure builds the best-effort failure response — draft empty,
// error set — so the caller falls back to CreateBacklogItemFromChat instead
// of losing the user's typed text.
func parseIntentFailure(msg string) *connect.Response[sessionv1.ParseBacklogItemIntentResponse] {
	return connect.NewResponse(&sessionv1.ParseBacklogItemIntentResponse{Error: msg})
}
