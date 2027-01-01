package mcp

import (
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
)

// ToolModule registers one family of MCP tools. A new family is a new file with
// a constructor returning a ToolModule, plus one entry in defaultToolModules (or
// a WithToolModules option at the composition root). A constructor whose
// dependencies are missing returns a literal nil interface, never a typed-nil
// pointer wrapped in one, and the assembler skips it.
type ToolModule interface {
	Register(s *mcpserver.MCPServer)
}

type toolModuleFunc func(s *mcpserver.MCPServer)

func (f toolModuleFunc) Register(s *mcpserver.MCPServer) { f(s) }

// WithToolModules appends modules to the built-in set; they register after it,
// in the order given.
func WithToolModules(mods ...ToolModule) CoreOption {
	return func(c *coreConfig) { c.extraModules = append(c.extraModules, mods...) }
}

// coreDeps carries NewCore's injected arguments to the module constructors. It only
// assembles handlers over deps built in server/dependencies.go; server/mcp is not a
// composition root (see single_root_guard_test.go).
type coreDeps struct {
	store          session.InstanceStore
	svc            SessionRPC
	sbMgr          TerminalScrollback
	storage        *session.Storage
	eventBus       *events.EventBus
	backlogEnabled func() bool
	autoReopener   backlogtools.AutoReopener
	backlogSvc     backlogtools.BacklogRPC
	liveCheck      func(sessionUUID string) bool
	cfg            coreConfig
	gate           *mcpkit.CallerIdentityGate // built once in defaultToolModules from cfg.wakeMetrics
}

// defaultToolModules lists the built-in families in registration order; the
// order is pinned by tool_set_golden_test.go and TestDefaultToolModules_*.
func defaultToolModules(d coreDeps) []ToolModule {
	if d.storage != nil {
		d.gate = &mcpkit.CallerIdentityGate{Metrics: d.cfg.wakeMetrics, RoleOf: mcpkit.RoleLookupFrom(d.storage.GetItemSessionBySessionUUID)}
	}
	// A nil *session.Storage stored directly in an
	// interface-typed field would be a non-nil interface around a nil pointer,
	// so each gate below is an explicit pointer comparison.
	var diagnoseCheck diagnoseCallerCheck
	if d.storage != nil {
		diagnoseCheck = d.storage.IsDiagnoseCaller
	}
	var liveFinder liveInstanceFinder
	if d.svc != nil {
		liveFinder = d.svc
	}

	createLimiter := newCreateSessionLimiter()
	mods := []ToolModule{
		newDiscoveryModule(d.store),
		newLifecycleModule(d.store, d.svc, diagnoseCheck, createLimiter),
		newTerminalModule(d.store, liveFinder, d.sbMgr, diagnoseCheck),
		newVCSModule(d.store, d.cfg.openWorktree),
		newWorkflowModule(d.svc),
		newRulesModule(d.svc),
		newTaggingRulesModule(d.svc),
		newNotificationsModule(d.svc),
		newHistoryModule(d.svc),
	}
	mods = append(mods, newBacklogModules(d, liveFinder)...)
	mods = append(mods, newIdentityGatedModules(d.gate, d.storage, d.cfg.askRedactor)...)
	mods = append(mods, newGitHubModule(d.cfg.userPRs, d.store, d.svc, createLimiter))
	return append(mods, d.cfg.extraModules...)
}

func registerModules(s *mcpserver.MCPServer, mods []ToolModule) {
	for _, m := range mods {
		if m != nil {
			m.Register(s)
		}
	}
}

func newDiscoveryModule(store session.InstanceStore) ToolModule {
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerDiscoveryTools(s, &discoveryHandlers{store: store, publicURL: publicURLFromEnv()})
	})
}

func newLifecycleModule(store session.InstanceStore, svc SessionLifecycle, diagnoseCheck diagnoseCallerCheck, createLimiter *tokenBucket) ToolModule {
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerLifecycleTools(s, &lifecycleHandlers{store: store, svc: svc, diagnoseCheck: diagnoseCheck, publicURL: publicURLFromEnv(), createLimiter: createLimiter})
	})
}

func newTerminalModule(store session.InstanceStore, live liveInstanceFinder, sbMgr TerminalScrollback, diagnoseCheck diagnoseCallerCheck) ToolModule {
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerTerminalTools(s, &terminalHandlers{
			store:         store,
			live:          live,
			scrollback:    sbMgr,
			writeLim:      newTokenBucket(writeRateLimitPerSec, writeRateLimitPerSec),
			diagnoseCheck: diagnoseCheck,
		})
	})
}

func newVCSModule(store session.InstanceStore, open WorktreeOpener) ToolModule {
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerVCSTools(s, &vcsHandlers{store: store, open: open}) })
}

func newWorkflowModule(svc WorkflowRPC) ToolModule {
	if svc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerWorkflowTools(s, &workflowHandlers{svc: svc}) })
}

func newRulesModule(svc ApprovalRulesRPC) ToolModule {
	if svc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerRulesTools(s, &rulesHandlers{svc: svc}) })
}

func newTaggingRulesModule(svc TaggingRulesRPC) ToolModule {
	if svc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerTaggingRulesTools(s, &taggingRulesHandlers{svc: svc}) })
}

