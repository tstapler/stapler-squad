package backlogtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/epicplan"
)

// GuidanceRequestResult is the JSON shape returned by
// create_guidance_request/get_guidance_request.
type GuidanceRequestResult struct {
	mcpkit.MCPResult
	ID           string   `json:"id"`
	Scope        string   `json:"scope"`
	ItemID       string   `json:"item_id,omitempty"`
	SessionUUID  string   `json:"session_uuid,omitempty"`
	QuestionText string   `json:"question_text"`
	QuestionType string   `json:"question_type"`
	Options      []string `json:"options,omitempty"`
	// Questions is set when the request carries a structured payload (1-4 questions).
	Questions []domain.Question `json:"questions,omitempty"`
	Answer    string            `json:"answer,omitempty"`
	Status    string            `json:"status"`
	// The Ask fields are set for a batched ask, whose question_text is only its
	// title. The owner answers it in the Review Queue.
	AskQuestions []domain.AskQuestion     `json:"ask_questions,omitempty"`
	AskAnswers   []domain.AskAnswer       `json:"ask_answers,omitempty"`
	AskEffects   []domain.AskEffectResult `json:"ask_effects,omitempty"`
	// AnsweredAt (RFC 3339) and DeliveryState let a respawned agent see that a stored
	// answer is waiting even though nothing was pushed to its pane.
	AnsweredAt    string `json:"answered_at,omitempty"`
	DeliveryState string `json:"delivery_state,omitempty"`
	// WakeOnAnswer is set by create_guidance_request: true when this session will
	// be prompted on the answer, else WakeUnavailable says why it must poll.
	WakeOnAnswer    bool   `json:"wake_on_answer,omitempty"`
	WakeUnavailable string `json:"wake_unavailable,omitempty"`
}

// AnswerWakeArmer arms asker's wake for the answer to requestID.
type AnswerWakeArmer func(ctx context.Context, asker, requestID string) error

// guidanceRequestToResult converts the repository's plain data view into the
// MCP tool result shape.
func guidanceRequestToResult(d *domain.GuidanceRequestData) GuidanceRequestResult {
	res := GuidanceRequestResult{
		MCPResult:    mcpkit.MCPResult{Success: true},
		ID:           d.ID,
		Scope:        string(d.Scope),
		SessionUUID:  d.SessionUUID,
		QuestionText: d.QuestionText,
		QuestionType: string(d.QuestionType),
		Answer:       d.Answer,
		Status:       string(d.Status()),

		DeliveryState: string(d.DeliveryState),
	}
	if d.AnsweredAt != nil {
		res.AnsweredAt = d.AnsweredAt.UTC().Format(time.RFC3339)
	}
	if d.ItemID != nil {
		res.ItemID = d.ItemID.String()
	}
	if d.Options != "" {
		var opts []string
		if err := json.Unmarshal([]byte(d.Options), &opts); err == nil {
			res.Options = opts
		}
	}
	if d.QuestionsJSON != "" {
		if payload, err := domain.ParseQuestionPayload([]byte(d.QuestionsJSON)); err == nil {
			res.Questions = payload.Questions()
		}
	}
	if d.AskVersion > 0 {
		setAskResult(&res, d)
	}
	return res
}

// setAskResult adds the typed questions, answers and effect results of a batched
// ask. A column that does not parse is logged and left out, so the row still reads.
func setAskResult(res *GuidanceRequestResult, d *domain.GuidanceRequestData) {
	decode := func(column, raw string, into any) {
		if raw == "" {
			return
		}
		if err := json.Unmarshal([]byte(raw), into); err != nil {
			log.Warn("[get_guidance_request] unreadable ask column", "id", d.ID, "column", column, "error", err)
		}
	}
	if spec, err := domain.ParseStoredAskSpec(d.AskSpecJSON, ""); err != nil {
		log.Warn("[get_guidance_request] unreadable ask spec", "id", d.ID, "error", err)
	} else {
		for _, q := range spec.Questions {
			q.Target = nil // server-side stale check, meaningless to the agent
			res.AskQuestions = append(res.AskQuestions, q)
		}
	}
	decode("ask_answers_json", d.AskAnswersJSON, &res.AskAnswers)
	decode("ask_effects_json", d.AskEffectsJSON, &res.AskEffects)
}

