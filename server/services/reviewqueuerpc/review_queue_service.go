// Package reviewqueuerpc handles the review-queue RPCs that SessionService
// delegates to. The reactive manager that streams them lives in server/reviewqueue.
package reviewqueuerpc

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/server/services/approvalkit"
	"github.com/tstapler/stapler-squad/server/services/internal/streammetrics"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/adapters"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ReviewQueueService handles all review-queue-related RPC methods, extracted
// from the monolithic SessionService for separation of concerns.
//
// Dependencies it owns (moved out of SessionService):
//   - reviewQueue:      stateful queue managed by ReviewQueuePoller
//   - reactiveQueueMgr: streams live review queue events to clients
//
// Dependencies it borrows (still on SessionService, passed via setters):
//   - storage:           needed by AcknowledgeSession to persist ack timestamps
//   - reviewQueuePoller: needed by AcknowledgeSession to refresh poller refs
//   - eventBus:          needed by AcknowledgeSession and LogUserInteraction
type ReviewQueueService struct {
	reviewQueue      *queuepkg.ReviewQueue
	reactiveQueueMgr ReactiveQueueManager

	// Borrowed from SessionService — set via Set* methods after construction.
	storage           *session.Storage
	reviewQueuePoller *session.ReviewQueuePoller
	eventBus          *events.EventBus
	approvalStore     *approvalkit.ApprovalStore
}

// NewReviewQueueService creates a ReviewQueueService with the required state.
func NewReviewQueueService(
	reviewQueue *queuepkg.ReviewQueue,
	storage *session.Storage,
	eventBus *events.EventBus,
) *ReviewQueueService {
	return &ReviewQueueService{
		reviewQueue: reviewQueue,
		storage:     storage,
		eventBus:    eventBus,
	}
}

// SetReactiveQueueManager injects the ReactiveQueueManager (dependency injection).
// Must be called before WatchReviewQueue is used.
func (rqs *ReviewQueueService) SetReactiveQueueManager(mgr ReactiveQueueManager) {
	rqs.reactiveQueueMgr = mgr
}

// GetReactiveQueueManager returns the injected ReactiveQueueManager, or nil if not set.
func (rqs *ReviewQueueService) GetReactiveQueueManager() ReactiveQueueManager {
	return rqs.reactiveQueueMgr
}

// SetReviewQueuePoller injects the ReviewQueuePoller used to refresh instance
// references after acknowledgement.
func (rqs *ReviewQueueService) SetReviewQueuePoller(poller *session.ReviewQueuePoller) {
	rqs.reviewQueuePoller = poller
}

// SetApprovalStore injects the ApprovalStore for enriching APPROVAL_PENDING items
// with their pending_approval_id metadata.
func (rqs *ReviewQueueService) SetApprovalStore(store *approvalkit.ApprovalStore) {
	rqs.approvalStore = store
}

// GetQueue returns the underlying ReviewQueue for wiring reactive components.
func (rqs *ReviewQueueService) GetQueue() *queuepkg.ReviewQueue {
	return rqs.reviewQueue
}

// ---------------------------------------------------------------------------
// RPC methods
// ---------------------------------------------------------------------------

