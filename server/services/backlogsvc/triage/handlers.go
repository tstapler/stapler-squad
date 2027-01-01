package triage

import (
	"context"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogkernel"
	"github.com/tstapler/stapler-squad/server/services/sessionports"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/scrollback"
)

// defaultTriageCleanupTimeout bounds the DB writes TriggerTriage's goroutine makes
// after its headless LLM call returns (persist result, update plan_artifacts_path,
// transition idea->ready, mark session ended). See TriageHandlers.triageCleanupTimeout
// for why this needed to become configurable rather than a global.
const defaultTriageCleanupTimeout = 10 * time.Second

// DirectorySessionCreator spawns the tmux-backed re-review session.
type DirectorySessionCreator interface {
	CreateDirectorySession(ctx context.Context, path string, opts domain.SessionSpawnOptions) (*instance.Instance, error)
}

// Deps are what the handlers need from BacklogService at construction. Every func is required.
type Deps struct {
	// Storage may be nil; the RPCs then answer Unavailable.
	Storage *session.Storage
	Config  *config.Config
	Engine  domain.WorkflowEngine
	// ShutdownCtx bounds the background triage calls and their queue.
	ShutdownCtx context.Context
	// SessionCreator may be nil; re-review then only records that it was triggered.
	SessionCreator DirectorySessionCreator

	// These getters are read per call: the core installs their values after
	// construction (or tests replace them). Each may return nil.
	EventBus          func() *events.EventBus
	SessionStopper    func() sessionports.SessionStopper
	AutonomousStarter func() sessionports.AutonomousDriverStarter
	PipelineEngine    func() pipeline.PipelineEngine
	LivenessEngine    func() liveness.LivenessEngine
	ModelFamilies     func() map[string]string

	BuildCostLookup               func() func(tmuxUUID string) float64
	CreateBacklogItem             func(context.Context, *connect.Request[sessionv1.CreateBacklogItemRequest]) (*connect.Response[sessionv1.CreateBacklogItemResponse], error)
	SpawnSessionFromItem          func(context.Context, *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error)
	TombstoneOrphanTriageSessions func(ctx context.Context, itemID, itemStatus string, sessions []backlogdto.ItemSessionSummary) error
	MaybeSplitOversized           func(ctx context.Context, item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) (bool, error)
	ResolveCodebaseWorkDir        func(ctx context.Context, repoPath string, workSession *backlogdto.ItemSessionSummary) (string, bool)
	GetWorkSessionDiffTruncated   func(ctx context.Context, repoPath string, workSession *backlogdto.ItemSessionSummary) (string, bool)
	ArchiveItemWorkSessions       func(ctx context.Context, sessions []backlogdto.ItemSessionSummary)
	StampBaseCommit               func(ctx context.Context, st backlogkernel.BaseCommitStamp) string
	NotifyTransitionFailed        func(itemID, itemTitle, failureContext string, writeErr error)
	IsCodeShippedToMain           func(ctx context.Context, itemID, repoPath, logPrefix string) bool

	// Epic hooks: the planner prompt's plan-state suffix; the start of a planner run, which
	// invalidates the epic's plan and returns the run's MCP config and release func; and the
	// plan validation after a successful run.
	EpicPromptSuffix    func(item *backlogdto.BacklogItemData) string
	BeginEpicPlanner    func(ctx context.Context, epicID, sessionUUID string) (mcpConfig string, release func(), err error)
	AfterEpicPlannerRan func(ctx context.Context, epicID string, startedAtVersion int)
}

