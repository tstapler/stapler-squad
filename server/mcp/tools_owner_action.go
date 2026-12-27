package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/itemlink"
)

const (
	maxOwnerActionResponses = 8
	maxOwnerActionQuestion  = 500
)

func mustJSONStrings(v []string) string {
	b, _ := json.Marshal(v) // []string always marshals
	return string(b)
}

func registerOwnerActionTools(s *mcpserver.MCPServer, h *peerHelpHandlers) {
	s.AddTool(mcpgo.NewTool(mcpkit.ToolRequestOwnerAction,
		mcpgo.WithDescription("Ask the OWNER to take a decision or action only they can take on a backlog item you are linked to — "+
			"e.g. waive an acceptance criterion you cannot satisfy, supply evidence you cannot produce, approve or reject a direction. "+
			"The request is pinned as a banner on the item and in the owner's notifications and review queue until answered; you are woken "+
			"with the chosen response when the owner answers, so do not poll or idle on schedule_wake. "+
			"Use this INSTEAD of: create_guidance_request (a question whose answer you need to proceed but any answer is acceptable and no one is blocked on an owner-only authority); "+
			"request_help (a peer session, or a free-text question to the human); "+
			"report_blocked (an external blocker such as CI or a dependency — it escalates the item to review but gives the owner nothing to answer). "+
			"Choose this when the ONLY way forward is a choice among allowed_responses that the owner alone can make. "+
			"Returns a durable request_id; at most 4 requests may be pending per item."),
		mcpgo.WithString("item_id", mcpgo.Required(), mcpgo.Description("UUID of the backlog item this session is linked to.")),
		mcpgo.WithString("question", mcpgo.Required(), mcpgo.Description("A short ask: what you need and why you cannot proceed without it.")),
		mcpgo.WithArray("allowed_responses", mcpgo.Required(),
			mcpgo.Description("The responses the owner may pick, e.g. [\"record waiver\", \"provide evidence\", \"approve\", \"reject\"]."),
			mcpgo.Items(map[string]any{"type": "string"})),
		mcpgo.WithNumber("waive_criterion_index", mcpgo.Description("Optional number (as shown by get_backlog_item) of an acceptance criterion you cannot honestly satisfy "+
			"(e.g. it depends on an unrelated flaky test, or on a failure that will not reproduce). The \""+domain.OwnerActionWaiveResponse+"\" "+
			"response is added for you; when the owner picks it the criterion is waived automatically (audited) and you are woken with the answer. "+
			"Put the evidence in question, since the owner decides from it.")),
	), mcpkit.WithCallerIdentityGate(h.gate, mcpkit.ToolRequestOwnerAction, h.requestOwnerAction))
}

// RequestOwnerActionResult is request_owner_action's success shape.
type RequestOwnerActionResult struct {
	mcpkit.MCPResult
	RequestID string `json:"request_id"`
	ItemID    string `json:"item_id"`
}

func (h *peerHelpHandlers) requestOwnerAction(ctx context.Context, caller string, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if scope := h.flags.toolOff(mcpkit.ToolRequestOwnerAction); scope != "" {
		return flagOff(scope), nil
	}
	if scope := h.flags.triggerOff(domain.WakeTriggerGuidanceAnswered); scope != "" {
		return flagOff(scope), nil // without the answer wake the asker could only poll
	}
	deps := h.deps()
	if deps == nil || deps.Backend == nil {
		return mcpkit.TypedErrorResult(mcpkit.CodeUnavailable, "", "the wake dispatcher is not running in this process", "Try again later."), nil
	}
	args := req.GetArguments()
	itemID, question, responses, errRes := parseOwnerActionArgs(args)
	if errRes != nil {
		return errRes, nil
	}
	if errRes := h.checkOwnerActionItem(ctx, caller, itemID); errRes != nil {
		return errRes, nil
	}
	if domain.ImpersonatesOwnerAction(question) || slices.ContainsFunc(responses, namesWaiver) {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "question and allowed_responses must not carry a waiver marker or directive", "Set waive_criterion_index to ask for a waiver."), nil
	}
	questionText := domain.OwnerActionQuestionPrefix + question
	if idx, ok := optionalIntArg(args, "waive_criterion_index"); ok {
		var errRes *mcpgo.CallToolResult
		if responses, questionText, errRes = h.prepareWaiverRequest(ctx, itemID, idx, question, responses); errRes != nil {
			return errRes, nil
		}
	}
	id, _ := uuid.Parse(itemID)
	row, err := h.storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope:            domain.RequestScopeBacklogItem,
		ItemID:           &id,
		AskerSessionUUID: caller,
		QuestionText:     questionText,
		QuestionType:     domain.QuestionTypeMultipleChoice,
		Options:          mustJSONStrings(responses),
	})
	if err != nil {
		if errors.Is(err, domain.ErrPendingCapExceeded) {
			return mcpkit.ErrResult(mcpkit.ErrPendingCapExceeded, err.Error(),
				"Ask again after one of the pending requests on this item is answered."), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("create owner-action request: %v", err), ""), nil
	}
	ok := mcpkit.OkResult(RequestOwnerActionResult{MCPResult: mcpkit.MCPResult{Success: true}, RequestID: row.ID, ItemID: itemID})
	if err := h.scheduleAnswerWake(ctx, deps, caller, row.ID, wakes.CeilingExpiresHorizon); err != nil {
		if h.abortUnlessArmed(ctx, deps, caller, row.ID) {
			return ok, nil // a repeat ask: the first one's request and wake still stand
		}
		return scheduleErrorResult(err), nil
	}
	h.notifyOwnerAction(itemID, row.ID, strings.TrimPrefix(questionText, domain.OwnerActionQuestionPrefix))
	return ok, nil
}