func newNotificationsModule(svc NotificationHistoryRPC) ToolModule {
	if svc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerNotificationTools(s, &notificationHandlers{svc: svc}) })
}

func newHistoryModule(svc ClaudeHistoryRPC) ToolModule {
	if svc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) { registerHistoryTools(s, &historyHandlers{svc: svc}) })
}

// newBacklogModules builds the backlog-gated families. One backlogtools.Toolset
// is shared by the backlog, stuck-report and guidance modules (guidance calls
// resolveItemLink). Gated on storage and the live backlog flag at startup;
// handlers re-check the flag per call.
func newBacklogModules(d coreDeps, liveFinder liveInstanceFinder) []ToolModule {
	if d.storage == nil || (d.backlogEnabled != nil && !d.backlogEnabled()) {
		return nil
	}
	backlog := backlogtools.New(backlogDeps(d))
	return []ToolModule{
		toolModuleFunc(backlog.RegisterBacklog),
		toolModuleFunc(backlog.RegisterStuckReport),
		newClaimModule(d.backlogSvc, d.backlogEnabled),
		toolModuleFunc(func(s *mcpserver.MCPServer) {
			// d.storage is non-nil here (early return above), so the interface is never a boxed nil.
			registerGoalTools(s, &goalHandlers{storage: d.storage, peers: d.cfg.peers, store: d.store, eventBus: d.eventBus, enabledCheck: d.backlogEnabled})
		}),
		toolModuleFunc(backlog.RegisterGuidance),
		newFlowModule(d.cfg.flowSvc, d.backlogEnabled),
		toolModuleFunc(func(s *mcpserver.MCPServer) {
			registerDiagnoseTools(s, newDiagnoseHandlers(d, liveFinder))
		}),
	}
}

// backlogDeps maps NewCore's arguments onto the backlog tool families. The caller has
// checked d.storage is non-nil, so the guidance slice is never a boxed nil.
func backlogDeps(d coreDeps) backlogtools.Deps {
	return backlogtools.Deps{
		Gate:             d.gate,
		Storage:          d.storage,
		Store:            d.store,
		EventBus:         d.eventBus,
		ReviewStopper:    d.svc,
		ReviewTrigger:    d.svc,
		EnabledCheck:     d.backlogEnabled,
		AutoReopener:     d.autoReopener,
		BacklogSvc:       d.backlogSvc,
		LiveCheck:        d.liveCheck,
		Plugins:          d.cfg.plugins,
		RefParser:        d.cfg.refParser,
		PRCheckerFactory: stuckReportCheckerFactory(d.cfg.openWorktree),
		GitHub:           d.cfg.github,
		ArmAnswerWake:    newPeerHelpHandlers(d.gate, d.storage).armAnswerWake,
	}
}

func newDiagnoseHandlers(d coreDeps, liveFinder liveInstanceFinder) *diagnoseHandlers {
	return &diagnoseHandlers{storage: d.storage, live: liveFinder, eventBus: d.eventBus, nudgeGate: d.cfg.nudgeGate}
}

func newClaimModule(backlogSvc backlogtools.BacklogRPC, enabled func() bool) ToolModule {
	if backlogSvc == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerClaimTools(s, &claimHandlers{svc: backlogSvc, enabledCheck: enabled})
	})
}

// newFlowModule always registers: a nil flowSvc makes the tools answer ErrUnavailable.
func newFlowModule(flowSvc FlowService, enabled func() bool) ToolModule {
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerFlowTools(s, &flowHandlers{svc: flowSvc, enabledCheck: enabled})
	})
}

// newIdentityGatedModules returns the wake, peer-help, owner-action and ask_owner
// modules, which share one identity gate and (all but wake) one handler set.
func newIdentityGatedModules(gate *mcpkit.CallerIdentityGate, storage *session.Storage, askRedactor func(string) string) []ToolModule {
	if storage == nil || gate == nil {
		return nil
	}
	// storage is non-nil here (early return above), so the interface is never a boxed nil.
	peerHelp := newPeerHelpHandlers(gate, storage)
	return []ToolModule{
		toolModuleFunc(func(s *mcpserver.MCPServer) { registerWakeTools(s, newWakeHandlers(gate)) }),
		toolModuleFunc(func(s *mcpserver.MCPServer) { registerPeerHelpTools(s, peerHelp) }),
		toolModuleFunc(func(s *mcpserver.MCPServer) { registerOwnerActionTools(s, peerHelp) }),
		toolModuleFunc(func(s *mcpserver.MCPServer) {
			registerAskOwnerTool(s, &askOwnerHandlers{peerHelpHandlers: peerHelp, asks: storage, redact: askRedactor})
		}),
	}
}

func newGitHubModule(prCache UserPRSource, store session.InstanceStore, svc SessionCreator, createLimiter *tokenBucket) ToolModule {
	if prCache == nil {
		return nil
	}
	return toolModuleFunc(func(s *mcpserver.MCPServer) {
		registerGitHubTools(s, &githubHandlers{cache: prCache, store: store, svc: svc, createLimiter: createLimiter, publicURL: publicURLFromEnv()})
	})
}
