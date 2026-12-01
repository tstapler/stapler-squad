package backlogsvc

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

var _ sessionv1connect.BacklogServiceHandler = (*BacklogService)(nil)

type countingPipelineEngine struct {
	pipeline.PipelineEngine
	invalidations int
}

func (e *countingPipelineEngine) InvalidateCache(context.Context) error {
	e.invalidations++
	return nil
}

// Each assertion below fails when its line of NewBacklogService's workflowcfg.Deps is removed.
func TestNewBacklogService_should_WireEveryConfigHandlersDependency(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	repo := stagecfg.NewEntPipelineModeRepository(storage.GetEntClient())
	svc := NewBacklogService(storage, nil, nil, nil, nil, repo)
	require.NotNil(t, svc.ConfigHandlers)
	assert.Equal(t, repo, svc.PipelineModeRepo())

	blocker, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "blocker", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "blocked", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)
	_, err = svc.AddBacklogItemDependency(ctx, connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{BlockerItemId: blocker.ID, BlockedItemId: item.ID}))
	require.NoError(t, err)

	input, err := svc.BuildGuardInput(ctx, item, domain.BacklogStatusInProgress, "test")
	require.NoError(t, err)
	assert.True(t, input.HasUnresolvedBlockers, "HasUnresolvedBlockers port")

	input, err = svc.BuildGuardInput(ctx, item, domain.BacklogStatusDone, "test")
	require.NoError(t, err)
	assert.False(t, input.HasUnshippedCode, "IsCodeShippedToMain port: no work session means nothing unshipped")

	_, err = svc.GetPendingGates(ctx, connect.NewRequest(&sessionv1.GetPendingGatesRequest{ItemId: item.ID, ToStatus: string(domain.BacklogStatusInProgress)}))
	require.NoError(t, err, "Engine and Storage dependencies")

	// Installed after construction: the handlers must read the core's current engine.
	engine := &countingPipelineEngine{}
	svc.pipelineEngine = engine
	created, err := svc.CreatePipelineMode(ctx, connect.NewRequest(&sessionv1.CreatePipelineModeRequest{Slug: "wired", Name: "Wired", Enabled: true}))
	require.NoError(t, err)
	require.NotEmpty(t, created.Msg.Item.Id)
	assert.Equal(t, 1, engine.invalidations, "PipelineEngine getter")
}

// A nil *session.Storage must keep answering Unavailable rather than panic.
func TestNewBacklogService_should_KeepStorageRPCsUnavailable_When_StorageIsNil(t *testing.T) {
	t.Parallel()
	svc := NewBacklogService(nil, nil, nil, workflowengine.NewDefaultWorkflowEngine(), nil, nil)

	_, err := svc.GetPendingGates(t.Context(), connect.NewRequest(&sessionv1.GetPendingGatesRequest{ItemId: "x"}))
	assert.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	_, err = svc.DismissWorkflowSuggestion(t.Context(), connect.NewRequest(&sessionv1.DismissWorkflowSuggestionRequest{ItemId: "x", SuggestionId: "y"}))
	assert.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}
