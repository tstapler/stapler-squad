package backlogsvc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// This and the two tests below fail when a line of NewBacklogService's reads.Deps
// is removed (a missing func panics). AttachPRSet is pinned by
// TestGetBacklogItem_ShouldFillPullRequestsAndHolds_OnlyWhenBacklogScopeOn.
func TestNewBacklogService_should_WireEveryReadHandlersDependency(t *testing.T) {
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	ctx := t.Context()
	threshold := 0.0 // already crossed at zero spend
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "read", Status: string(domain.BacklogStatusReady), CostBudgetThresholdUsd: &threshold})
	require.NoError(t, err)
	blocker, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "blocker", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	_, err = svc.AddBacklogItemDependency(ctx, connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{BlockerItemId: blocker.ID, BlockedItemId: item.ID}))
	require.NoError(t, err)
	warnings := swapWarningLog(t)

	got, err := svc.GetBacklogItem(ctx, connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: item.ID}))
	require.NoError(t, err)
	assert.NotEmpty(t, got.Msg.Item.AllowedTransitions, "Engine")
	assert.Len(t, got.Msg.Item.BlockedBy, 1, "AttachDependencies")
	assert.Contains(t, warnings.String(), "[BudgetWarning] item="+item.ID+" stage=work", "CheckWorkStageBudget")

	_, err = svc.GetBacklogItemCost(ctx, connect.NewRequest(&sessionv1.GetBacklogItemCostRequest{ItemId: item.ID}))
	require.NoError(t, err, "TokenData")

	list, err := svc.ListBacklogItems(ctx, connect.NewRequest(&sessionv1.ListBacklogItemsRequest{Status: []string{string(domain.BacklogStatusReady)}}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Items, 1)
	assert.Len(t, list.Msg.Items[0].BlockedBy, 1, "list results carry unresolved blockers")
}

// The bus is installed after construction, so the stream must read it per call.
func TestNewBacklogService_should_StreamBacklogEvents_When_TheBusIsInstalledLater(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	_, handler := sessionv1connect.NewBacklogServiceHandler(svc)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sessionv1connect.NewBacklogServiceClient(server.Client(), server.URL)
	svc.SetEventBus(events.NewEventBus(16))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	stream, err := client.WatchBacklogItems(ctx, connect.NewRequest(&sessionv1.WatchBacklogItemsRequest{}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })
	require.True(t, stream.Receive(), "stream error: %v", stream.Err())
	assert.NotNil(t, stream.Msg().GetSnapshotComplete())
	cancel()
}

func TestNewBacklogService_should_SearchConfiguredEnterpriseHosts(t *testing.T) {
	const host = "ghe.reads-wiring.example"
	serve := func(owner string) *httptest.Server {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "repo", "owner": map[string]any{"login": owner}}})
		}))
		t.Cleanup(ts.Close)
		return ts
	}
	dotCom, enterprise := serve("public"), serve("enterprise")
	t.Cleanup(svctest.ResetGhBaseURL(dotCom))
	t.Setenv("GITHUB_TOKEN", "fake-token")
	github.SetEnterpriseBaseURLOverride(host, enterprise.URL+"/")
	t.Cleanup(func() { github.SetEnterpriseBaseURLOverride(host, "") })
	// Test binaries use an in-memory keychain (github/test_hermetic.go).
	require.NoError(t, github.SetKeychainTokenForAccount(host, "u", "fake-enterprise-token"))
	t.Cleanup(func() { _ = github.DeleteKeychainTokenForAccount(host, "u") })
	svc := NewBacklogService(svctest.CreateTestStorage(t), nil,
		&config.Config{GitHubEnterpriseHosts: []config.GitHubEnterpriseHost{{Host: host}}}, nil, nil, nil)

	resp, err := svc.SearchGitHubRepos(t.Context(), connect.NewRequest(&sessionv1.SearchGitHubReposRequest{}))

	require.NoError(t, err)
	hosts := make([]string, 0, len(resp.Msg.Repos))
	for _, r := range resp.Msg.Repos {
		hosts = append(hosts, r.Host)
	}
	assert.Equal(t, []string{"", host}, hosts, "EnterpriseHosts")
}
