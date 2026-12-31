package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// askOwnerHandlers backs ask_owner. It shares peer-help's gate, flags, wake
// arming and item-link check, and writes the batch through storage.
type askOwnerHandlers struct {
	*peerHelpHandlers
	asks *session.Storage
	// redact scrubs the context before it is stored; nil refuses context.
	redact func(string) string
	// mu spans create, arm and withdraw: otherwise a failing call can withdraw
	// the ask a concurrent retry has just reported as armed.
	mu sync.Mutex
}

func registerAskOwnerTool(s *mcpserver.MCPServer, h *askOwnerHandlers) {
	str := map[string]any{"type": "string"}
	strs := map[string]any{"type": "array", "items": str}
	question := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"id", "kind", "prompt"},
		"properties": map[string]any{
			"id": map[string]any{"type": "string", "description": "Your key for this question, [A-Za-z0-9_-]{1,64}, unique in the ask."},
			"kind": map[string]any{"type": "string", "enum": []domain.AskKind{
				domain.AskKindSingle, domain.AskKindMulti, domain.AskKindText,
				domain.AskKindWaiveCriterion, domain.AskKindPlanReview, domain.AskKindItemDisposition,
			}},
			"prompt":      str,
			"why":         map[string]any{"type": "string", "description": "Why you need the answer."},
			"options":     map[string]any{"type": "array", "items": str, "description": "single and multi only: 2-8 choices."},
			"recommended": map[string]any{"type": "array", "items": str, "description": "Choice value(s) you recommend; several only for multi."},
			"criterion":   map[string]any{"type": "integer", "description": "waive_criterion only: the criterion's index as get_backlog_item shows it."},
			"evidence":    str,
		},
	}
	s.AddTool(mcpgo.NewTool(mcpkit.ToolAskOwner,
		mcpgo.WithDescription("Ask the OWNER up to 8 questions as ONE Review Queue entry with a single Submit; you are woken when it is answered, then read it with get_guidance_request. "+
			"Batch every open question into one call: only one ask is open per item (per session without item_id), and a second call returns the open one unchanged. "+
			"Kinds single, multi and text are yours; waive_criterion (give criterion and evidence), plan_review and item_disposition (close or retry) need item_id, "+
			"and the server writes their choices and applies them, so send no options. Questions already answered on the item are refused. "+
			"One-shot (triage) sessions are not woken. If this reports the flag off, use request_owner_action."),
		mcpgo.WithString("item_id", mcpgo.Description("UUID of the backlog item you are linked to; omit for a question about this session only.")),
		mcpgo.WithString("title", mcpgo.Required(), mcpgo.Description("One line saying what the batch is about.")),
		mcpgo.WithObject("context", mcpgo.Description("What the owner reads next to the questions."), mcpgo.AdditionalProperties(false),
			mcpgo.Properties(map[string]any{"markdown": str, "diff": str, "links": strs})),
		mcpgo.WithArray("questions", mcpgo.Required(), mcpgo.MinItems(1), mcpgo.MaxItems(domain.MaxAskQuestions), mcpgo.Items(question)),
	), mcpkit.WithCallerIdentityGate(h.gate, mcpkit.ToolAskOwner, h.askOwner))
}

// AskOwnerResult is ask_owner's success shape.
type AskOwnerResult struct {
	mcpkit.MCPResult
	RequestID string `json:"request_id"`
	ItemID    string `json:"item_id,omitempty"`
	// Reused means an ask was already open: your questions were NOT added to it.
	Reused          bool   `json:"reused,omitempty"`
	WakeOnAnswer    bool   `json:"wake_on_answer,omitempty"`
	WakeUnavailable string `json:"wake_unavailable,omitempty"`
}

func (h *askOwnerHandlers) askOwner(ctx context.Context, caller string, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	cfg := h.flags.config()
	if !cfg.AskOwner(config.AskOwnerStageTool) {
		return flagOff(config.AskOwnerFlag + "/" + config.AskOwnerStageTool), nil
	}
	if scope := h.flags.triggerOff(domain.WakeTriggerGuidanceAnswered); scope != "" {
		return flagOff(scope), nil // without the answer wake the asker could only poll
	}
	deps := h.deps()
	if deps == nil || deps.Backend == nil || deps.Owners == nil {
		return mcpkit.TypedErrorResult(mcpkit.CodeUnavailable, "", "the wake dispatcher is not running in this process", "Try again later."), nil
	}
	spec, errRes := h.parseAsk(req.GetArguments())
	if errRes != nil {
		return errRes, nil
	}
	if hasEffectKind(spec) && !cfg.AskOwner(config.AskOwnerStageEffects) {
		return flagOff(config.AskOwnerFlag + "/" + config.AskOwnerStageEffects), nil
	}
	if spec.ItemID != "" {
		if spec, errRes = h.checkAskItem(ctx, caller, spec); errRes != nil {
			return errRes, nil
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	announce := func() {}
	row, created, err := h.asks.CreateAsk(ctx, domain.CreateAskInput{
		Spec: spec, SessionUUID: caller, AskerSessionUUID: caller, AskerPolicy: domain.AskerTakesOver,
		HoldAnnouncement: func(a func()) { announce = a },
	})
	switch {
	case errors.Is(err, domain.ErrAskAlreadyAnswered), errors.Is(err, domain.ErrInvalidAsk):
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "Drop the questions the owner already answered; get_guidance_request has the answers."), nil
	case err != nil:
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("create ask: %v", err), ""), nil
	}

	out := AskOwnerResult{MCPResult: mcpkit.MCPResult{Success: true}, RequestID: row.ID, ItemID: spec.ItemID, Reused: !created}
	if err := h.wakeAsker(ctx, deps, caller, row.ID); err != nil {
		out.WakeUnavailable = err.Error()
		if created && !errors.Is(err, errOneShotNotWoken) && h.withdraw(ctx, caller, row.ID) {
			return scheduleErrorResult(err), nil
		}
	}
	out.WakeOnAnswer = out.WakeUnavailable == ""
	announce() // only once the wake is settled: a withdrawn ask must not page the owner
	return mcpkit.OkResult(out), nil
}

