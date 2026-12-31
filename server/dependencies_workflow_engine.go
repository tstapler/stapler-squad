package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/actuator"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/workflowcfg"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/shadowledger"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// WorkflowEngineWiring is the production workflow-engine stack: the selector
// that BacklogService, the SyncLoops and the Storage gate consult, the shadow
// recorder it feeds, and the actuator's read side of that recorder.
type WorkflowEngineWiring struct {
	// Engine is the only engine handed to BacklogService and SyncLoop. It must
	// never be handed to BacklogLifecycleListener, which needs the concrete
	// *session.ConfiguredWorkflowEngine (see BacklogLifecycleListener.workflowEngine).
	Engine *workflowengine.SwitchableWorkflowEngine
	// Modes resolves each caller class's mode from live config.
	Modes *workflowengine.FlagClassModeSource
	// Recorder persists the shadow ledger; its Run is started with the server.
	Recorder *shadowledger.ShadowLedgerRecorder
	// Soak backs /actuator/workflow-engine.
	Soak *actuator.WorkflowEngineSoakSource
	// Status backs GetWorkflowEngineStatus; GateWired is filled by InjectTransitionGate.
	Status *workflowcfg.WorkflowEngineStatusSource
}

// newWorkflowEngineWiring builds the selector over def and cfgEngine (nil
// when stage-config construction failed; the selector then answers from Default)
// with the shadow recorder in place before any engine call can happen.
func newWorkflowEngineWiring(def *workflowengine.DefaultWorkflowEngine, cfgEngine *workflowengine.ConfiguredWorkflowEngine, entClient *ent.Client, loadConfig func() *config.Config) *WorkflowEngineWiring {
	dir, err := shadowledger.ShadowLedgerDir()
	if err != nil {
		log.Warn("workflow engine shadow ledger directory unavailable; the soak window will not persist", "err", err)
		dir = ""
	}
	recorder := shadowledger.NewShadowLedgerRecorder(dir)
	modes := flagsvc.NewWorkflowEngineClassModeSource(loadConfig, nil)
	engine := workflowengine.NewSwitchableWorkflowEngine(def, cfgEngine, modes,
		workflowengine.WithShadowRecorder(recorder),
		workflowengine.WithConfigLabeler(shadowledger.NewConfigLabeler(stageFingerprintFunc(entClient), nil)),
	)

	soak := &actuator.WorkflowEngineSoakSource{
		Ledger: func() (workflowengine.ShadowLedger, error) { return recorder.Snapshot(), nil },
		AnyClassEnforced: func() bool {
			cfg := loadConfig()
			return config.EffectiveWorkflowEngineEnforce(cfg) || config.EffectiveWorkflowEngineEnforceAgent(cfg) || config.EffectiveWorkflowEngineEnforceSystem(cfg)
		},
	}
	if dir != "" {
		soak.ReproPath = shadowledger.ShadowLedgerPath(dir)
	}
	if entClient != nil && cfgEngine != nil {
		soak.ConfigDiff = actuator.NewWorkflowEngineConfigDiff(entClient, cfgEngine)
	}

	status := &workflowcfg.WorkflowEngineStatusSource{
		ModeFor:          modes.ModeFor,
		Ledger:           soak.Ledger,
		ConfigDiff:       soak.ConfigDiff,
		InvalidatorWired: func() bool { return cfgEngine != nil },
		FallbackActive:   func() bool { return anyFallback(engine) },
	}

	logWorkflowEngineStartup(modes.Mode(), cfgEngine)
	return &WorkflowEngineWiring{Engine: engine, Modes: modes, Recorder: recorder, Soak: soak, Status: status}
}

// InjectTransitionGate wires the selector and the denial reporter into storage
// in one call, so the gate can never be live without its reporter, and logs the
// startup line that says so.
func (w *WorkflowEngineWiring) InjectTransitionGate(storage *session.Storage, reporter backlogdto.TransitionDeniedReporter) error {
	if err := storage.SetTransitionGate(w.Engine, reporter); err != nil {
		return fmt.Errorf("inject transition gate: %w", err)
	}
	w.Status.GateWired = storage.TransitionGateWired
	log.Info(transitionGateStartupLine(storage, reporter != nil, w.Modes))
	return nil
}

// anyFallback reports whether the enforce composition has ever answered from
// Default because the Configured engine was unusable.
func anyFallback(e *workflowengine.SwitchableWorkflowEngine) bool {
	for _, r := range []workflowengine.FallbackReason{workflowengine.FallbackCfgNil, workflowengine.FallbackCacheEmpty, workflowengine.FallbackLoadError} {
		if e.FallbackTotal(r) > 0 {
			return true
		}
	}
	return false
}

// transitionGateStartupLine is the line an operator greps for to confirm the
// choke point is live. The system class has no enforce flag until Task 1.5.8g,
// so it reads shadow (or off when the shadow flag is off).
func transitionGateStartupLine(storage *session.Storage, reporterWired bool, modes workflowengine.ClassModeSource) string {
	wired := func(b bool) string {
		if b {
			return "wired"
		}
		return "unwired"
	}
	classModes := make([]string, 0, 3)
	for _, c := range []domain.CallerClass{domain.ClassOperator, domain.ClassAgent, domain.ClassSystem} {
		classModes = append(classModes, fmt.Sprintf("%s:%s", c, engineModeName(modes.ModeFor(c))))
	}
	return fmt.Sprintf("workflow engine gate: transition_gate=%s reporter=%s class_modes=%s",
		wired(storage.TransitionGateWired()), wired(reporterWired), strings.Join(classModes, ","))
}

// RegisterStatusDetail shows the shadow divergence count on the shadow flag's status line.
func (w *WorkflowEngineWiring) RegisterStatusDetail(svc *services.SessionService) {
	svc.SetStatusDetailProvider(config.WorkflowEngineShadowFeatureFlag,
		flagsvc.WorkflowEngineShadowStatusDetail(w.Recorder.Snapshot, time.Now))
}

func stageFingerprintFunc(entClient *ent.Client) func() (string, error) {
	return func() (string, error) {
		if entClient == nil {
			return "", fmt.Errorf("no ent client")
		}
		return workflowengine.StageConfigFingerprint(context.Background(), entClient)
	}
}

// logWorkflowEngineStartup logs the one line an operator greps for. A nil
// cfgEngine means stage/transition/gate CRUD writes cannot invalidate any
// cache, so that case is a WARN.
func logWorkflowEngineStartup(mode workflowengine.EngineMode, cfgEngine *workflowengine.ConfiguredWorkflowEngine) {
	msg := fmt.Sprintf("workflow engine: mode=%s configured_loaded=%t invalidator_wired=%t",
		engineModeName(mode), cfgEngine != nil && cfgEngine.HasAnyStage(), cfgEngine != nil)
	if cfgEngine == nil {
		log.Warn(msg)
		return
	}
	log.Info(msg)
}

func engineModeName(m workflowengine.EngineMode) string {
	switch m {
	case workflowengine.ModeOff:
		return "off"
	case workflowengine.ModeShadow:
		return "shadow"
	case workflowengine.ModeEnforce:
		return "enforce"
	}
	return "unknown"
}
