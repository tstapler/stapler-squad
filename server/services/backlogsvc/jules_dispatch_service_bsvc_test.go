package backlogsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	connect "connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/jules"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/julesrpc"
	"github.com/tstapler/stapler-squad/server/services/sessionports"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

// createTestJulesReadyItemForRPC is createTestJulesReadyItem plus
// SkipPlanning: true — the RPC-level tests below exercise the real
// *BacklogService.transitionWithGuard (not fakeJulesTransitionGuard), which
// additionally enforces "plan approved or skip_planning" before allowing the
// in_progress transition; that gate is orthogonal to what Epic 2.4.3 tests,
// so it's satisfied here rather than exercised.
func createTestJulesReadyItemForRPC(t *testing.T, ctx context.Context, storage *session.Storage, title string) *backlogdto.BacklogItemData {
	t.Helper()
	repoPath := svctest.NewTestJulesRepoWithRemote(t, "https://github.com/tstapler/stapler-squad.git")
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:        title,
		Status:       string(domain.BacklogStatusReady),
		RepoPath:     repoPath,
		SkipPlanning: true,
	})
	require.NoError(t, err)
	return item
}

// newTestBacklogServiceWithJules builds a *BacklogService wired exactly like
// production (server/dependencies.go, Task 2.4.4a): the service itself is
// passed as JulesDispatchService's transitionGuard, since *BacklogService
// satisfies julesTransitionGuard structurally.
func newTestBacklogServiceWithJules(storage *session.Storage, cfg *config.Config, client julesrpc.JulesSessionCreator, sources *jules.JulesSourceRegistry) *BacklogService {
	svc := NewBacklogService(storage, nil, cfg, nil, nil, nil)
	dispatchSvc := julesrpc.NewJulesDispatchService(storage, svc, client, sources, func() *config.Config { return cfg })
	svc.SetJulesDispatcher(dispatchSvc)
	return svc
}

func TestBacklogService_DispatchToJules_should_ReturnItemSessionWithJulesWorkRole_When_RequestValid(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item := createTestJulesReadyItemForRPC(t, ctx, storage, "rpc dispatch success item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	svc := newTestBacklogServiceWithJules(storage, cfg, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	resp, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID,
		Branch: "backlog/item-1",
		Prompt: "Fix the flaky poller test",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.ItemSession)
	assert.Equal(t, string(instance.SessionRoleJulesWork), resp.Msg.ItemSession.SessionRole)
	assert.True(t, strings.HasPrefix(resp.Msg.ItemSession.SessionUuid, "jules-sessions/"),
		"session_uuid must start with jules-sessions/, got %q", resp.Msg.ItemSession.SessionUuid)

	refreshed, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), refreshed.Status)
}

func TestBacklogService_DispatchToJules_should_ReturnInvalidArgument_When_BranchEmpty(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item := svctest.CreateTestJulesReadyItem(t, ctx, storage, "rpc missing branch item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	svc := newTestBacklogServiceWithJules(storage, cfg, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	_, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID,
		Branch: "",
		Prompt: "Fix the flaky poller test",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "pushed to GitHub")
}

