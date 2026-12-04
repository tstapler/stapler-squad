package server

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	logpkg "github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// lockedBuffer lets the server's background goroutines log while the test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// buildNarrowRuntimeDeps runs the real Core -> Service -> Runtime phases (never
// BuildDependencies(), which makes outbound network calls) on isolated state and
// returns the log output produced while doing so.
func buildNarrowRuntimeDeps(t *testing.T) (*RuntimeDeps, string) {
	t.Helper()
	envtest.NewIsolatedStateDir(t)

	var buf lockedBuffer
	prev := logpkg.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { logpkg.SetSlogDefaultForTest(prev) })

	core, err := BuildCoreDeps()
	require.NoError(t, err)
	svc, err := BuildServiceDeps(core)
	require.NoError(t, err)
	rt, err := BuildRuntimeDeps(tmux.TmuxServerReady{}, svc, config.LoadConfig())
	require.NoError(t, err)
	if gate := svc.SessionService.DeliveryGate(); gate != nil {
		t.Cleanup(gate.Stop)
	}
	// Registered after the state dir's TempDir, so it runs first: Shutdown joins the background
	// tasks BuildRuntimeDeps started, which would otherwise still be writing into the dir.
	newShutdownOnCleanupServer(t, "localhost:0", rt.ToServerDeps())
	return rt, buf.String()
}

func TestBuildServerDependencies_WiresSelectorIntoBacklogServiceAndSyncLoop_WhenNarrowDeps(t *testing.T) {
	rt, _ := buildNarrowRuntimeDeps(t)

	require.NotNil(t, rt.WorkflowEngine)
	selector := rt.WorkflowEngine.Engine
	require.NotNil(t, selector)

	// BacklogService holds the selector.
	got, ok := rt.BacklogService.WorkflowEngine().(*workflowengine.SwitchableWorkflowEngine)
	require.Truef(t, ok, "BacklogService engine is %T, want *session.SwitchableWorkflowEngine", rt.BacklogService.WorkflowEngine())
	require.Same(t, selector, got)

	// The periodic SyncLoop holds the same pointer.
	require.NotNil(t, rt.BacklogController)
	require.NoError(t, rt.BacklogController.Enable(context.Background()))
	t.Cleanup(func() { _ = rt.BacklogController.Disable() })
	syncEngine, ok := rt.BacklogController.SyncLoopWorkflowEngine().(*workflowengine.SwitchableWorkflowEngine)
	require.True(t, ok, "SyncLoop engine must be the selector")
	require.Same(t, selector, syncEngine)

	// The lifecycle listener keeps the concrete configured engine, never the selector.
	listenerEngine := rt.BacklogLifecycleListener.WorkflowEngine()
	require.NotNil(t, listenerEngine)
	_, isSelector := listenerEngine.(*workflowengine.SwitchableWorkflowEngine)
	require.False(t, isSelector, "the lifecycle listener must not be handed the selector")
	_, isConfigured := listenerEngine.(*workflowengine.ConfiguredWorkflowEngine)
	require.Truef(t, isConfigured, "listener engine is %T, want *session.ConfiguredWorkflowEngine", listenerEngine)

	require.NotNil(t, rt.WorkflowEngine.Recorder)
	require.NotNil(t, rt.WorkflowEngine.Soak)
	require.NotNil(t, rt.WorkflowEngine.Soak.Ledger)
}

func TestBuildServerDependencies_InjectsTransitionGateWithSameSelectorAndReporter(t *testing.T) {
	rt, logs := buildNarrowRuntimeDeps(t)

	require.True(t, rt.Storage.TransitionGateWired(), "production Storage has the gate injected")
	require.Same(t, rt.WorkflowEngine.Engine, rt.Storage.TransitionGateEngine(), "the gate decides with the selector the handler uses")
	require.Same(t, rt.WorkflowEngine.Engine, rt.BacklogService.WorkflowEngine())
	require.Contains(t, logs, "workflow engine gate: transition_gate=wired reporter=wired class_modes=operator:shadow,agent:shadow,system:shadow")
}

func TestBuildServerDependencies_WiresPRVerifierIntoBacklogService(t *testing.T) {
	rt, _ := buildNarrowRuntimeDeps(t)

	require.NotNil(t, rt.BacklogLifecycleListener)
	require.Same(t, rt.BacklogLifecycleListener, rt.BacklogService.PRVerifier())
}

func TestBuildServerDependencies_ClassModesFollowTheirOwnFlags(t *testing.T) {
	rt, _ := buildNarrowRuntimeDeps(t)
	modes := rt.WorkflowEngine.Modes
	require.NotNil(t, modes)
	require.Equal(t, workflowengine.ModeShadow, modes.ModeFor(domain.ClassAgent), "agent enforce ships off")

	// The selector answers per class from the same source: an unchecked agent
	// write (idea->done has no edge) is allowed until the agent class enforces.
	spec, ok := domain.LookupTransitionCaller(domain.CallerMCPResumeWork)
	require.True(t, ok)
	require.True(t, rt.WorkflowEngine.Engine.ForCaller(spec).CanTransition(domain.BacklogStatusIdea, domain.BacklogStatusDone, nil))
}

func TestTransitionGateStartupLine_ReportsUnwiredStorage(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	w := newWorkflowEngineWiring(workflowengine.NewDefaultWorkflowEngine(), nil, nil, config.LoadConfig)
	storage := &session.Storage{}

	require.Equal(t, "workflow engine gate: transition_gate=unwired reporter=unwired class_modes=operator:shadow,agent:shadow,system:shadow",
		transitionGateStartupLine(storage, false, w.Modes))
	require.Error(t, w.InjectTransitionGate(storage, nil), "the gate cannot be injected without its reporter")
	require.False(t, storage.TransitionGateWired())
}

func TestBuildServerDependencies_LogsEngineModeStartupLine(t *testing.T) {
	_, logs := buildNarrowRuntimeDeps(t)

	require.Contains(t, logs, "workflow engine: mode=shadow configured_loaded=true invalidator_wired=true")
}

func TestBuildServerDependencies_LogsInvalidatorUnwired_WhenStageConfigEngineConstructionFails(t *testing.T) {
	envtest.NewIsolatedStateDir(t)

	var buf lockedBuffer
	prev := logpkg.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { logpkg.SetSlogDefaultForTest(prev) })

	w := newWorkflowEngineWiring(workflowengine.NewDefaultWorkflowEngine(), nil, nil, config.LoadConfig)

	require.NotNil(t, w.Engine, "a failed stage-config construction must still yield a selector")
	require.Contains(t, buf.String(), "level=WARN")
	require.Contains(t, buf.String(), "workflow engine: mode=shadow configured_loaded=false invalidator_wired=false")
}