// GetReviewQueue returns sessions needing user attention with priority ordering.
// Uses the global stateful queue managed by ReviewQueuePoller, with optional filtering.
func (rqs *ReviewQueueService) GetReviewQueue(
	ctx context.Context,
	req *connect.Request[sessionv1.GetReviewQueueRequest],
) (*connect.Response[sessionv1.GetReviewQueueResponse], error) {
	allItems := rqs.reviewQueue.List()

	filteredItems := make([]*queuepkg.ReviewItem, 0, len(allItems))
	for _, item := range allItems {
		if req.Msg.PriorityFilter != nil {
			targetPriority := adapters.ProtoToPriority(*req.Msg.PriorityFilter)
			if item.Priority != targetPriority {
				continue
			}
		}
		if req.Msg.ReasonFilter != nil {
			targetReason := adapters.ProtoToAttentionReason(*req.Msg.ReasonFilter)
			if item.Reason != targetReason {
				continue
			}
		}
		filteredItems = append(filteredItems, item)
	}

	queue := queuepkg.NewReviewQueue()
	for _, item := range filteredItems {
		queue.Add(item)
	}

	// Build approvalID enrichment map before converting so the adapter can
	// inject pending_approval_id at construction time — no post-conversion
	// mutation needed (which would race across concurrent RPC calls).
	var approvalIDs map[string]string
	if rqs.approvalStore != nil {
		for _, item := range filteredItems {
			if item.Reason == queuepkg.ReasonApprovalPending {
				if id := rqs.pendingApprovalID(item); id != "" {
					if approvalIDs == nil {
						approvalIDs = make(map[string]string)
					}
					approvalIDs[item.SessionID] = id
				}
			}
		}
	}

	protoQueue := adapters.ReviewQueueToProto(queue, approvalIDs)

	return connect.NewResponse(&sessionv1.GetReviewQueueResponse{
		ReviewQueue: protoQueue,
	}), nil
}

// pendingApprovalID returns the approval the item's buttons should resolve, keeping the one
// the item already names while it is still pending. Items are keyed by Title but approvals
// by the session's UUID (Title only for sessions without one).
func (rqs *ReviewQueueService) pendingApprovalID(item *queuepkg.ReviewItem) string {
	var pending []*approvalkit.PendingApproval
	if rqs.reviewQueuePoller != nil {
		if inst := rqs.reviewQueuePoller.FindInstance(item.SessionID); inst != nil {
			if uuid := inst.Snapshot().UUID; uuid != "" {
				pending = rqs.approvalStore.GetBySession(uuid)
			}
		}
	}
	if len(pending) == 0 {
		pending = rqs.approvalStore.GetBySession(item.SessionID)
	}
	best, bestScore := "", -1
	for _, a := range pending {
		score := 0
		if !a.Orphaned {
			score += 2 // a live approval beats any restored one
		}
		if a.ID == item.Metadata["pending_approval_id"] {
			score++
		}
		if score > bestScore {
			best, bestScore = a.ID, score
		}
	}
	return best
}

// AcknowledgeSession marks a session as acknowledged in the review queue.
// The session won't reappear in the queue until it receives an update.
func (rqs *ReviewQueueService) AcknowledgeSession(
	ctx context.Context,
	req *connect.Request[sessionv1.AcknowledgeSessionRequest],
) (*connect.Response[sessionv1.AcknowledgeSessionResponse], error) {
	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}

	// Always remove from the in-memory review queue immediately.
	// This handles sessions with IDs that don't match any stored instance
	// (e.g., external sessions, or sessions with corrupt IDs from the TTY detection bug).
	rqs.reviewQueue.Remove(req.Msg.Id)

	// Look up the live in-memory instance from the poller first. This avoids calling
	// LoadInstances(), which constructs fresh Instance objects from the database and
	// discards the live PTY/controller state held by instances already in the poller.
	var instance *instance.Instance
	if rqs.reviewQueuePoller != nil {
		instance = rqs.reviewQueuePoller.FindInstance(req.Msg.Id)
	}

	if instance == nil {
		// Session is not in the poller (external session, unknown ID, or poller not wired).
		// Fall back to a direct storage lookup so we can still persist the ack timestamp.
		dataSlice, err := rqs.storage.ListInstanceData()
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list instances: %w", err))
		}
		sessionTitle := ""
		for _, data := range dataSlice {
			if data.Title == req.Msg.Id || data.UUID == req.Msg.Id {
				sessionTitle = data.Title
				break
			}
		}
		if sessionTitle == "" {
			log.Info("[ReviewQueue] AcknowledgeSession: session not found in storage, removed from queue", "session", req.Msg.Id)
			return connect.NewResponse(&sessionv1.AcknowledgeSessionResponse{
				Success: true,
				Message: fmt.Sprintf("Session '%s' removed from review queue", req.Msg.Id),
			}), nil
		}
		// Persist the acknowledged timestamp using Title (the storage key), not the client-supplied ID.
		if err := rqs.storage.UpdateInstanceAcknowledged(sessionTitle); err != nil {
			log.Warn("[ReviewQueue] AcknowledgeSession: failed to persist ack", "session", req.Msg.Id, "err", err)
		}
		rqs.eventBus.Publish(events.NewSessionAcknowledgedEvent(req.Msg.Id, "user_acknowledged"))
		return connect.NewResponse(&sessionv1.AcknowledgeSessionResponse{
			Success: true,
			Message: fmt.Sprintf("Session '%s' acknowledged and removed from review queue", req.Msg.Id),
		}), nil
	}

	// Update the live instance in-place — no LoadInstances() required.
	instance.MarkAcknowledged()

	// Persist only this instance. UpdateInstance does a targeted UPDATE by title.
	if err := rqs.storage.UpdateInstance(instance); err != nil {
		log.Warn("[ReviewQueue] AcknowledgeSession: failed to persist ack", "session", instance.Title, "err", err)
	}

	log.Info("[ReviewQueue] AcknowledgeSession: acknowledged live instance", "session", instance.Title)
	rqs.eventBus.Publish(events.NewSessionAcknowledgedEvent(instance.Title, "user_acknowledged"))

	return connect.NewResponse(&sessionv1.AcknowledgeSessionResponse{
		Success: true,
		Message: fmt.Sprintf("Session '%s' acknowledged and removed from review queue", req.Msg.Id),
	}), nil
}

