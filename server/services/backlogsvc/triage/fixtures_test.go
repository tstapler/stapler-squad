package triage

import (
	"context"
	"errors"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogkernel"
	"github.com/tstapler/stapler-squad/server/services/sessionports"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
)

const (
	derivedACJSON   = `{"acceptance_criteria":[{"index":0,"text":"go test ./foo passes","status":"pending"}]}`
	emptyDerivation = `{"acceptance_criteria":[]}`
)

// stubDeps wires every func port with an inert stub, so a test that reaches one
// unexpectedly fails on its assertion rather than on a nil func. Tests override
// the ports they observe; backlogsvc's own tests cover the real methods.
func stubDeps(t *testing.T, storage *session.Storage) Deps {
	t.Helper()
	return Deps{
		Storage:     storage,
		Config:      &config.Config{},
		ShutdownCtx: t.Context(),

		EventBus:          func() *events.EventBus { return nil },
		SessionStopper:    func() sessionports.SessionStopper { return nil },
		AutonomousStarter: func() sessionports.AutonomousDriverStarter { return nil },
		PipelineEngine:    func() pipeline.PipelineEngine { return nil },
		LivenessEngine:    func() liveness.LivenessEngine { return nil },
		ModelFamilies:     func() map[string]string { return nil },

		BuildCostLookup: func() func(string) float64 { return nil },
		CreateBacklogItem: func(context.Context, *connect.Request[sessionv1.CreateBacklogItemRequest]) (*connect.Response[sessionv1.CreateBacklogItemResponse], error) {
			return nil, errors.New("CreateBacklogItem is not stubbed for this test")
		},
		SpawnSessionFromItem: func(context.Context, *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error) {
			return nil, errors.New("SpawnSessionFromItem is not stubbed for this test")
		},
		TombstoneOrphanTriageSessions: func(context.Context, string, string, []backlogdto.ItemSessionSummary) error { return nil },
		MaybeSplitOversized: func(context.Context, *backlogdto.BacklogItemData, []backlogdto.ItemSessionSummary) (bool, error) {
			return false, nil
		},
		ResolveCodebaseWorkDir: func(_ context.Context, repoPath string, _ *backlogdto.ItemSessionSummary) (string, bool) {
			return repoPath, true
		},
		GetWorkSessionDiffTruncated: func(context.Context, string, *backlogdto.ItemSessionSummary) (string, bool) { return "", false },
		ArchiveItemWorkSessions:     func(context.Context, []backlogdto.ItemSessionSummary) {},
		StampBaseCommit:             func(context.Context, backlogkernel.BaseCommitStamp) string { return "" },
		NotifyTransitionFailed:      func(string, string, string, error) {},
		IsCodeShippedToMain:         func(context.Context, string, string, string) bool { return false },

		EpicPromptSuffix: func(*backlogdto.BacklogItemData) string { return "" },
		BeginEpicPlanner: func(context.Context, string, string) (string, func(), error) {
			return "", func() {}, nil
		},
		AfterEpicPlannerRan: func(context.Context, string, int) {},
	}
}

// newTestHandlers builds handlers over real storage with stubbed core ports.
func newTestHandlers(t *testing.T, storage *session.Storage) *TriageHandlers {
	t.Helper()
	h := New(stubDeps(t, storage))
	h.askOwnerOn = h.cfg.AskOwner // never the process-wide config file
	return h
}

type fakePoolCall struct {
	key        headless.FeatureKey
	userPrompt string
	opts       headless.CallOptions
}

// fakeHeadlessPool answers every call with response and records what it was asked.
type fakeHeadlessPool struct {
	mu       sync.Mutex
	response string
	calls    []fakePoolCall
}

func (f *fakeHeadlessPool) CallBlocking(_ context.Context, key headless.FeatureKey, _, userPrompt string, opts headless.CallOptions, sink headless.CostSink) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakePoolCall{key: key, userPrompt: userPrompt, opts: opts})
	sink(0, true)
	return f.response, nil
}

func (f *fakeHeadlessPool) firstCall() fakePoolCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return fakePoolCall{}
	}
	return f.calls[0]
}

func intPtr(v int) *int { return &v }
