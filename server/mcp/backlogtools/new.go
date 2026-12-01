// Package backlogtools holds the backlog, stuck-report and guidance MCP tools. server/mcp
// assembles it over dependencies the composition root built.
package backlogtools

import (
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
)

// Deps are the injected dependencies of the backlog tool families; BacklogHandlers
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
}

// New builds the one handler set shared by the backlog, stuck-report and guidance tools.
func New(d Deps) *BacklogHandlers {
	return &BacklogHandlers{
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
	}
}