// WatchReviewQueue streams real-time review queue events.
func (rqs *ReviewQueueService) WatchReviewQueue(
	ctx context.Context,
	req *connect.Request[sessionv1.WatchReviewQueueRequest],
	stream *connect.ServerStream[sessionv1.ReviewQueueEvent],
) error {
	if rqs.reactiveQueueMgr == nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("reactive queue manager not initialized"))
	}

	done := streammetrics.TrackOpenStream("WatchReviewQueue")
	defer done()

	filters := &WatchReviewQueueFilters{
		PriorityFilter:    convertProtoPriorities(req.Msg.PriorityFilter),
		ReasonFilter:      convertProtoReasons(req.Msg.ReasonFilter),
		SessionIDs:        req.Msg.SessionIds,
		IncludeStatistics: req.Msg.IncludeStatistics,
		InitialSnapshot:   req.Msg.InitialSnapshot,
	}

	eventCh, clientID := rqs.reactiveQueueMgr.AddStreamClient(ctx, filters)
	defer rqs.reactiveQueueMgr.RemoveStreamClient(clientID)

	heartbeat := time.NewTicker(events.HeartbeatInterval)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			if err := stream.Send(&sessionv1.ReviewQueueEvent{Timestamp: timestamppb.Now(), Heartbeat: true}); err != nil {
				return fmt.Errorf("failed to send review queue heartbeat: %w", err)
			}
		case event, ok := <-eventCh:
			if !ok {
				return nil
			}
			if err := stream.Send(event); err != nil {
				return err
			}
		}
	}
}

// LogUserInteraction logs a user interaction event for audit trail and analytics.
func (rqs *ReviewQueueService) LogUserInteraction(
	ctx context.Context,
	req *connect.Request[sessionv1.LogUserInteractionRequest],
) (*connect.Response[sessionv1.LogUserInteractionResponse], error) {
	sessionID := ""
	if req.Msg.SessionId != nil {
		sessionID = *req.Msg.SessionId
	}
	interactionType := req.Msg.InteractionType
	interactionCtx := ""
	if req.Msg.Context != nil {
		interactionCtx = *req.Msg.Context
	}
	notificationID := ""
	if req.Msg.NotificationId != nil {
		notificationID = *req.Msg.NotificationId
	}

	fields := map[string]interface{}{
		"interaction_type": interactionType.String(),
		"timestamp":        time.Now().Format(time.RFC3339),
	}
	if sessionID != "" {
		fields["session_id"] = sessionID
	}
	if interactionCtx != "" {
		fields["context"] = interactionCtx
	}
	if notificationID != "" {
		fields["notification_id"] = notificationID
	}
	if req.Msg.Metadata != nil {
		for key, value := range req.Msg.Metadata {
			fields["meta_"+key] = value
		}
	}

	log.InfoS("User Interaction", fields)

	if rqs.eventBus != nil {
		rqs.eventBus.Publish(events.NewUserInteractionEvent(sessionID, interactionType.String(), interactionCtx))
	}

	return connect.NewResponse(&sessionv1.LogUserInteractionResponse{
		Success: true,
	}), nil
}