func TestBacklogService_DispatchToJules_should_ReturnFailedPrecondition_When_ConcurrencyCeilingReached(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item1 := createTestJulesReadyItemForRPC(t, ctx, storage, "rpc concurrency cap item 1")
	item2 := createTestJulesReadyItemForRPC(t, ctx, storage, "rpc concurrency cap item 2")
	cfg := svctest.NewTestJulesConfig(item1.RepoPath)
	cfg.Jules.EgressAcknowledgedRepos = append(cfg.Jules.EgressAcknowledgedRepos, item2.RepoPath)
	cfg.Jules.MaxConcurrentJulesSessions = 1
	svc := newTestBacklogServiceWithJules(storage, cfg, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	_, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item1.ID,
		Branch: "backlog/item-1",
		Prompt: "First dispatch fills the one slot",
	}))
	require.NoError(t, err, "first dispatch must succeed and consume the only slot")

	_, err = svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item2.ID,
		Branch: "backlog/item-2",
		Prompt: "Second dispatch must be rejected by the cap",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestBacklogService_DispatchToJules_should_ReturnFailedPreconditionPointingAtSettings_When_JulesDisabled(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item := svctest.CreateTestJulesReadyItem(t, ctx, storage, "rpc disabled item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	cfg.Jules.Enabled = false
	svc := newTestBacklogServiceWithJules(storage, cfg, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	_, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID,
		Branch: "backlog/item-1",
		Prompt: "Should be rejected because Jules is disabled",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "Settings")
	assert.Contains(t, err.Error(), "Jules")
}

func TestBacklogService_DispatchToJules_should_ReturnFailedPreconditionDirectingToDispatchDialog_When_RepoNotAcknowledged(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item := svctest.CreateTestJulesReadyItem(t, ctx, storage, "rpc unacknowledged repo item")
	cfg := &config.Config{Jules: config.JulesConfig{
		Enabled:                    true,
		MaxConcurrentJulesSessions: 2,
		MaxJulesSessionsPerDay:     15,
		// EgressAcknowledgedRepos deliberately left empty — item.RepoPath was
		// never confirmed via ConfirmEgressConsent.
	}}
	svc := newTestBacklogServiceWithJules(storage, cfg, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	_, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID,
		Branch: "backlog/item-1",
		Prompt: "Should be rejected — repo not acknowledged for cloud egress",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "dispatch dialog")
}

func TestBacklogService_DispatchToJules_should_GenerateBranchAndReturnIt_When_CreateIfMissingAndNoBranch(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()

	item := createTestJulesReadyItemForRPC(t, ctx, storage, "rpc auto branch item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	svc := NewBacklogService(storage, nil, cfg, nil, nil, nil)
	dispatchSvc := julesrpc.NewJulesDispatchService(storage, svc, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return cfg })
	dispatchSvc.SetBranchCreator(func(context.Context, githubpkg.RepoRef, string) (bool, error) { return true, nil })
	svc.SetJulesDispatcher(dispatchSvc)

	resp, err := svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID, Prompt: "do it", CreateBranchIfMissing: true,
	}))

	require.NoError(t, err)
	assert.Equal(t, string(jules.SuggestBranchName(item.ID)), resp.Msg.CreatedBranch)
}

func TestBacklogService_DispatchToJules_should_RefuseBeforeBilling_When_ItemCannotStart(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.BacklogStatus{domain.BacklogStatusIdea, domain.BacklogStatusReview, domain.BacklogStatusReady} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			storage := svctest.CreateTestStorage(t)
			ctx := t.Context()
			// SkipPlanning stays false, so even the ready item has no approved plan.
			item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
				Title: "not startable", Status: string(status),
				RepoPath: svctest.NewTestJulesRepoWithRemote(t, "https://github.com/tstapler/stapler-squad.git"),
			})
			require.NoError(t, err)
			client := &svctest.FakeJulesSessionCreator{}
			svc := newTestBacklogServiceWithJules(storage, svctest.NewTestJulesConfig(item.RepoPath), client, svctest.NewTestJulesSourceRegistry())

			_, err = svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
				ItemId: item.ID, Branch: "backlog/item-1", Prompt: "do it",
			}))

			assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			assert.Zero(t, client.CallCount())
		})
	}
}

func TestBacklogService_DispatchToJules_should_Succeed_When_ItemAlreadyInProgress(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "in progress", Status: string(domain.BacklogStatusInProgress), SkipPlanning: true,
		RepoPath: svctest.NewTestJulesRepoWithRemote(t, "https://github.com/tstapler/stapler-squad.git"),
	})
	require.NoError(t, err)
	svc := newTestBacklogServiceWithJules(storage, svctest.NewTestJulesConfig(item.RepoPath), &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry())

	_, err = svc.DispatchToJules(ctx, connect.NewRequest(&sessionv1.DispatchToJulesRequest{
		ItemId: item.ID, Branch: "backlog/item-1", Prompt: "do it",
	}))

	require.NoError(t, err)
}

