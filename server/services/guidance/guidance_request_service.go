// Package guidance holds durable guidance requests: the RPC service and answer rules, the
// keystroke acknowledgement detector, the session reaper and the e2e seed route.
package guidance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/itemlink"
	"github.com/tstapler/stapler-squad/session/launch"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GuidanceRequestService backs the GuidanceRequestService RPCs — the
// ConnectRPC surface for durable-guidance-request (see
// project_plans/durable-guidance-request/implementation/plan.md Phase 2,
// Story 2.1.2). Delegates every mutation/read to the Phase 1 repository
// methods (session/guidancestore/guidance.go, forwarded through *Storage
// per session/storage_guidance.go), applying ownership/cap enforcement on
// top. A concrete type with a single implementation, per the
// interface-pollution-checklist convention this codebase's other
// single-implementation services (StreamHubRolloutService et al.) already
// follow.
type GuidanceRequestService struct {
	storage         *session.Storage
	notifier        Notifier
	triageRespawner TriageRespawner
	answerListener  atomic.Pointer[questionkit.AnswerListener]
	waiverResumer   atomic.Pointer[WaiverResumer]
	probes          atomic.Pointer[DeliveryProbes]
	askBacklog      atomic.Pointer[AskBacklog]
	effectsGate     atomic.Pointer[func() bool]
	applying        sync.Map // request id -> *sync.Mutex: one applier of an ask's effects at a time
}

// Notifier records the durable "your request was answered" notification.
type Notifier interface {
	Notify(itemID, title, message string, notificationType int32, urgent, important bool)
}

// DeliveryProbes answer the questions the delivery-state line needs that no
// column stores. Any may be nil.
type DeliveryProbes struct {
	// Unconfirmed reports a sent answer the agent has not confirmed.
	Unconfirmed func(rowID string) bool
	// SessionEnded reports a session that is gone, archived or stopped.
	SessionEnded func(sessionUUID string) bool
	// SessionArchived reports a session that was deliberately archived.
	SessionArchived func(sessionUUID string) bool
}

// SetDeliveryProbes installs the probes behind unacknowledged, session_ended and session_archived.
func (s *GuidanceRequestService) SetDeliveryProbes(p DeliveryProbes) { s.probes.Store(&p) }

// toProto is guidanceRequestToProto plus the derived delivery fields.
func (s *GuidanceRequestService) toProto(d *domain.GuidanceRequestData) *sessionv1.GuidanceRequest {
	out := guidanceRequestToProto(d)
	out.CancelReason = d.CancelReason.String()
	p := s.probes.Load()
	if p == nil || d.Source != domain.QuestionSourceHook && d.Source != domain.QuestionSourceAgentMCP {
		return out
	}
	if d.Status() != domain.GuidanceRequestStatusCancelled {
		out.SessionArchived = p.archived(askerSessionOf(d))
	}
	switch d.DeliveryState {
	case domain.DeliveryStateSent:
		out.Unacknowledged = p.Unconfirmed != nil && p.Unconfirmed(d.ID)
		fallthrough
	case domain.DeliveryStateFailed:
		out.SessionEnded = p.ended(askerSessionOf(d))
	default:
	}
	return out
}

// askerSessionOf is the session a row's dialog or question lives in: the asker
// of a hook row, else the session a session-scope request is about.
func askerSessionOf(d *domain.GuidanceRequestData) string {
	if d.AskerSessionUUID != "" {
		return d.AskerSessionUUID
	}
	return d.SessionUUID
}

func (p *DeliveryProbes) ended(sessionUUID string) bool {
	return sessionUUID != "" && p.SessionEnded != nil && p.SessionEnded(sessionUUID)
}

func (p *DeliveryProbes) archived(sessionUUID string) bool {
	return sessionUUID != "" && p.SessionArchived != nil && p.SessionArchived(sessionUUID)
}

