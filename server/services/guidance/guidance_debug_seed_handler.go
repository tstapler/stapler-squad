package guidance

// guidance_debug_seed_handler.go: test-only endpoints that raise a durable
// question, or a batched ask, without a real agent, so the e2e suite can put a
// card in front of the UI. Registered by server.go ONLY when STAPLER_SQUAD_INSTANCE=e2e-local, like
// the backlog debug seed handlers; never reachable in a normal deploy.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
)

// SeedPorts is what the seed handler reads from the live session service.
type SeedPorts struct {
	// SessionID resolves a title or UUID to a live session's stable id.
	SessionID func(titleOrUUID string) (string, bool)
	// Mirror returns the installed hook mirror, nil before it is wired.
	Mirror func() *questionkit.GuidanceHookMirror
}

// GuidanceDebugSeedHandler seeds question rows for the e2e suite.
type GuidanceDebugSeedHandler struct {
	sessions SeedPorts
	storage  *session.Storage
}

// NewGuidanceDebugSeedHandler constructs the handler over the live sessions and their storage.
func NewGuidanceDebugSeedHandler(sessions SeedPorts, storage *session.Storage) *GuidanceDebugSeedHandler {
	return &GuidanceDebugSeedHandler{sessions: sessions, storage: storage}
}

// RegisterRoutes mounts the endpoint on mux.
func (h *GuidanceDebugSeedHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/debug/guidance/seed-question", h.seedQuestion)
	mux.HandleFunc("/api/debug/guidance/seed-ask", h.seedAsk)
}

// seedAsk takes ask_owner's arguments and stores the batch the way the tool does,
// minus the caller checks and the wake: no agent is behind a seeded ask.
func (h *GuidanceDebugSeedHandler) seedAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
		return
	}
	spec, err := domain.DecodeAskSpec(raw)
	if err == nil {
		spec, err = h.withTargets(r.Context(), spec)
	}
	if err != nil {
		http.Error(w, "invalid ask: "+err.Error(), http.StatusBadRequest)
		return
	}
	row, _, err := h.storage.CreateAsk(r.Context(), domain.CreateAskInput{Spec: spec, SessionUUID: uuid.NewString()})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": row.ID})
}

// withTargets pins every waive, plan and disposition question to the item as it is now.
func (h *GuidanceDebugSeedHandler) withTargets(ctx context.Context, spec domain.AskSpec) (domain.AskSpec, error) {
	targets := map[string]domain.AskTarget{}
	for _, q := range spec.Questions {
		if !q.Kind.HasServerChoices() {
			continue
		}
		item, err := h.storage.GetBacklogItem(ctx, spec.ItemID)
		if err != nil {
			return spec, fmt.Errorf("load item %q: %w", spec.ItemID, err)
		}
		hash, err := pipeline.AskTargetHash(item, q)
		if err != nil {
			return spec, fmt.Errorf("question %q: %w", q.ID, err)
		}
		targets[q.ID] = domain.AskTarget{ItemID: spec.ItemID, Criterion: q.Criterion, Hash: hash}
	}
	return spec.WithTargets(targets)
}

type seedQuestion struct {
	Text        string   `json:"text"`
	Header      string   `json:"header"`
	MultiSelect bool     `json:"multiSelect"`
	Options     []string `json:"options"`
}

type seedQuestionRequest struct {
	// SessionID is a session title or UUID.
	SessionID string `json:"sessionId"`
	// Source is "ask_user_question_hook" (default, registered as a replyable dialog) or "agent_mcp".
	Source     string         `json:"source"`
	HookCallID string         `json:"hookCallId"`
	Questions  []seedQuestion `json:"questions"`
}

func (r seedQuestionRequest) payload() (domain.QuestionPayload, error) {
	qs := make([]domain.Question, len(r.Questions))
	for i, q := range r.Questions {
		qs[i] = domain.Question{Text: q.Text, Header: q.Header, MultiSelect: q.MultiSelect}
		for _, label := range q.Options {
			qs[i].Options = append(qs[i].Options, domain.Option{Label: label})
		}
	}
	return domain.NewQuestionPayload(qs)
}

func (h *GuidanceDebugSeedHandler) seedQuestion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req seedQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	sessionUUID, found := h.sessions.SessionID(req.SessionID)
	payload, perr := req.payload()
	mirror := h.sessions.Mirror()
	switch {
	case !found:
		http.Error(w, "session not found", http.StatusNotFound)
		return
	case perr != nil:
		http.Error(w, "invalid questions: "+perr.Error(), http.StatusBadRequest)
		return
	case mirror == nil:
		http.Error(w, "guidance mirror not wired", http.StatusServiceUnavailable)
		return
	}
	id, err := h.create(r, req, sessionUUID, payload, mirror)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "sessionUuid": sessionUUID})
}

func (h *GuidanceDebugSeedHandler) create(r *http.Request, req seedQuestionRequest, sessionUUID string, payload domain.QuestionPayload, mirror *questionkit.GuidanceHookMirror) (string, error) {
	ctx := r.Context()
	source := domain.QuestionSourceHook
	if req.Source == string(domain.QuestionSourceAgentMCP) {
		source = domain.QuestionSourceAgentMCP
	}
	params := domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: sessionUUID, Source: source, Payload: payload,
		QuestionText: req.Questions[0].Text, QuestionType: domain.QuestionTypeMultipleChoice, Options: encodeGuidanceOptions(req.Questions[0].Options), HookCallID: domain.HookCallID(req.HookCallID),
	}
	if source == domain.QuestionSourceHook {
		params.AskerSessionUUID = sessionUUID
		params.DeliveryRoute = domain.DeliveryRouteLiveKeystroke
	}
	gr, err := domain.NewGuidanceRequest(params)
	if err != nil {
		return "", err
	}
	row, err := h.storage.CreateMirroredGuidanceRequest(ctx, gr, 0)
	if err != nil {
		return "", err
	}
	if source == domain.QuestionSourceHook {
		mirror.EnsureRegistered(ctx, questionkit.QuestionKey{SessionUUID: sessionUUID, QuestionID: row.ID})
	}
	return row.ID, nil
}