func TestBacklogService_CheckStartable_should_Refuse_When_EpicOrLocalSessionRunning(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	svc := NewBacklogService(storage, nil, &config.Config{}, nil, nil, nil)

	item := createTestJulesReadyItemForRPC(t, ctx, storage, "running local session item")
	require.NoError(t, svc.CheckStartable(ctx, item))

	epic := *item
	epic.ItemType = epicplan.ItemTypeEpic
	require.ErrorContains(t, svc.CheckStartable(ctx, &epic), "epic")

	_, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "local-work", SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	require.NoError(t, svc.CheckStartable(ctx, item), "a ready item dispatches as before")
	running := *item
	running.Status = string(domain.BacklogStatusInProgress)
	assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(svc.CheckStartable(ctx, &running)))
}

func TestBacklogService_ReserveStart_should_RefuseSecondReservation_UntilReleased(t *testing.T) {
	t.Parallel()
	svc := NewBacklogService(svctest.CreateTestStorage(t), nil, &config.Config{}, nil, nil, nil)
	item := &backlogdto.BacklogItemData{ID: "item-1"}

	release, err := svc.ReserveStart(item)
	require.NoError(t, err)
	_, err = svc.ReserveStart(item)
	require.Error(t, err)

	release()
	release, err = svc.ReserveStart(item)
	require.NoError(t, err)
	release()
}

func TestBacklogService_claimUnlessEpicHeld_should_SkipItem_While_JulesHoldsTheStartReservation(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	creator := &mockSessionCreator{}
	svc := NewBacklogService(storage, creator, &config.Config{}, nil, nil, nil)
	item := createTestJulesReadyItemForRPC(t, ctx, storage, "reserved item")

	release, err := svc.ReserveStart(item)
	require.NoError(t, err)
	defer release()

	assert.False(t, svc.claimUnlessEpicHeld(ctx, *item, false, epicSweepCache{}))
	assert.Zero(t, creator.callCount(), "no session may be started")

	_, err = svc.AttachSessionToItem(ctx, connect.NewRequest(&sessionv1.AttachSessionToItemRequest{
		ItemId: item.ID, SessionUuid: "some-session",
	}))
	assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	refreshed, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReady), refreshed.Status, "the sweep must not claim it")
}

func TestBacklogService_CheckStartable_should_ApplyThePlanGate_When_ItemInProgress(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	svc := NewBacklogService(storage, nil, &config.Config{}, nil, nil, nil)
	item := createTestJulesReadyItemForRPC(t, ctx, storage, "unplanned in progress item")

	item.Status = string(domain.BacklogStatusInProgress)
	require.NoError(t, svc.CheckStartable(ctx, item))
	item.SkipPlanning = false
	require.ErrorContains(t, svc.CheckStartable(ctx, item), "approve the plan")
}

type everythingLive struct{ sessionports.SessionStopper }

func (everythingLive) IsSessionLive(string) bool { return true }

// A local respawn kills an ended round's idle pane, so it must not block Jules.
func TestBacklogService_CheckStartable_should_Accept_When_EndedRoundPaneIsStillOpen(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	svc := NewBacklogService(storage, nil, &config.Config{}, nil, nil, nil)
	svc.SetSessionStopper(everythingLive{})
	item := createTestJulesReadyItemForRPC(t, ctx, storage, "ended round item")
	row, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "ended-round", SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	require.NoError(t, storage.UpdateItemSessionEndedWithReason(ctx, row.ID, time.Now(), "completed"))
	item.Status = string(domain.BacklogStatusInProgress)

	require.NoError(t, svc.CheckStartable(ctx, item))
}

func TestClassifyJulesDispatchError_should_KeepTheWrappingText_When_ErrorIsAlreadyConnect(t *testing.T) {
	t.Parallel()
	inner := connect.NewError(connect.CodeFailedPrecondition, errors.New("cap reached"))

	got := classifyJulesDispatchError(fmt.Errorf("branch jules/x was created: %w", inner))

	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(got))
	assert.Contains(t, got.Error(), "branch jules/x was created")
}
