package server

import (
	"context"
	"encoding/json"
	"go/ast"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/launch"
)

func TestWireDepsIntoServer_should_StartEpicSubscriber_And_WirePlannerIdentity(t *testing.T) {
	t.Parallel()
	called := map[string]bool{}
	ast.Inspect(parseFunc(t, "server.go", "wireDepsIntoServer").Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				called[fn.Sel.Name] = true
			case *ast.Ident:
				called[fn.Name] = true
			}
		}
		return true
	})
	assert.True(t, called["StartEpicSubscriber"], "without it a finished child waits for the next sweep and archived epics keep running")
	assert.True(t, called["wireEpicPlannerIdentity"], "without it the headless planner cannot create children")
}

type noInstances struct{}

func (noInstances) FindLiveInstance(string) *instance.Instance { return nil }

// plannerCall records what the headless planner run was given and probes the identity
// middleware with it while the run is live.
type plannerCall struct {
	probe  func(mcpConfig string) string
	config chan string
	seen   chan string
}

func (p *plannerCall) CallBlocking(_ context.Context, _ headless.FeatureKey, _, _ string, opts headless.CallOptions, _ headless.CostSink) (string, error) {
	p.config <- opts.MCPConfig
	p.seen <- p.probe(opts.MCPConfig)
	return "", context.Canceled
}

// Process-global: the feature flag, MCP proofs and proof provider.
func TestEpicPlannerRun_should_ReachMCPWithAVerifiedIdentity_OnlyWhileItRuns(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.EpicItemsFlagName, true))
	dir, err := config.GetConfigDir()
	require.NoError(t, err)
	keys, err := approvals.NewHookProofs(dir)
	require.NoError(t, err)
	proofs := approvals.NewMcpProofs(keys, dir)
	previous := approvals.DefaultMcpProofs()
	approvals.SetDefaultMcpProofs(proofs)
	launch.SetMCPProofProvider(proofs.Provider())
	t.Cleanup(func() {
		approvals.SetDefaultMcpProofs(previous)
		launch.SetMCPProofProvider(nil)
	})

	svc := backlogsvc.NewBacklogService(newPeersWiringStorage(t), nil, nil, nil, nil, nil)
	t.Cleanup(svc.Shutdown)
	live := wireEpicPlannerIdentity(svc, func() string { return "http://127.0.0.1:1/mcp" })
	var verified string
	middleware := newMCPIdentityMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		verified, _ = mcpkit.VerifiedCallerSessionUUID(r.Context())
	}), noInstances{}, live)
	var headers map[string]string
	probe := func(mcpConfig string) string {
		raw := []byte(mcpConfig)
		if !strings.HasPrefix(mcpConfig, "{") {
			raw, _ = os.ReadFile(mcpConfig)
		}
		var parsed struct {
			MCPServers map[string]struct {
				Headers map[string]string `json:"headers"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal(raw, &parsed) != nil {
			return ""
		}
		headers = parsed.MCPServers["stapler-squad"].Headers
		verified = ""
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		middleware.ServeHTTP(httptest.NewRecorder(), req)
		return verified
	}
	planner := &plannerCall{probe: probe, config: make(chan string, 1), seen: make(chan string, 1)}
	svc.SetHeadlessPool(planner)
	finished := make(chan string, 1)
	svc.SetTriageCompleteHook(func(id string) { finished <- id })

	_, err = svc.CreateBacklogItem(context.Background(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "epic", RepoPath: t.TempDir(), ItemType: "epic"}))
	require.NoError(t, err)

	select {
	case <-finished:
	case <-time.After(time.Minute):
		t.Fatal("planner did not finish")
	}
	require.NotEmpty(t, <-planner.config, "the planner run must be given an MCP config")
	during := <-planner.seen
	assert.True(t, strings.HasPrefix(during, "headless-triage-"), "the run's identity verifies while it is live, got %q", during)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	verified = ""
	middleware.ServeHTTP(httptest.NewRecorder(), req)
	assert.Empty(t, verified, "a finished run's credential no longer verifies")
}
