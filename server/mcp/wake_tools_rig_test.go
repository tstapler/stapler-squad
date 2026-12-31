package mcp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

var wakeToolsNow = time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)

// fakeWakeBackend records what the tools ask the dispatcher for.
type fakeWakeBackend struct {
	listErr     error
	mu          sync.Mutex
	scheduled   []wakes.ScheduleRequest
	scheduleErr func(call int, req wakes.ScheduleRequest) error
	generation  int
	limits      wakes.Limits
	live        []*domain.WakeTriggerData
	cancelErr   error
}

func newFakeWakeBackend() *fakeWakeBackend {
	return &fakeWakeBackend{limits: wakes.ResolveLimits(wakes.LimitSettings{})}
}

func (b *fakeWakeBackend) Schedule(_ context.Context, req wakes.ScheduleRequest) (*domain.WakeTriggerData, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.scheduled = append(b.scheduled, req)
	if b.scheduleErr != nil {
		if err := b.scheduleErr(len(b.scheduled), req); err != nil {
			return nil, false, err
		}
	}
	return &domain.WakeTriggerData{
		ID: uuid.NewString(), OwnerSessionUUID: req.Owner, Type: req.Spec.TriggerType(), Spec: req.Spec,
		Action: req.Action, Status: domain.WakeStatusPending, MaxFires: 1, Generation: req.Generation,
	}, true, nil
}

func (b *fakeWakeBackend) scheduleCalls() []wakes.ScheduleRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]wakes.ScheduleRequest(nil), b.scheduled...)
}

func (b *fakeWakeBackend) ListByOwner(_ context.Context, owner string) ([]*domain.WakeTriggerData, error) {
	if b.listErr != nil {
		return nil, b.listErr
	}
	var out []*domain.WakeTriggerData
	for _, r := range b.live {
		if r.OwnerSessionUUID == owner {
			out = append(out, r)
		}
	}
	return out, nil
}

func (b *fakeWakeBackend) Cancel(_ context.Context, owner, id string) (*domain.WakeTriggerData, bool, error) {
	if b.cancelErr != nil {
		return nil, false, b.cancelErr
	}
	for _, r := range b.live {
		if r.ID == id && r.OwnerSessionUUID == owner {
			return r, true, nil
		}
	}
	return nil, false, wakes.ErrWakeNotFound
}

func (b *fakeWakeBackend) NextGeneration(context.Context, string) (int, error) {
	return b.generation, nil
}
func (b *fakeWakeBackend) Limits() wakes.Limits { return b.limits }

type fakeOwnerLookup struct{ facts map[string]wakes.OwnerFacts }

func (o fakeOwnerLookup) Owner(_ context.Context, id string) (wakes.OwnerFacts, error) {
	return o.facts[id], nil
}

const workspaceKeyA = "github.com/o/repo"

func liveOwner() wakes.OwnerFacts {
	return wakes.OwnerFacts{Exists: true, Live: true, WorkspaceKey: workspaceKeyA}
}

// toolRig registers the five tools over a real guidance store and a fake dispatcher.
type toolRig struct {
	t        *testing.T
	repo     *session.EntRepository
	storage  *session.Storage
	backend  *fakeWakeBackend
	owners   fakeOwnerLookup
	svc      *guidance.GuidanceRequestService
	metrics  *wakes.Metrics
	server   *mcpserver.MCPServer
	cfg      *config.Config
	deps     *WakeToolDeps
	roles    map[string]mcpkit.CallerRole
	mu       sync.Mutex
	answered []string
}

func newToolRig(t *testing.T) *toolRig { return newToolRigWithGuidance(t, nil) }

// newToolRigWithGuidance builds the rig with the peer-help and owner-action handlers reading
// the GuidanceStore that wrap returns for the real storage (nil wrap: the real storage).
func newToolRigWithGuidance(t *testing.T, wrap func(*session.Storage) mcpkit.GuidanceStore) *toolRig {
	t.Helper()
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	r := &toolRig{
		t: t, repo: repo, storage: storage, backend: newFakeWakeBackend(), metrics: wakes.NewMetrics(),
		owners: fakeOwnerLookup{facts: map[string]wakes.OwnerFacts{}}, roles: map[string]mcpkit.CallerRole{},
		cfg: &config.Config{FeatureFlags: map[string]bool{config.WakeTriggersFlag: true}},
	}
	r.svc = guidance.NewGuidanceRequestService(storage, nil, nil)
	r.svc.SetAnswerListener(func(_ context.Context, id string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.answered = append(r.answered, id)
	})
	r.deps = &WakeToolDeps{Backend: r.backend, Owners: r.owners, Answerer: r.svc}
	gate := &mcpkit.CallerIdentityGate{Metrics: r.metrics, RoleOf: func(_ context.Context, id string) mcpkit.CallerRole {
		if role, ok := r.roles[id]; ok {
			return role
		}
		return mcpkit.RoleWork
	}}
	flags := wakeFlags{cfg: func() *config.Config { return r.cfg }}
	deps := func() *WakeToolDeps { return r.deps }
	r.server = mcpserver.NewMCPServer("test", "0.0.0")
	registerWakeTools(r.server, &wakeHandlers{gate: gate, flags: flags, deps: deps, now: func() time.Time { return wakeToolsNow }})
	var gs mcpkit.GuidanceStore = storage
	if wrap != nil {
		gs = wrap(storage)
	}
	peerHelp := &peerHelpHandlers{gate: gate, flags: flags, deps: deps, storage: gs, now: func() time.Time { return wakeToolsNow }}
	registerPeerHelpTools(r.server, peerHelp)
	registerOwnerActionTools(r.server, peerHelp)
	registerAskOwnerTool(r.server, &askOwnerHandlers{peerHelpHandlers: peerHelp, asks: storage, redact: func(s string) string {
		return strings.ReplaceAll(s, "hunter2", "[redacted]")
	}})
	return r
}

func (r *toolRig) answeredIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.answered...)
}

// as is the context of a request whose proof verified for id.
func as(id string) context.Context {
	return mcpkit.WithVerifiedSessionUUID(mcpkit.WithSessionUUID(context.Background(), id), id)
}

func (r *toolRig) call(ctx context.Context, tool string, args map[string]any) map[string]any {
	r.t.Helper()
	registered := r.server.GetTool(tool)
	require.NotNil(r.t, registered, "tool %s must be registered", tool)
	res, err := registered.Handler(ctx, mcptest.MakeToolReq(args))
	require.NoError(r.t, err)
	return mcptest.ParseResult(r.t, res)
}