// namesWaiver reports a response that would waive criteria when the owner clicked it.
func namesWaiver(response string) bool {
	_, ok := domain.ParseWaiverDirective(response)
	return ok
}

func parseOwnerActionArgs(args map[string]any) (itemID, question string, responses []string, errRes *mcpgo.CallToolResult) {
	itemID, question = stringArg(args, "item_id"), strings.TrimSpace(stringArg(args, "question"))
	if err := mcpkit.ValidateUUID(itemID); err != nil {
		return "", "", nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
	}
	if question == "" || len([]rune(question)) > maxOwnerActionQuestion {
		return "", "", nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("question is required and at most %d characters", maxOwnerActionQuestion), "")
	}
	raw, _ := args["allowed_responses"].([]any)
	seen := map[string]bool{}
	for _, r := range raw {
		if s, ok := r.(string); ok && strings.TrimSpace(s) != "" && !seen[strings.TrimSpace(s)] {
			seen[strings.TrimSpace(s)] = true
			responses = append(responses, strings.TrimSpace(s))
		}
	}
	if len(responses) == 0 || len(responses) > maxOwnerActionResponses {
		return "", "", nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("allowed_responses needs 1-%d distinct non-empty strings", maxOwnerActionResponses), "")
	}
	return itemID, question, responses, nil
}

// checkOwnerActionItem rejects a caller that is not linked to the item, or an archived item.
func (h *peerHelpHandlers) checkOwnerActionItem(ctx context.Context, caller, itemID string) *mcpgo.CallToolResult {
	if _, linkErr := itemlink.ResolveItemLink(ctx, h.storage, caller, itemID); linkErr != nil {
		switch linkErr.Code {
		case itemlink.ItemLinkNotFound:
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, linkErr.Message, linkErr.Remediation)
		case itemlink.ItemLinkPermissionDenied:
			return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, linkErr.Message, linkErr.Remediation)
		default:
			return mcpkit.ErrResult(mcpkit.ErrInternalError, linkErr.Message, "")
		}
	}
	item, err := h.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load item: %v", err), "")
	}
	if item.ArchivedAt != nil {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "item is archived; no owner action can be requested on it", "")
	}
	return nil
}

// notifyOwnerAction pushes an actionable notification so the request reaches the
// owner's "Needs a decision" tier; best-effort and a no-op without an event bus.
func (h *peerHelpHandlers) notifyOwnerAction(itemID, requestID, question string) {
	if h.bus == nil {
		return
	}
	h.bus.Publish(events.NewNotificationEvent(
		itemID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED),
		int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_HIGH),
		"Owner action requested", question,
		map[string]string{"item_id": itemID, "guidance_request_id": requestID},
	))
}

// prepareWaiverRequest validates that criterion idx can still be waived and returns the
// responses (with OwnerActionWaiveResponse guaranteed present) and the marker-bearing
// question text.
func (h *peerHelpHandlers) prepareWaiverRequest(ctx context.Context, itemID string, idx int, question string, responses []string) ([]string, string, *mcpgo.CallToolResult) {
	item, err := h.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return nil, "", mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load item: %v", err), "")
	}
	criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	pos := domain.AcPosition(criteria, idx)
	if err != nil || pos < 0 {
		return nil, "", mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("waive_criterion_index %d is not a criterion of this item (it has %d)", idx, len(criteria)), "")
	}
	if st := criteria[pos].Status; st == domain.AcStatusDone || st == domain.AcStatusWaived {
		return nil, "", mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("criterion %d is already %s; nothing to waive", idx, st), "")
	}
	if !slices.Contains(responses, domain.OwnerActionWaiveResponse) {
		if len(responses) >= maxOwnerActionResponses {
			return nil, "", mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("allowed_responses is full; leave room for %q", domain.OwnerActionWaiveResponse), "")
		}
		responses = append(responses, domain.OwnerActionWaiveResponse)
	}
	// The criterion is quoted (the web UI numbers from 1) and goes first, so the agent's
	// question cannot push it out of the clamped view or pose as it.
	return responses, domain.OwnerActionQuestionPrefix + domain.FormatOwnerActionWaiver(idx) +
		fmt.Sprintf("Criterion to be waived: %q\n\n", criteria[pos].Text) + question, nil
}

// optionalIntArg reads a JSON number argument as an int; ok is false when absent.
func optionalIntArg(args map[string]any, key string) (int, bool) {
	f, ok := args[key].(float64)
	return int(f), ok
}