// ---------------------------------------------------------------------------
// Review queue filter types and helpers
// ---------------------------------------------------------------------------

// WatchReviewQueueFilters contains filters for review queue event streaming.
type WatchReviewQueueFilters struct {
	PriorityFilter    []queuepkg.Priority
	ReasonFilter      []queuepkg.AttentionReason
	SessionIDs        []string
	IncludeStatistics bool
	InitialSnapshot   bool
}

// Implement FilterProvider interface for type-safe conversion.
func (f *WatchReviewQueueFilters) GetPriorityFilter() []queuepkg.Priority {
	return f.PriorityFilter
}

func (f *WatchReviewQueueFilters) GetReasonFilter() []queuepkg.AttentionReason {
	return f.ReasonFilter
}

func (f *WatchReviewQueueFilters) GetSessionIDs() []string {
	return f.SessionIDs
}

func (f *WatchReviewQueueFilters) GetIncludeStatistics() bool {
	return f.IncludeStatistics
}

func (f *WatchReviewQueueFilters) GetInitialSnapshot() bool {
	return f.InitialSnapshot
}

// convertProtoPriorities converts proto Priority values to internal session.Priority.
func convertProtoPriorities(protoPriorities []sessionv1.Priority) []queuepkg.Priority {
	result := make([]queuepkg.Priority, 0, len(protoPriorities))
	for _, p := range protoPriorities {
		switch p {
		case sessionv1.Priority_PRIORITY_URGENT:
			result = append(result, queuepkg.PriorityUrgent)
		case sessionv1.Priority_PRIORITY_HIGH:
			result = append(result, queuepkg.PriorityHigh)
		case sessionv1.Priority_PRIORITY_MEDIUM:
			result = append(result, queuepkg.PriorityMedium)
		case sessionv1.Priority_PRIORITY_LOW:
			result = append(result, queuepkg.PriorityLow)
		}
	}
	return result
}

// convertProtoReasons converts proto AttentionReason values to internal session.AttentionReason.
func convertProtoReasons(protoReasons []sessionv1.AttentionReason) []queuepkg.AttentionReason {
	result := make([]queuepkg.AttentionReason, 0, len(protoReasons))
	for _, r := range protoReasons {
		switch r {
		case sessionv1.AttentionReason_ATTENTION_REASON_APPROVAL_PENDING:
			result = append(result, queuepkg.ReasonApprovalPending)
		case sessionv1.AttentionReason_ATTENTION_REASON_INPUT_REQUIRED:
			result = append(result, queuepkg.ReasonInputRequired)
		case sessionv1.AttentionReason_ATTENTION_REASON_ERROR_STATE:
			result = append(result, queuepkg.ReasonErrorState)
		case sessionv1.AttentionReason_ATTENTION_REASON_IDLE_TIMEOUT:
			result = append(result, queuepkg.ReasonIdleTimeout)
		case sessionv1.AttentionReason_ATTENTION_REASON_TASK_COMPLETE:
			result = append(result, queuepkg.ReasonTaskComplete)
		}
	}
	return result
}

// ReactiveQueueManager is an interface to avoid circular dependencies.
// The actual implementation is in server/reviewqueue/review_queue_manager.go
type ReactiveQueueManager interface {
	AddStreamClient(ctx context.Context, filters interface{}) (<-chan *sessionv1.ReviewQueueEvent, string)
	RemoveStreamClient(clientID string)
	OnControllerStatusChange(inst *instance.Instance, newStatus detection.DetectedStatus)
}