// WaiverResumer is called after an owner-action answer waived a criterion, so the item can
// continue without anyone re-clicking it.
type WaiverResumer func(ctx context.Context, itemID string)

// SetWaiverResumer registers fn to run after an owner waiver is applied.
func (s *GuidanceRequestService) SetWaiverResumer(fn WaiverResumer) { s.waiverResumer.Store(&fn) }

// SetAnswerListener registers fn to run after each successfully applied answer.
func (s *GuidanceRequestService) SetAnswerListener(fn questionkit.AnswerListener) {
	s.answerListener.Store(&fn)
}

// TriageRespawner is the narrow slice of *BacklogService's existing
// AutoRespawnTriage (server/services/backlog_service_triage.go) that
// GuidanceRequestService needs to satisfy AC2's "resuming only once an
// answer is available": once a backlog-item-scoped guidance request created
// by an automated triage session is answered, respawn a fresh triage session
// for that item. AutoRespawnTriage already no-ops for any item not in
// idea/queued status, so calling it unconditionally on every backlog-item
// answer (not just ones that actually halted triage) is safe.
type TriageRespawner interface {
	ResumeTriage(ctx context.Context, itemID string) error
}

// NewGuidanceRequestService creates a GuidanceRequestService backed by
// storage. notifier may be nil — answer notifications are then skipped rather
// than panicking. triageRespawner may also be nil (e.g. in tests exercising
// only AC0/AC1/AC5/AC6) — the resume step is then skipped rather than
// panicking.
func NewGuidanceRequestService(storage *session.Storage, notifier Notifier, triageRespawner TriageRespawner) *GuidanceRequestService {
	return &GuidanceRequestService{storage: storage, notifier: notifier, triageRespawner: triageRespawner}
}

// notifyAnswered durably records (via Notifier -> NotificationHistoryStore,
// NOT just the in-memory EventBus) that data's question was answered, addressed to
// its originating scope: the backlog item (coalescing key = item_id, matching every
// other item-scoped notification) for scope=backlog-item, or the session itself for
// scope=session. scope=standalone has no addressable originator and is skipped —
// there is no session/item to notify. This is what makes AC2 ("notified via a
// durable record ... survives that session being paused, restarted, or no longer
// running") true even when nothing is subscribed to the live EventBus at answer
// time: NotificationHistoryStore.List/GetByID reads the persisted record back
// later regardless of whether anything was listening when it was published.
func (s *GuidanceRequestService) notifyAnswered(data *domain.GuidanceRequestData) {
	// The operator already acted on the pane card; a second toast would duplicate it (ADR-003 rule 3a).
	// A peer answer reaches the asker through its guidance_answered wake instead.
	if data.Source == domain.QuestionSourceHook || data.Source == domain.QuestionSourcePeer || s.notifier == nil {
		return
	}
	title := "Your guidance request was answered"
	message := truncateForNotification(data.QuestionText) + " → " + truncateForNotification(data.Answer)
	const notifyTypeInputRequired = int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED)
	switch data.Scope {
	case domain.RequestScopeBacklogItem:
		if data.ItemID != nil {
			s.notifier.Notify(data.ItemID.String(), title, message, notifyTypeInputRequired, true, true)
		}
	case domain.RequestScopeSession:
		if data.SessionUUID != "" {
			s.notifier.Notify(data.SessionUUID, title, message, notifyTypeInputRequired, true, true)
		}
	}
}