// TriageHandlers serves the triage, re-review, chat and intent RPCs. BacklogService
// embeds it, so the RPCs and setters are promoted unchanged.
type TriageHandlers struct {
	storage        *session.Storage
	cfg            *config.Config
	engine         domain.WorkflowEngine
	shutdownCtx    context.Context
	sessionCreator DirectorySessionCreator

	eventBus          func() *events.EventBus
	sessionStopper    func() sessionports.SessionStopper
	autonomousStarter func() sessionports.AutonomousDriverStarter
	pipelineEngine    func() pipeline.PipelineEngine
	livenessEngine    func() liveness.LivenessEngine
	modelFamilies     func() map[string]string

	buildCostLookup               func() func(tmuxUUID string) float64
	createBacklogItem             func(context.Context, *connect.Request[sessionv1.CreateBacklogItemRequest]) (*connect.Response[sessionv1.CreateBacklogItemResponse], error)
	spawnSessionFromItem          func(context.Context, *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error)
	tombstoneOrphanTriageSessions func(ctx context.Context, itemID, itemStatus string, sessions []backlogdto.ItemSessionSummary) error
	maybeSplitOversized           func(ctx context.Context, item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) (bool, error)
	resolveCodebaseWorkDir        func(ctx context.Context, repoPath string, workSession *backlogdto.ItemSessionSummary) (string, bool)
	getWorkSessionDiffTruncated   func(ctx context.Context, repoPath string, workSession *backlogdto.ItemSessionSummary) (string, bool)
	archiveItemWorkSessions       func(ctx context.Context, sessions []backlogdto.ItemSessionSummary)
	stampBaseCommit               func(ctx context.Context, st backlogkernel.BaseCommitStamp) string
	notifyTransitionFailed        func(itemID, itemTitle, failureContext string, writeErr error)
	isCodeShippedToMain           func(ctx context.Context, itemID, repoPath, logPrefix string) bool

	epicPromptSuffix    func(item *backlogdto.BacklogItemData) string
	beginEpicPlanner    func(ctx context.Context, epicID, sessionUUID string) (mcpConfig string, release func(), err error)
	afterEpicPlannerRan func(ctx context.Context, epicID string, startedAtVersion int)

	// reviewGuard is the listener's process-wide review-spawn reservation, so
	// headless re-review honors the same one-reviewer-per-item rule. nil-safe.
	reviewGuard *session.ReviewSpawnGuard

	// headless triage pool and concurrency controls.
	headlessPool headless.PoolClient
	triageSem    chan struct{}

	// headlessCallers maps a stage executor's configured program name (e.g.
	// "gemini") to the headless.PoolClient that runs it, consulted by
	// resolveHeadlessCaller. Always contains at least "claude" -> headlessPool
	// once SetHeadlessPool has run (a nil headlessPool is expected in test
	// environments). Populated incrementally as dependencies.go wires each caller
	// in, since GeminiCaller (Epic 3.1) is constructed after the service itself.
	headlessCallers map[string]headless.PoolClient
	// backendSelector, when set, routes stage programs and the default headless
	// client through the live backend selection (nil in tests).
	backendSelector *headless.Selector

	// triageInFlight tracks, per item ID, whether a headless triage call this
	// process itself started is still genuinely running. The core's
	// tombstoneOrphanTriageSessions has no other way to tell a still-running
	// headless call apart from a dead one — unlike a work/review session, there's
	// no tmux session to query liveness against (see BUG-054: before this field
	// existed, it treated every not-yet-ended headless triage session as dead
	// unconditionally, so retriggering triage for an item with a genuinely
	// still-running call silently orphaned that live call in the DB and started a
	// fully redundant duplicate). Self-cleaning LoadOrStore-on-entry/
	// Delete-via-defer-on-exit, like the core's spawnInFlight: a sync.Map here
	// never leaks an entry past the life of the call it tracks, and this is a
	// single-process server so an in-process guard is sufficient. Deliberately NOT
	// persisted — on a fresh process start after a restart, every item's entry is
	// (correctly) absent, since no goroutine in the new process could possibly
	// still be running an old triage call.
	triageInFlight sync.Map

	// askOwnerOn reads the live ask_owner flag; cfg is the startup snapshot. Tests inject it.
	askOwnerOn func(stage string) bool

	// triageGuard is the in-memory triage failure breaker (failure_guard.go).
	triageGuard triageFailureGuard

	// capabilityCheck gates codebase-read calls with a cached smoke-test result
	// (Story 2.2.6): a success is cached for the process lifetime, a failure only
	// for a bounded window before it's re-attempted. Defaults to
	// headless.DefaultCapabilitySelfCheck (only this headless path calls Ensure) but is a
	// field — not a hardcoded package-var reference — so tests can inject a fresh
	// instance instead of fighting the shared singleton's cached state.
	capabilityCheck *headless.CodebaseReadCapabilitySelfCheck

	// triageCleanupTimeout bounds the post-LLM-call DB writes in TriggerTriage's
	// goroutine. An instance field (not a package var) so tests can override it on
	// their own service without any shared global state or data-race risk across
	// concurrently running tests — see SetTriageCleanupTimeout and
	// TestTriggerTriage_SlowLLMCallDoesNotExpireCleanupContext, a regression test
	// for a bug where this timeout used to start counting down BEFORE the
	// (7-15 minute) LLM call instead of after it, so it was always already expired
	// by the time these persistence calls ran and every successful triage
	// silently failed to ever mark the item ready.
	triageCleanupTimeout time.Duration

	// triageCleanupContextFn, when set, replaces the default timeout-bound context for
	// TriggerTriage's post-call persistence writes. Tests use it to assert WHEN those
	// contexts are created (after the LLM call returns) without sleeping past a real timeout.
	triageCleanupContextFn func() (context.Context, context.CancelFunc)

	// triageCompleteHookMu guards the hook between a test's setter and a
	// still-running TriggerTriage goroutine.
	triageCompleteHookMu sync.Mutex
	triageCompleteHook   func(itemID string)

	// scrollbackMu guards scrollbackManager: server/dependencies.go wires it while
	// the HTTP server can already be serving TriggerReReview RPCs that read it.
	scrollbackMu sync.RWMutex
	// scrollbackManager backs the "## Session Transcript" prompt section on the
	// empty-diff codebase-read re-review path (session.WriteReviewTranscriptFile).
	// Optional — nil (the default, until SetScrollbackManager is called) simply omits
	// that section.
	scrollbackManager *scrollback.ScrollbackManager
}