var errOneShotNotWoken = errors.New("one-shot sessions are not woken; the answer is kept on the request")

// wakeAsker arms the caller's answer wake. A one-shot session's wake would be
// skipped at delivery, so none is armed and the caller is told.
func (h *askOwnerHandlers) wakeAsker(ctx context.Context, deps *WakeToolDeps, caller, requestID string) error {
	facts, err := deps.Owners.Owner(ctx, caller)
	if err != nil {
		return fmt.Errorf("read the asking session: %w", err)
	}
	if facts.OneShot {
		return errOneShotNotWoken
	}
	return h.armAnswerWake(ctx, caller, requestID)
}

// withdraw cancels a just-created ask whose wake could not be armed, unless
// another session has taken it over. It reports whether it was cancelled.
func (h *askOwnerHandlers) withdraw(ctx context.Context, caller, requestID string) bool {
	id, err := uuid.Parse(requestID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	withdrawn, err := h.asks.CancelAskIfAsker(ctx, id, caller, helpAbortReason)
	if err != nil {
		log.Warn("ask_owner: could not withdraw the ask after a wake refusal", "request_id", requestID, "error", err)
	}
	return withdrawn
}

// parseAsk strictly decodes the arguments (unknown fields are refused) and redacts the context.
func (h *askOwnerHandlers) parseAsk(args map[string]any) (domain.AskSpec, *mcpgo.CallToolResult) {
	raw, err := json.Marshal(args)
	if err != nil {
		return domain.AskSpec{}, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
	}
	spec, err := domain.DecodeAskSpec(raw)
	if err != nil {
		return domain.AskSpec{}, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
	}
	c := &spec.Context
	if c.Markdown == "" && c.Diff == "" && len(c.Links) == 0 {
		return spec, nil
	}
	if h.redact == nil {
		return domain.AskSpec{}, mcpkit.TypedErrorResult(mcpkit.CodeUnavailable, "", "context cannot be redacted in this process", "Ask again without context.")
	}
	c.Markdown, c.Diff = h.redact(c.Markdown), h.redact(c.Diff)
	for i := range c.Links {
		c.Links[i] = h.redact(c.Links[i])
	}
	return spec, nil
}

func hasEffectKind(spec domain.AskSpec) bool {
	for _, q := range spec.Questions {
		if q.Kind.HasServerChoices() {
			return true
		}
	}
	return false
}

// checkAskItem requires the caller's link to a live item and resolves the target
// of every effect question against it.
func (h *askOwnerHandlers) checkAskItem(ctx context.Context, caller string, spec domain.AskSpec) (domain.AskSpec, *mcpgo.CallToolResult) {
	if err := mcpkit.ValidateUUID(spec.ItemID); err != nil {
		return spec, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
	}
	if errRes := h.checkOwnerActionItem(ctx, caller, spec.ItemID); errRes != nil {
		return spec, errRes
	}
	if !hasEffectKind(spec) {
		return spec, nil
	}
	item, err := h.asks.GetBacklogItem(ctx, spec.ItemID)
	if err != nil {
		return spec, mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load item: %v", err), "")
	}
	targets := map[string]domain.AskTarget{}
	for _, q := range spec.Questions {
		if !q.Kind.HasServerChoices() {
			continue
		}
		hash, err := askTargetHash(item, q)
		if err != nil {
			return spec, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("question %q: %v", q.ID, err), "")
		}
		targets[q.ID] = domain.AskTarget{ItemID: spec.ItemID, Criterion: q.Criterion, Hash: hash}
	}
	out, err := spec.WithTargets(targets)
	if err != nil {
		return spec, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
	}
	return out, nil
}

// askTargetHash refuses an effect question that has nothing left to decide, and
// otherwise returns the hash re-checked when the answer is applied.
func askTargetHash(item *backlogdto.BacklogItemData, q domain.AskQuestion) (string, error) {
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
		if !pipeline.PlanArtifactsDirAllowed(item.PlanArtifactsPath, item.RepoPath) {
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