// resumeTriageIfHalted implements AC2's "resuming only once an answer is
// available": for a backlog-item-scoped answer, it records the answer as an
// activity note (already surfaced in get_backlog_item's "Activity Log"
// section — see tools_backlog.go — so a freshly-spawned triage session sees
// it without any new context-plumbing) and then asks triageRespawner to
// respawn triage for that item. Fire-and-forget: TriggerTriage (which
// AutoRespawnTriage delegates to) itself only launches a goroutine and
// returns quickly, but this runs in its own goroutine anyway so a slow
// storage call never blocks the AnswerGuidanceRequest response, mirroring
// reconcileOrphanedTriageItems' shutdown-respawn dispatch
// (session/backlog_lifecycle_triage.go). Errors are logged, never returned —
// this is a best-effort convenience on top of the durable answer record,
// which is already retrievable via GetGuidanceRequest regardless.
func (s *GuidanceRequestService) resumeTriageIfHalted(data *domain.GuidanceRequestData) {
	if s.triageRespawner == nil || data.Scope != domain.RequestScopeBacklogItem || data.ItemID == nil {
		return
	}
	s.noteAndResumeTriage(data.ItemID.String(), fmt.Sprintf("Guidance request answered — %q → %q", data.QuestionText, data.Answer), true)
}

// noteAndResumeTriage records note on the item's activity log and, with resume, resumes a halted triage.
func (s *GuidanceRequestService) noteAndResumeTriage(itemID, note string, resume bool) {
	go s.recordAndResumeTriage(itemID, note, resume)
}

func (s *GuidanceRequestService) recordAndResumeTriage(itemID, note string, resume bool) {
	ctx := context.Background()
	if err := s.storage.AppendActivityNote(ctx, itemID, "", "Guidance Request", note); err != nil {
		log.WarningLog().Printf("[GuidanceRequestService] resumeTriageIfHalted: AppendActivityNote item=%s: %v", itemID, err)
	}
	if !resume || s.triageRespawner == nil {
		return
	}
	if err := s.triageRespawner.ResumeTriage(ctx, itemID); err != nil {
		log.WarningLog().Printf("[GuidanceRequestService] resumeTriageIfHalted: ResumeTriage item=%s: %v", itemID, err)
	}
}

func (s *GuidanceRequestService) notifyAnswerListener(ctx context.Context, id string) {
	if fn := s.answerListener.Load(); fn != nil && *fn != nil {
		// The answer is already durable; the wake must not die with the request.
		(*fn)(context.WithoutCancel(ctx), id)
	}
}

// maxNotificationFieldLen bounds how much of the question/answer text is
// echoed into the notification title/message toast.
const maxNotificationFieldLen = 80

// truncateForNotification truncates s to maxNotificationFieldLen runes,
// appending "..." when truncation occurs. Safe for any UTF-8 content.
func truncateForNotification(s string) string {
	runes := []rune(s)
	if len(runes) <= maxNotificationFieldLen {
		return s
	}
	return string(runes[:maxNotificationFieldLen]) + "..."
}

// connectErrorForItemLink translates a *itemlink.ItemLinkError into the
// connect.Error shape CreateGuidanceRequest returns for a backlog-item-scope
// ownership failure — the identical (code, remediation) pair
// server/mcp's resolveItemLink already produces for every other mutating
// backlog MCP tool (AC6). See
// server/services/inttest/guidance_request_ownership_parity_test.go for the
// regression test guarding this against drifting from the MCP adapter.
func connectErrorForItemLink(linkErr *itemlink.ItemLinkError) error {
	msg := linkErr.Message
	if linkErr.Remediation != "" {
		msg = fmt.Sprintf("%s: %s", linkErr.Message, linkErr.Remediation)
	}
	switch linkErr.Code {
	case itemlink.ItemLinkNotFound:
		return connect.NewError(connect.CodeNotFound, errors.New(msg))
	case itemlink.ItemLinkPermissionDenied:
		return connect.NewError(connect.CodePermissionDenied, errors.New(msg))
	default:
		return connect.NewError(connect.CodeInternal, errors.New(msg))
	}
}

// encodeGuidanceOptions JSON-encodes a repeated-string options field into the
// string column domain.CreateGuidanceRequestInput.Options expects; "" for
// no options (matches GuidanceRequestData.Options' "empty/absent for the
// other two [question] types" convention).
func encodeGuidanceOptions(opts []string) string {
	if len(opts) == 0 {
		return ""
	}
	b, err := json.Marshal(opts)
	if err != nil {
		return ""
	}
	return string(b)
}