// New builds the handlers; the Set* methods wire the late dependencies.
func New(d Deps) *TriageHandlers {
	return &TriageHandlers{
		storage:        d.Storage,
		cfg:            d.Config,
		engine:         d.Engine,
		shutdownCtx:    d.ShutdownCtx,
		sessionCreator: d.SessionCreator,

		eventBus:          d.EventBus,
		sessionStopper:    d.SessionStopper,
		autonomousStarter: d.AutonomousStarter,
		pipelineEngine:    d.PipelineEngine,
		livenessEngine:    d.LivenessEngine,
		modelFamilies:     d.ModelFamilies,

		buildCostLookup:               d.BuildCostLookup,
		createBacklogItem:             d.CreateBacklogItem,
		spawnSessionFromItem:          d.SpawnSessionFromItem,
		tombstoneOrphanTriageSessions: d.TombstoneOrphanTriageSessions,
		maybeSplitOversized:           d.MaybeSplitOversized,
		resolveCodebaseWorkDir:        d.ResolveCodebaseWorkDir,
		getWorkSessionDiffTruncated:   d.GetWorkSessionDiffTruncated,
		archiveItemWorkSessions:       d.ArchiveItemWorkSessions,
		stampBaseCommit:               d.StampBaseCommit,
		notifyTransitionFailed:        d.NotifyTransitionFailed,
		isCodeShippedToMain:           d.IsCodeShippedToMain,
		epicPromptSuffix:              d.EpicPromptSuffix,
		beginEpicPlanner:              d.BeginEpicPlanner,
		afterEpicPlannerRan:           d.AfterEpicPlannerRan,

		triageSem:            make(chan struct{}, d.Config.MaxConcurrentTriageOrDefault()),
		triageCleanupTimeout: defaultTriageCleanupTimeout,
		capabilityCheck:      headless.DefaultCapabilitySelfCheck,
		askOwnerOn:           config.AskOwner,
	}
}

// IsTriageLive reports whether this process itself still has a headless triage call
// genuinely in flight for itemID, per the triageInFlight field's doc comment. This is
// the single source of truth both the core's tombstoneOrphanTriageSessions and
// session.BacklogLifecycleListener's periodic staleness sweep (reconcileOrphanedTriageItems,
// via the TriageRespawner interface this method satisfies) consult — see BUG-055: before
// this method existed, that sweep had its own separate, liveness-blind staleness-only gate
// that could tombstone a call genuinely still running past maxHeadlessTriageSessionStaleness.
func (h *TriageHandlers) IsTriageLive(itemID string) bool {
	_, live := h.triageInFlight.Load(itemID)
	return live
}

// HeadlessAvailable reports whether a headless pool is wired.
func (h *TriageHandlers) HeadlessAvailable() bool {
	return h.headlessPool != nil
}

// SetReviewSpawnGuard wires the lifecycle listener's review-spawn guard into the
// headless re-review paths (TriggerReReview, AutoRespawnReview).
func (h *TriageHandlers) SetReviewSpawnGuard(g *session.ReviewSpawnGuard) {
	h.reviewGuard = g
}

// SetScrollbackManager wires in the scrollback manager used to write a searchable
// session transcript file on the empty-diff codebase-read re-review path. Optional —
// nil (the default) simply omits the "## Session Transcript" prompt section. Safe to
// call concurrently with RPC handlers that read the scrollback manager.
func (h *TriageHandlers) SetScrollbackManager(sm *scrollback.ScrollbackManager) {
	h.scrollbackMu.Lock()
	defer h.scrollbackMu.Unlock()
	h.scrollbackManager = sm
}

