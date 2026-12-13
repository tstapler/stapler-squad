package backlogsvc

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogproto"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/epicflow"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
)

// maxIntegrationSiblings bounds the per-call lookups and inserts.
const maxIntegrationSiblings = 200

// CreateEpicIntegrationChild exposes OnEpicPlanningComplete to the epic planning flow.
// +api: backlog:create-epic-integration-child
func (s *BacklogService) CreateEpicIntegrationChild(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateEpicIntegrationChildRequest],
) (*connect.Response[sessionv1.CreateEpicIntegrationChildResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if len(req.Msg.SiblingItemIds) > maxIntegrationSiblings {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("at most %d sibling_item_ids", maxIntegrationSiblings))
	}
	if epic, getErr := s.storage.GetBacklogItem(ctx, req.Msg.EpicItemId); getErr == nil && epic.ItemType == epicplan.ItemTypeEpic {
		if err := refuseAgentSession(ctx, req.Header(), req.Peer().Addr, "finalize an epic plan"); err != nil {
			return nil, err
		}
		return s.completeEpicPlanningRPC(ctx, epic)
	}
	child, err := s.OnEpicPlanningComplete(ctx, req.Msg.EpicItemId, req.Msg.SiblingItemIds)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if child == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("no integration child created: the epic_integration_child_enabled flag is off or the epic has no e2e: acceptance criterion or done_command_template"))
	}
	pb := backlogproto.BacklogItemToProto(child, s.engine, s.buildCostLookup())
	s.attachDependencies(ctx, pb)
	return connect.NewResponse(&sessionv1.CreateEpicIntegrationChildResponse{Item: pb}), nil
}

// completeEpicPlanningRPC serves CreateEpicIntegrationChild for an epic-type item: the epic's own
// children (parent_id) are the siblings, and the plan rules are checked first. The
// epic_integration_child_enabled flag does not apply, since an epic always gets an integration
// check. Called while no planner runs, it is the owner finalizing the plan.
func (s *BacklogService) completeEpicPlanningRPC(ctx context.Context, epic *backlogdto.BacklogItemData) (*connect.Response[sessionv1.CreateEpicIntegrationChildResponse], error) {
	if !s.epicItemsEnabled() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, epicflow.ErrDisabled)
	}
	out, err := s.CompleteEpicPlanning(ctx, epic.ID)
	if err != nil {
		return nil, connect.NewError(epicErrorCode(err), err)
	}
	if !s.epicFlow.Busy(epic.ID) && !s.IsTriageLive(epic.ID) {
		if _, err := s.finalizeEpicPlan(ctx, epic.ID, epic.PlanVersion); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		s.dispatchEpicsSoon()
	}
	child, err := s.storage.GetBacklogItem(ctx, out.IntegrationChildID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("load integration child: %w", err))
	}
	pb := backlogproto.BacklogItemToProto(child, s.engine, s.buildCostLookup())
	s.attachDependencies(ctx, pb)
	return connect.NewResponse(&sessionv1.CreateEpicIntegrationChildResponse{Item: pb}), nil
}

// refuseAgentSession denies an owner-only epic action to a request that identifies itself as an
// agent session.
func refuseAgentSession(ctx context.Context, h http.Header, peerAddr, action string) error {
	if acActorFromRequest(ctx, h, peerAddr).Class == domain.AcActorAgentSession {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("an agent session cannot %s", action))
	}
	return nil
}

// checkAgentEpicMove limits what an agent may move: never an epic (its status holds or releases
// every child), never an epic child to archived, and a child starts only when its epic lets it.
// The caller calls unlock once the status is written.
func (s *BacklogService) checkAgentEpicMove(ctx context.Context, item *backlogdto.BacklogItemData, to domain.BacklogStatus) (unlock func(), err error) {
	switch {
	case to == domain.BacklogStatusArchived && (item.ItemType == epicplan.ItemTypeEpic || item.ParentID != ""):
		return nil, errors.New("an agent cannot archive an epic or an epic child; the owner can in the web UI")
	case item.ItemType == epicplan.ItemTypeEpic:
		return nil, errors.New("an agent cannot move an epic; the owner can in the web UI")
	case to == domain.BacklogStatusInProgress:
		return s.LockEpicChildStart(ctx, item)
	}
	return func() {}, nil
}

// checkEpicDeletable refuses to delete an epic that has children: a child whose epic is gone is
// held forever.
func (s *BacklogService) checkEpicDeletable(ctx context.Context, itemID string) error {
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil // the delete reports it
	case err != nil:
		return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	case item.ItemType != epicplan.ItemTypeEpic:
		return nil
	}
	children, err := s.storage.Repo.ListEpicChildren(ctx, itemID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list epic children: %w", err))
	}
	if len(children) > 0 {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("epic still has %d child item(s): delete them first, or archive the epic instead", len(children)))
	}
	return nil
}

// checkEpicApproval limits approving an epic's plan to its owner, on a validated plan.
func (s *BacklogService) checkEpicApproval(ctx context.Context, req *connect.Request[sessionv1.ApprovePlanRequest], epic *backlogdto.BacklogItemData) error {
	if epic.ItemType != epicplan.ItemTypeEpic {
		return nil
	}
	if err := refuseAgentSession(ctx, req.Header(), req.Peer().Addr, "approve an epic plan"); err != nil {
		return err
	}
	switch {
	case !s.epicItemsEnabled():
		return connect.NewError(connect.CodeFailedPrecondition, epicflow.ErrDisabled)
	case epic.PlanValidatedVersion != epic.PlanVersion:
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("plan_version %d has not passed validation yet; wait for the planner to finish", epic.PlanVersion))
	}
	return nil
}

func epicErrorCode(err error) connect.Code {
	switch {
	case errors.Is(err, epicflow.ErrDisabled), errors.Is(err, ErrEpicPlanInvalid):
		return connect.CodeFailedPrecondition
	default:
		return connect.CodeInvalidArgument
	}
}

// notifyEpic tells the owner about an epic's lifecycle.
func (s *BacklogService) notifyEpic(itemID, title, message string) {
	if s.eventBus == nil {
		return
	}
	s.eventBus.Publish(events.NewNotificationEvent(
		itemID, "", uuid.NewString(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_STATUS_CHANGE),
		notify.DerivePriority(false, false),
		"Epic update",
		fmt.Sprintf("%s: %s", title, message),
		map[string]string{"item_id": itemID},
	))
}