// DecodeGuidanceOptions is encodeGuidanceOptions' inverse, tolerant of an
// empty or malformed column (never fails the read).
func DecodeGuidanceOptions(raw string) []string {
	if raw == "" {
		return nil
	}
	var opts []string
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		return nil
	}
	return opts
}

// guidanceRequestToProto converts the repository's plain data view into the
// wire message.
func guidanceRequestToProto(d *domain.GuidanceRequestData) *sessionv1.GuidanceRequest {
	out := &sessionv1.GuidanceRequest{
		Id:           d.ID,
		Scope:        string(d.Scope),
		SessionUuid:  d.SessionUUID,
		QuestionText: d.QuestionText,
		QuestionType: string(d.QuestionType),
		Options:      DecodeGuidanceOptions(d.Options),
		Answer:       d.Answer,
		CreatedAt:    timestamppb.New(d.CreatedAt),
		Status:       string(d.Status()),
	}
	if d.ItemID != nil {
		itemID := d.ItemID.String()
		out.ItemId = &itemID
	}
	if d.NotifiedAt != nil {
		out.NotifiedAt = timestamppb.New(*d.NotifiedAt)
	}
	if d.AnsweredAt != nil {
		out.AnsweredAt = timestamppb.New(*d.AnsweredAt)
	}
	if d.CancelledAt != nil {
		out.CancelledAt = timestamppb.New(*d.CancelledAt)
	}
	questionkit.SetGuidanceMirrorFields(out, d)
	setAskFields(out, d)
	return out
}

// checkCreateGuidanceRequestOwnership applies the scope-appropriate
// ownership check for CreateGuidanceRequest:
//   - scope == "backlog-item": callerUUID must be linked to itemID, via the
//     SAME itemlink.ResolveItemLink helper server/mcp's resolveItemLink wraps,
//     so the rejection is identical to every other mutating backlog MCP tool
//     (AC6).
//   - scope == "session": callerUUID must equal sessionUUID — a session may
//     only open a session-scoped question about itself.
//   - scope == "standalone": no check (human-only surface, matches
//     requirements.md's security classification).
func (s *GuidanceRequestService) checkCreateGuidanceRequestOwnership(ctx context.Context, scope domain.RequestScope, itemID, sessionUUID, callerUUID string) error {
	switch scope {
	case domain.RequestScopeBacklogItem:
		if itemID == "" {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("item_id is required for scope=backlog-item"))
		}
		if _, linkErr := itemlink.ResolveItemLink(ctx, s.storage, callerUUID, itemID); linkErr != nil {
			return connectErrorForItemLink(linkErr)
		}
	case domain.RequestScopeSession:
		if sessionUUID == "" {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("session_uuid is required for scope=session"))
		}
		if callerUUID != sessionUUID {
			return connect.NewError(connect.CodePermissionDenied,
				fmt.Errorf("caller session %s may not create a guidance request scoped to a different session %s", callerUUID, sessionUUID))
		}
	case domain.RequestScopeStandalone:
		// No ownership check — human-only surface.
	}
	return nil
}

// parseCreateGuidanceRequestFields validates scope/question_type and parses
// item_id, split out of CreateGuidanceRequest to keep that handler under the
// house function-length gate.
func parseCreateGuidanceRequestFields(msg *sessionv1.CreateGuidanceRequestRequest) (domain.RequestScope, domain.QuestionType, *uuid.UUID, error) {
	scope := domain.RequestScope(msg.GetScope())
	if !scope.IsValid() {
		return "", "", nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid scope %q", msg.GetScope()))
	}
	questionType := domain.QuestionType(msg.GetQuestionType())
	if !questionType.IsValid() {
		return "", "", nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid question_type %q", msg.GetQuestionType()))
	}
	var itemID *uuid.UUID
	if id := msg.GetItemId(); id != "" {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return "", "", nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid item_id: %w", err))
		}
		itemID = &parsed
	}
	return scope, questionType, itemID, nil
}