// getScrollbackManager returns the current scrollback manager under a read lock.
func (h *TriageHandlers) getScrollbackManager() *scrollback.ScrollbackManager {
	h.scrollbackMu.RLock()
	defer h.scrollbackMu.RUnlock()
	return h.scrollbackManager
}

// SetCapabilityCheck overrides the codebase-read capability self-check instance.
// Exposed for tests, which need a fresh (non-shared) instance to avoid the
// package-level singleton's sync.Once making later tests observe an earlier test's
// cached result. Production callers should rely on the default.
func (h *TriageHandlers) SetCapabilityCheck(c *headless.CodebaseReadCapabilitySelfCheck) {
	h.capabilityCheck = c
}

// SetTriageCleanupTimeout overrides the default timeout for TriggerTriage's
// post-LLM-call DB writes. Exposed for tests; production callers should rely
// on the default.
func (h *TriageHandlers) SetTriageCleanupTimeout(d time.Duration) {
	h.triageCleanupTimeout = d
}

// SetTriageCleanupContextFactory overrides how TriggerTriage creates the contexts for its
// post-LLM-call DB writes. Exposed for tests; production callers should rely on the default.
func (h *TriageHandlers) SetTriageCleanupContextFactory(f func() (context.Context, context.CancelFunc)) {
	h.triageCleanupContextFn = f
}

// newTriageCleanupContext returns a fresh context bounding one batch of post-call persistence
// writes. Callers must invoke it after the LLM call returns, never before: see the
// triageCleanupTimeout field comment.
func (h *TriageHandlers) newTriageCleanupContext() (context.Context, context.CancelFunc) {
	if h.triageCleanupContextFn != nil {
		return h.triageCleanupContextFn()
	}
	return context.WithTimeout(context.Background(), h.triageCleanupTimeout)
}

// SetTriageCompleteHook installs a func invoked with the item's ID as the last
// thing TriggerTriage's background goroutine does on every exit path. Production
// code never sets it; tests use it to wait for the goroutine instead of polling
// item status, which flips before the goroutine's trailing writes land.
func (h *TriageHandlers) SetTriageCompleteHook(hook func(itemID string)) {
	h.triageCompleteHookMu.Lock()
	defer h.triageCompleteHookMu.Unlock()
	h.triageCompleteHook = hook
}

func (h *TriageHandlers) callTriageCompleteHook(itemID string) {
	h.triageCompleteHookMu.Lock()
	hook := h.triageCompleteHook
	h.triageCompleteHookMu.Unlock()
	if hook != nil {
		hook(itemID)
	}
}

// triagePromptFor returns the PipelineEngine's TriagePromptFor when one is wired, or the
// default session.BuildHeadlessTriagePrompt otherwise — mirrors
// session.CachingPipelineEngine's own default-mode fallback for the nil-engine case.
// Used by TriggerTriage's FIRST-triage branch only (Epic 1.5, Story 1.5.3); the
// retriage branch always calls session.BuildHeadlessRetriagePrompt directly and is
// NOT routed through PipelineEngine — "refine the existing plan" is mode-independent
// (research/architecture.md §3).
func (h *TriageHandlers) triagePromptFor(item *backlogdto.BacklogItemData, artifactAbsPath string) string {
	if item.ItemType == epicplan.ItemTypeEpic {
		return pipeline.BuildEpicPlannerPrompt(item) + h.epicPromptSuffix(item)
	}
	engine := h.pipelineEngine()
	if engine == nil {
		return pipeline.BuildHeadlessTriagePrompt(item, artifactAbsPath) + h.epicPromptSuffix(item)
	}
	return engine.TriagePromptFor(item, artifactAbsPath) + h.epicPromptSuffix(item)
}

// reviewPromptFor returns the PipelineEngine's ReviewPromptFor when one is wired, or the
// default session.BuildHeadlessReviewPrompt otherwise — mirrors
// session.CachingPipelineEngine's own default-mode fallback for the nil-engine case.
// Used by TriggerReReview (Epic 1.5, Story 1.5.4); the equivalent seam for
// ReviewGateRunner.Run lives in session/review_gate.go's own reviewPromptFor method.
func (h *TriageHandlers) reviewPromptFor(item *backlogdto.BacklogItemData, acSnapshot []domain.AcCriterion, diff string, diffTruncated bool, verificationNotes string, extras pipeline.ReviewContextExtras) string {
	engine := h.pipelineEngine()
	if engine == nil {
		return pipeline.BuildHeadlessReviewPrompt(item, acSnapshot, diff, diffTruncated, verificationNotes, extras)
	}
	return engine.ReviewPromptFor(item, acSnapshot, diff, diffTruncated, verificationNotes, extras)
}
