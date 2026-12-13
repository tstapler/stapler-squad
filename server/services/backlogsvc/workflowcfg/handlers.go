package workflowcfg

import (
	"context"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// Deps are what the handlers need from BacklogService at construction.
type Deps struct {
	// Storage may be nil; the item-reading RPCs then answer Unavailable.
	Storage *session.Storage
	Engine  domain.WorkflowEngine
	// PipelineEngine is read per call so the core stays its single owner.
	PipelineEngine   func() pipeline.PipelineEngine
	PipelineModeRepo stagecfg.PipelineModeRepository
	// HasUnresolvedBlockers and IsCodeShippedToMain feed BuildGuardInput.
	HasUnresolvedBlockers func(ctx context.Context, itemID string) (bool, error)
	IsCodeShippedToMain   func(ctx context.Context, itemID, repoPath, caller string) bool
}

// ConfigHandlers serves the workflow-configuration RPCs: stages, transitions, gates,
// pipeline modes, liveness definitions, engine status and suggestion dismissal.
// BacklogService embeds it, so the RPCs and setters are promoted unchanged.
type ConfigHandlers struct {
	storage               *session.Storage
	engine                domain.WorkflowEngine
	pipelineEngine        func() pipeline.PipelineEngine
	hasUnresolvedBlockers func(ctx context.Context, itemID string) (bool, error)
	isCodeShippedToMain   func(ctx context.Context, itemID, repoPath, caller string) bool
	engineStatus          *WorkflowEngineStatusSource

	// pipelineModeRepo backs the PipelineMode CRUD RPCs. May be nil in tests;
	// handlers nil-check and return CodeUnavailable.
	pipelineModeRepo stagecfg.PipelineModeRepository

	// livenessRepo backs the LivenessDefinition CRUD RPCs. Set after construction
	// (SetLivenessRepository); nil makes them return CodeUnavailable.
	livenessRepo liveness.LivenessRepository
	// livenessEngine is the engine whose cache the LivenessDefinition writes
	// invalidate, and that triage reads through LivenessEngine. May be nil.
	livenessEngine liveness.LivenessEngine

	// stageCRUDRepo backs the Stage/StageTransition/TransitionGate CRUD RPCs.
	// nil makes them return CodeUnavailable.
	stageCRUDRepo stagecfg.StageCRUDRepository
	// stageConfigEngine is the ConfiguredWorkflowEngine whose cache those writes
	// invalidate. nil makes invalidation a no-op.
	stageConfigEngine CacheInvalidator
	// gateSatisfactionRepo backs RecordGateApproval; nil returns CodeUnavailable.
	gateSatisfactionRepo stagecfg.GateSatisfactionRepository
}

// New builds the handlers; the Set* methods wire the late dependencies.
func New(d Deps) *ConfigHandlers {
	return &ConfigHandlers{
		storage:               d.Storage,
		engine:                d.Engine,
		pipelineEngine:        d.PipelineEngine,
		pipelineModeRepo:      d.PipelineModeRepo,
		hasUnresolvedBlockers: d.HasUnresolvedBlockers,
		isCodeShippedToMain:   d.IsCodeShippedToMain,
	}
}

// CacheInvalidator is the narrow, consumer-defined write-side hook the CRUD
// handlers call after a successful write. Matched via duck typing: the read-side
// engine interfaces deliberately do not declare it. Implemented by
// pipeline.CachingPipelineEngine, liveness.CachingLivenessEngine and
// *session.ConfiguredWorkflowEngine.
type CacheInvalidator interface {
	InvalidateCache(ctx context.Context) error
}

// engineLabel tags the Warn line of a failed invalidation.
type engineLabel string

const (
	engineLabelPipeline engineLabel = "PipelineEngine"
	engineLabelLiveness engineLabel = "LivenessEngine"
	engineLabelWorkflow engineLabel = "ConfiguredWorkflowEngine"
)

// invalidateEngineCache re-fetches engine's cache after a successful write, if
// engine supports it. name and id only label the Warn line. It returns nothing:
// an invalidation failure after a successful DB write must never fail the RPC.
func invalidateEngineCache(ctx context.Context, engine any, name engineLabel, id string) {
	invalidator, ok := engine.(CacheInvalidator)
	if !ok {
		return
	}
	if err := invalidator.InvalidateCache(ctx); err != nil {
		log.WarningLog().Printf("[%s] cache invalidation failed after successful write id=%s: %v — cache may be stale until next successful invalidation", name, id, err)
	}
}

// SetStageCRUDRepository wires the repository backing the Stage/
// StageTransition/TransitionGate CRUD RPCs. nil (the default) makes those
// RPCs return CodeUnavailable, mirroring pipelineModeRepo's nil-guard shape.
func (s *ConfigHandlers) SetStageCRUDRepository(repo stagecfg.StageCRUDRepository) {
	s.stageCRUDRepo = repo
}

// SetStageConfigEngine wires the engine whose stageConfigCache the stage/
// transition/gate CRUD write handlers invalidate on success. nil (the
// default) makes cache invalidation a no-op.
func (s *ConfigHandlers) SetStageConfigEngine(engine CacheInvalidator) {
	s.stageConfigEngine = engine
}

// invalidateStageConfigCache refreshes the stage/transition graph cache after a
// successful stage/transition/gate write. No-op if stageConfigEngine is unwired.
func (s *ConfigHandlers) invalidateStageConfigCache(ctx context.Context, id string) {
	if s.stageConfigEngine == nil {
		return
	}
	invalidateEngineCache(ctx, s.stageConfigEngine, engineLabelWorkflow, id)
}

// SetGateSatisfactionRepository wires the repository backing the
// RecordGateApproval RPC. nil (the default) makes that RPC return
// CodeUnavailable, mirroring stageCRUDRepo's nil-guard shape.
func (s *ConfigHandlers) SetGateSatisfactionRepository(repo stagecfg.GateSatisfactionRepository) {
	s.gateSatisfactionRepo = repo
}

// SetLivenessRepository wires the repository backing the LivenessDefinition
// CRUD RPCs. nil (the default) makes those RPCs return CodeUnavailable,
// mirroring pipelineModeRepo's nil-guard shape.
func (s *ConfigHandlers) SetLivenessRepository(repo liveness.LivenessRepository) {
	s.livenessRepo = repo
}

// SetLivenessEngine wires the LivenessEngine whose cache the LivenessDefinition
// CRUD RPC write handlers invalidate on success. nil (the default) makes
// cache invalidation a no-op.
func (s *ConfigHandlers) SetLivenessEngine(engine liveness.LivenessEngine) {
	s.livenessEngine = engine
}

// LivenessEngine returns the engine SetLivenessEngine installed, or nil.
func (s *ConfigHandlers) LivenessEngine() liveness.LivenessEngine {
	return s.livenessEngine
}

// PipelineModeRepo returns the repository passed at construction, or nil.
func (s *ConfigHandlers) PipelineModeRepo() stagecfg.PipelineModeRepository {
	return s.pipelineModeRepo
}