// CreateGuidanceRequest creates a new durable question (or resolves to a
// pre-existing identical open one — see EntRepository.CreateGuidanceRequest's
// doc comment), after checkCreateGuidanceRequestOwnership's scope-appropriate
// ownership check passes.
// +api: guidance-request:create
func (s *GuidanceRequestService) CreateGuidanceRequest(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateGuidanceRequestRequest],
) (*connect.Response[sessionv1.CreateGuidanceRequestResponse], error) {
	msg := req.Msg
	scope, questionType, itemID, err := parseCreateGuidanceRequestFields(msg)
	if err != nil {
		return nil, err
	}
	if err := s.checkCreateGuidanceRequestOwnership(ctx, scope, msg.GetItemId(), msg.GetSessionUuid(), msg.GetCallerSessionUuid()); err != nil {
		return nil, err
	}

	if domain.ImpersonatesOwnerAction(msg.GetQuestionText()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("question_text must not start with an owner-action or waiver marker"))
	}

	// Cap is a caller-supplied parameter (domain.CreateGuidanceRequestInput.Cap),
	// not something CreateGuidanceRequest reads from config itself — see that
	// field's doc comment. 0 falls back to domain.DefaultGuidanceRequestPendingCap
	// until Phase 4 wires config.GetGuidanceRequestPendingCap() through here.
	data, err := s.storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope:        scope,
		ItemID:       itemID,
		SessionUUID:  msg.GetSessionUuid(),
		QuestionText: msg.GetQuestionText(),
		QuestionType: questionType,
		Options:      encodeGuidanceOptions(msg.GetOptions()),
		Cap:          0,
	})
	if err != nil {
		if errors.Is(err, domain.ErrPendingCapExceeded) {
			return nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&sessionv1.CreateGuidanceRequestResponse{Request: s.toProto(data)}), nil
}

// AnswerGuidanceRequest records a human's answer. No ownership check — this
// is a human-only, single-operator-deployment surface (requirements.md's
// Security classification). If the request was already answered or
// cancelled, applied is false and the response reflects that CURRENT
// persisted state instead of a conflict error, per ux.md's "answer-to-
// already-answered returns the actual answer" requirement. On applied==true,
// notifyAnswered durably records the notification so the originating
// session/LLM can discover the answer even if nothing was listening live
// (AC2) — a fresh/resumed session can also always fall back to
// GetGuidanceRequest, which is durable on its own.
//
// +api: guidance-request:answer
func (s *GuidanceRequestService) AnswerGuidanceRequest(
	ctx context.Context,
	req *connect.Request[sessionv1.AnswerGuidanceRequestRequest],
) (*connect.Response[sessionv1.AnswerGuidanceRequestResponse], error) {
	id, err := uuid.Parse(req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid id: %w", err))
	}

	if launch.IsAgentRequest(req.Header()) {
		ctx = domain.WithAcActor(ctx, domain.AcActor{Class: domain.AcActorAgentSession, Source: "api"})
	}
	data, applied, notApplied, err := s.answer(ctx, id.String(), req.Msg.GetAnswer(), HumanAnswerer(), req.Msg.GetFreeForm())
	if errors.Is(err, errTypedWaiveResponse) {
		return nil, errTypedWaiveResponse
	}
	if errors.Is(err, errBatchedAsk) {
		return nil, errBatchedAsk
	}
	if middleware.IsOwnerSignInRequired(err) {
		return nil, err
	}
	if errors.Is(err, domain.ErrAnswererForbidden) {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&sessionv1.AnswerGuidanceRequestResponse{
		Request:          s.toProto(data),
		Applied:          applied,
		NotAppliedReason: notApplied,
	}), nil
}

