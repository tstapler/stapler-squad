// Package backlogtools holds the backlog, stuck-report and guidance MCP tools. server/mcp
// assembles it over dependencies the composition root built.
package backlogtools

import (
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
)

// Deps are the injected dependencies of the backlog tool families; backlogHandlers
// documents what each nil value means.
type Deps struct {
	Gate             *mcpkit.CallerIdentityGate
	Storage          *session.Storage // required; it also serves the guidance tools
	Store            session.InstanceStore
	EventBus         *events.EventBus
	ReviewStopper    ReviewCompletionSignaler
	ReviewTrigger    ReviewTrigger
	EnabledCheck     func() bool
	AutoReopener     AutoReopener
	BacklogSvc       BacklogRPC
	LiveCheck        func(sessionUUID string) bool
	Plugins          *session.PluginRegistry
	RefParser        TrackerRefParser
	PRCheckerFactory func(repoPath string) StuckReportPRChecker
	GitHub           mcpkit.GitHub
	// ArmAnswerWake wakes a session when its guidance request is answered.
	ArmAnswerWake AnswerWakeArmer
}

// Toolset is the one handler set shared by the backlog, stuck-report and guidance tools.
type Toolset struct{ h *backlogHandlers }

// RegisterBacklog registers the backlog item tools.
func (t Toolset) RegisterBacklog(s *mcpserver.MCPServer) { registerBacklogTools(s, t.h) }

// RegisterStuckReport registers get_backlog_stuck_report.
func (t Toolset) RegisterStuckReport(s *mcpserver.MCPServer) { registerStuckReportTools(s, t.h) }

// RegisterGuidance registers the guidance request tools.
func (t Toolset) RegisterGuidance(s *mcpserver.MCPServer) { registerGuidanceTools(s, t.h) }

// New builds the toolset over the injected dependencies.
func New(d Deps) Toolset {
	return Toolset{h: &backlogHandlers{
		gate:             d.Gate,
		storage:          d.Storage,
		guidance:         d.Storage,
		store:            d.Store,
		eventBus:         d.EventBus,
		reviewStopper:    d.ReviewStopper,
		reviewTrigger:    d.ReviewTrigger,
		enabledCheck:     d.EnabledCheck,
		autoReopener:     d.AutoReopener,
		backlogSvc:       d.BacklogSvc,
		liveCheck:        d.LiveCheck,
		plugins:          d.Plugins,
		refParser:        d.RefParser,
		prCheckerFactory: d.PRCheckerFactory,
		github:           d.GitHub,
		armAnswerWake:    d.ArmAnswerWake,
	}}
}
