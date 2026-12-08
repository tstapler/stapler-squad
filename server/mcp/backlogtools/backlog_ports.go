package backlogtools

import (
	"context"

	"connectrpc.com/connect"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/hostclaim"
)

// AutoReopener transitions a backlog item back to in_progress and respawns work
// after a failed review verdict. *backlogsvc.BacklogService and a test fake are its
// two implementations.
type AutoReopener interface {
	AutoReopenAfterFailedReview(ctx context.Context, itemID string) error
}

// BacklogRPC is the slice of the backlog service the backlog, claim and stuck-report
// tools call. *backlogsvc.BacklogService and a test fake are its two implementations.
// It satisfies claimCheckService, which the claim tool takes as its own narrower port.
type BacklogRPC interface {
	LookupCrossHostClaim(ctx context.Context, externalURL string) (hostclaim.ClaimVerdict, error)
	MaybeTriggerTriage(ctx context.Context, itemID string, skipTriage bool, repoPath string) bool
	IsTriageLive(itemID string) bool
	EnterpriseHosts() []string
	BlockedCleanups() []session.BlockedItem
	ListBacklogItems(context.Context, *connect.Request[sessionv1.ListBacklogItemsRequest]) (*connect.Response[sessionv1.ListBacklogItemsResponse], error)
	AttachSessionToItem(context.Context, *connect.Request[sessionv1.AttachSessionToItemRequest]) (*connect.Response[sessionv1.AttachSessionToItemResponse], error)
	AddBacklogItemDependency(context.Context, *connect.Request[sessionv1.AddBacklogItemDependencyRequest]) (*connect.Response[sessionv1.AddBacklogItemDependencyResponse], error)
	RemoveBacklogItemDependency(context.Context, *connect.Request[sessionv1.RemoveBacklogItemDependencyRequest]) (*connect.Response[sessionv1.RemoveBacklogItemDependencyResponse], error)
	CreateEpicIntegrationChild(context.Context, *connect.Request[sessionv1.CreateEpicIntegrationChildRequest]) (*connect.Response[sessionv1.CreateEpicIntegrationChildResponse], error)
	TriggerTriage(context.Context, *connect.Request[sessionv1.TriggerTriageRequest]) (*connect.Response[sessionv1.TriggerTriageResponse], error)
	TransitionBacklogItemStatus(context.Context, *connect.Request[sessionv1.TransitionBacklogItemStatusRequest]) (*connect.Response[sessionv1.TransitionBacklogItemStatusResponse], error)
	// Epic decomposition: CreateEpicChild stores a child for the epic's planner,
	// ProposeDiscoveredWork records work a child found and re-plans its epic, and
	// OnChildCriteriaAmbiguous routes a child's clarification question to its epic.
	CreateEpicChild(ctx context.Context, data backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error)
	ProposeDiscoveredWork(ctx context.Context, data backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error)
	OnChildCriteriaAmbiguous(ctx context.Context, child *backlogdto.BacklogItemData, questionID, detail string)
	// LockEpicChildStart is the epic hold a tool applies, and keeps locked, while it moves a
	// child to in_progress.
	LockEpicChildStart(ctx context.Context, item *backlogdto.BacklogItemData) (unlock func(), err error)
}

// ReviewCompletionSignaler allows the MCP handler to stop an AutonomousDriver
// after submit_review_verdict completes. The stop call is belt-and-suspenders;
// the LLM orchestrator will also detect completion from the terminal tail.
// Note: Stop() fires fireCompletion(Stuck=true), but the role-aware callback
// skips all status transitions for SessionRoleReview, so this is safe.
type ReviewCompletionSignaler interface {
	StopDriverForSession(sessionTitle string)
}

// ReviewTrigger allows the MCP handler to spawn a review gate immediately when
// request_review is called, instead of waiting for the next ReconcileStuck tick
// (up to 60s later). Implemented by SessionService, which delegates to the
// BacklogLifecycleListener wired via SetReviewGateTrigger.
type ReviewTrigger interface {
	TriggerReviewForSession(sessionUUID string)
}