// GetGuidanceRequest reads a single GuidanceRequest by id. No ownership
// check on read — matches this codebase's low-security-classification
// posture for guidance-request reads (see server/mcp's get_guidance_request).
// +api: guidance-request:get
func (s *GuidanceRequestService) GetGuidanceRequest(
	ctx context.Context,
	req *connect.Request[sessionv1.GetGuidanceRequestRequest],
) (*connect.Response[sessionv1.GetGuidanceRequestResponse], error) {
	id, err := uuid.Parse(req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid id: %w", err))
	}
	data, err := s.storage.GetGuidanceRequest(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&sessionv1.GetGuidanceRequestResponse{Request: s.toProto(data)}), nil
}

// ListGuidanceRequests lists open GuidanceRequests for one (scope, scope_key)
// pair, alongside the pending count and cap (ux.md's "N/cap pending" ask).
// +api: guidance-request:list
func (s *GuidanceRequestService) ListGuidanceRequests(
	ctx context.Context,
	req *connect.Request[sessionv1.ListGuidanceRequestsRequest],
) (*connect.Response[sessionv1.ListGuidanceRequestsResponse], error) {
	scope := domain.RequestScope(req.Msg.GetScope())
	var (
		rows         []*domain.GuidanceRequestData
		pendingCount int
		cap          int
		err          error
	)
	if req.Msg.GetIncludeAnswered() {
		rows, pendingCount, cap, err = s.storage.ListGuidanceRequestsForScope(ctx, scope, req.Msg.GetScopeKey(), 0)
	} else {
		rows, pendingCount, cap, err = s.storage.ListPendingGuidanceRequests(ctx, scope, req.Msg.GetScopeKey(), 0)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	protoRows := make([]*sessionv1.GuidanceRequest, 0, len(rows))
	for _, r := range rows {
		protoRows = append(protoRows, s.toProto(r))
	}
	return connect.NewResponse(&sessionv1.ListGuidanceRequestsResponse{
		Requests:     protoRows,
		PendingCount: int32(pendingCount), //nolint:gosec // bounded by pending-cap, never near int32 overflow
		Cap:          int32(cap),          //nolint:gosec // same
	}), nil
}

// ListAllPendingGuidanceRequests lists every open GuidanceRequest across
// every scope — backs the global nav badge (Epic 7).
// +api: guidance-request:list-all-pending
func (s *GuidanceRequestService) ListAllPendingGuidanceRequests(
	ctx context.Context,
	req *connect.Request[sessionv1.ListAllPendingGuidanceRequestsRequest],
) (*connect.Response[sessionv1.ListAllPendingGuidanceRequestsResponse], error) {
	rows, err := s.storage.ListAllPendingGuidanceRequests(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	protoRows := make([]*sessionv1.GuidanceRequest, 0, len(rows))
	for _, r := range rows {
		protoRows = append(protoRows, s.toProto(r))
	}
	return connect.NewResponse(&sessionv1.ListAllPendingGuidanceRequestsResponse{Requests: protoRows}), nil
}

// ListSavedGuidanceAnswers lists the answers stored for stopped or archived
// sessions. Hook and peer rows are never saved for later (their context dies
// with the session), so only agent-created requests are returned.
// +api: guidance-request:list-saved
func (s *GuidanceRequestService) ListSavedGuidanceAnswers(
	ctx context.Context,
	_ *connect.Request[sessionv1.ListSavedGuidanceAnswersRequest],
) (*connect.Response[sessionv1.ListSavedGuidanceAnswersResponse], error) {
	rows, err := s.storage.ListGuidanceByDelivery(ctx, "", domain.DeliveryStateSavedForLater)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := make([]*sessionv1.GuidanceRequest, 0, len(rows))
	for _, r := range rows {
		if r.Source == domain.QuestionSourceAgentMCP {
			out = append(out, s.toProto(r))
		}
	}
	return connect.NewResponse(&sessionv1.ListSavedGuidanceAnswersResponse{Requests: out}), nil
}