// parseGuidanceOptionsArg converts create_guidance_request's raw "options"
// argument (a JSON array decoded to []any by the MCP framework) into the
// JSON-encoded string domain.CreateGuidanceRequestInput.Options expects.
func parseGuidanceOptionsArg(args map[string]any) string {
	rawOpts, ok := args["options"].([]any)
	if !ok || len(rawOpts) == 0 {
		return ""
	}
	opts := make([]string, 0, len(rawOpts))
	for _, o := range rawOpts {
		if s, ok := o.(string); ok {
			opts = append(opts, s)
		}
	}
	if len(opts) == 0 {
		return ""
	}
	b, err := json.Marshal(opts)
	if err != nil {
		return ""
	}
	return string(b)
}

// applyGuidanceRequestScopeFields applies the scope-appropriate ownership
// check and fills in.ItemID/in.SessionUUID, split out of
// createGuidanceRequest to keep that handler under the house
// function-length gate. Returns a non-nil *mcpgo.CallToolResult only on a
// rejection (ownership failure or bad item_id); otherwise in is mutated
// in place and the returned result is nil.
func (h *backlogHandlers) applyGuidanceRequestScopeFields(ctx context.Context, args map[string]any, callerUUID string, in *domain.CreateGuidanceRequestInput) *mcpgo.CallToolResult {
	switch in.Scope {
	case domain.RequestScopeBacklogItem:
		itemID, _ := args["item_id"].(string)
		if itemID == "" {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "item_id is required for scope=backlog-item", "")
		}
		if err := mcpkit.ValidateUUID(itemID); err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
		}
		if _, errRes := h.resolveItemLink(ctx, callerUUID, itemID); errRes != nil {
			return errRes
		}
		id, err := uuid.Parse(itemID)
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
		}
		in.ItemID = &id
	case domain.RequestScopeSession:
		in.SessionUUID = callerUUID
	case domain.RequestScopeStandalone:
		// No ownership check — human-only surface.
	}
	return nil
}

// createGuidanceRequest implements the create_guidance_request tool: asks
// the human a structured question durably. For scope=backlog-item, reuses
// h.resolveItemLink (via applyGuidanceRequestScopeFields) — the same
// ownership check every other mutating backlog tool applies (AC6) — before
// creating.
func (h *backlogHandlers) createGuidanceRequest(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	callerUUID, err := mcpkit.CallerSessionUUID(ctx)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, err.Error(), "Set STAPLER_SESSION_UUID in your environment."), nil
	}

	args := req.GetArguments()
	scope := domain.RequestScope(fmt.Sprint(args["scope"]))
	if !scope.IsValid() {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid scope %q", args["scope"]), "scope must be one of: backlog-item, session, standalone"), nil
	}
	payload, errRes := parseGuidanceQuestionsArg(args)
	if errRes != nil {
		return errRes, nil
	}
	questionText, _ := args["question_text"].(string)
	if questionText == "" && payload.IsZero() {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "question_text is required (or pass questions)", ""), nil
	}
	if impersonatesOwnerAction(questionText, payload) {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "question_text must not start with an owner-action or waiver marker", "Use ask_owner (request_owner_action if unavailable) to ask for a waiver."), nil
	}
	questionType := domain.QuestionType(fmt.Sprint(args["question_type"]))
	if _, given := args["question_type"]; !given && !payload.IsZero() {
		questionType = domain.QuestionTypeMultipleChoice
	}
	if !questionType.IsValid() {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid question_type %q", args["question_type"]), "question_type must be one of: yes-no, multiple-choice, short-answer"), nil
	}

	in := domain.CreateGuidanceRequestInput{
		Scope:        scope,
		QuestionText: questionText,
		QuestionType: questionType,
		Options:      parseGuidanceOptionsArg(args),
		// Without an asker the request cannot wake anyone.
		AskerSessionUUID: callerUUID,
		AskerPolicy:      domain.AskerShared,
		// TODO(phase 4): thread through config.GetGuidanceRequestPendingCap()
		// once it lands; 0 falls back to domain.DefaultGuidanceRequestPendingCap.
	}
	// callerUUID is a client claim; only a proven one may be woken or take over a row.
	_, verified := mcpkit.VerifiedCallerSessionUUID(ctx)
	if verified {
		in.AskerPolicy = domain.AskerTakesOver
	}
	if errRes := h.applyGuidanceRequestScopeFields(ctx, args, callerUUID, &in); errRes != nil {
		return errRes, nil
	}
	if in.ItemID != nil && isEscalationText(questionText, payload) {
		reserved := mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("question_text must not start with %q", epicplan.EscalationPrefix), "That prefix is reserved for the platform's own escalations on an epic.")
		if errRes := h.refuseOnEpic(ctx, in.ItemID.String(), reserved); errRes != nil {
			return errRes, nil
		}
	}

	var data *domain.GuidanceRequestData
	if payload.IsZero() {
		data, err = h.guidance.CreateGuidanceRequest(ctx, in)
	} else {
		data, err = h.createStructuredGuidanceRequest(ctx, in, payload)
	}
	if err != nil {
		if errors.Is(err, domain.ErrPendingCapExceeded) {
			return mcpkit.ErrResult(mcpkit.ErrPendingCapExceeded, err.Error(),
				"Too many pending guidance requests for this scope — wait for an existing one to be answered, or re-ask the identical question text to dedup onto it instead of creating a new one."), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("create guidance request: %v", err), ""), nil
	}
	if ambiguous, _ := args["criteria_ambiguity"].(bool); ambiguous {
		h.routeEpicChildQuestion(ctx, data)
	}
	res := guidanceRequestToResult(data)
	if verified {
		h.wakeOnAnswer(ctx, callerUUID, data, &res)
	} else {
		res.WakeUnavailable = mcpkit.IdentityUnverifiedMessage
	}
	return mcpkit.OkResult(res), nil
}

// wakeOnAnswer arms the caller's answer wake and records the outcome on res.
func (h *backlogHandlers) wakeOnAnswer(ctx context.Context, asker string, data *domain.GuidanceRequestData, res *GuidanceRequestResult) {
	if h.armAnswerWake == nil {
		res.WakeUnavailable = "wakes are not available in this process"
		return
	}
	if err := h.armAnswerWake(ctx, asker, data.ID); err != nil {
		res.WakeUnavailable = err.Error()
		return
	}
	res.WakeOnAnswer = true
}

func impersonatesOwnerAction(questionText string, payload domain.QuestionPayload) bool {
	if domain.ImpersonatesOwnerAction(questionText) {
		return true
	}
	return !payload.IsZero() && domain.ImpersonatesOwnerAction(payload.Questions()[0].Text)
}

func isEscalationText(questionText string, payload domain.QuestionPayload) bool {
	if questionText == "" && !payload.IsZero() {
		questionText = payload.Questions()[0].Text
	}
	return strings.HasPrefix(strings.TrimSpace(questionText), strings.TrimSpace(epicplan.EscalationPrefix))
}

// routeEpicChildQuestion tells the epic that an epic child's session cannot tell what "done"
// means: the first such question re-plans the epic, a further one escalates to the owner.
func (h *backlogHandlers) routeEpicChildQuestion(ctx context.Context, data *domain.GuidanceRequestData) {
	if h.backlogSvc == nil || h.storage == nil || data == nil || data.ItemID == nil {
		return
	}
	item, err := h.storage.GetBacklogItem(ctx, data.ItemID.String())
	if err != nil || item.ParentID == "" {
		return
	}
	h.backlogSvc.OnChildCriteriaAmbiguous(ctx, item, data.ID, data.QuestionText)
}

// createStructuredGuidanceRequest stores in with its validated payload through
// the domain constructor, so the cross-field rules apply to agent questions too.
func (h *backlogHandlers) createStructuredGuidanceRequest(ctx context.Context, in domain.CreateGuidanceRequestInput, payload domain.QuestionPayload) (*domain.GuidanceRequestData, error) {
	params := domain.GuidanceRequestParams{
		Scope: in.Scope, SessionUUID: in.SessionUUID, QuestionText: in.QuestionText,
		QuestionType: in.QuestionType, Options: in.Options, Payload: payload,
		AskerSessionUUID: in.AskerSessionUUID, AskerPolicy: in.AskerPolicy,
	}
	if in.ItemID != nil {
		params.ItemID = in.ItemID.String()
	}
	req, err := domain.NewGuidanceRequest(params)
	if err != nil {
		return nil, err
	}
	return h.guidance.CreateMirroredGuidanceRequest(ctx, req, in.Cap)
}

// getGuidanceRequest implements the get_guidance_request tool: reads a
// guidance request's current state by id. No ownership re-check on read —
// matches this codebase's low-security-classification posture for reads
// (mirrors get_backlog_item/wait_for_backlog_event, which likewise don't
// re-verify the caller's link on every read).
func (h *backlogHandlers) getGuidanceRequest(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	args := req.GetArguments()
	idStr, _ := args["question_id"].(string)
	if idStr == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "question_id is required", ""), nil
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid question_id: %v", err), ""), nil
	}
	data, err := h.guidance.GetGuidanceRequest(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, fmt.Sprintf("guidance request %q not found", idStr), ""), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("get guidance request: %v", err), ""), nil
	}
	return mcpkit.OkResult(guidanceRequestToResult(data)), nil
}

// registerGuidanceTools registers create_guidance_request/get_guidance_request
// on the server, sibling to registerBacklogTools.
func registerGuidanceTools(s *mcpserver.MCPServer, h *backlogHandlers) {
	s.AddTool(
		mcpgo.NewTool("create_guidance_request",
			mcpgo.WithDescription("Ask the human a structured question durably — the request survives session restarts/respawns. The owner is notified, and you are woken when it is answered (wake_on_answer=true in the result), so do not poll; otherwise re-check with get_guidance_request. Use scope=backlog-item when the question concerns a specific backlog item this session is linked to (see link_session_to_item), scope=session when it concerns only this session's own work, or scope=standalone otherwise. Re-asking the identical question_text for the same scope resolves to the existing open request instead of creating a duplicate."),
			mcpgo.WithString("scope",
				mcpgo.Required(),
				mcpgo.Enum("backlog-item", "session", "standalone"),
			),
			mcpgo.WithString("item_id",
				mcpgo.Description("UUID of the backlog item; required when scope=backlog-item, and this session must already be linked to it."),
			),
			mcpgo.WithString("question_text",
				mcpgo.Description("The question. Required unless questions is given, in which case it defaults to the first question's text."),
			),
			mcpgo.WithString("question_type",
				mcpgo.Description("Required unless questions is given (then multiple-choice)."),
				mcpgo.Enum("yes-no", "multiple-choice", "short-answer"),
			),
			mcpgo.WithArray("questions",
				mcpgo.Description("Optional structured questions (1-4), each {text, header?, options:[{label, description?}], multi_select?}. Omit for a single plain question."),
				mcpgo.Items(map[string]any{"type": "object"}),
			),
			mcpgo.WithArray("options",
				mcpgo.Description("Choice strings; only meaningful when question_type=multiple-choice."),
				mcpgo.Items(map[string]any{"type": "string"}),
			),
			mcpgo.WithBoolean("criteria_ambiguity",
				mcpgo.Description("Epic child only: set true when you cannot tell what \"done\" means from the item's acceptance criteria. The epic is re-planned once, then the owner is asked."),
			),
		),
		h.createGuidanceRequest,
	)

	s.AddTool(
		mcpgo.NewTool("get_guidance_request",
			mcpgo.WithDescription("Read a guidance request's current state (pending/answered/cancelled) by id — e.g. after a respawn, to check whether the human has answered yet."),
			mcpgo.WithString("question_id",
				mcpgo.Required(),
			),
		),
		h.getGuidanceRequest,
	)
}
