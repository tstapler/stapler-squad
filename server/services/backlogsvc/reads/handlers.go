package reads

import (
	"context"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/tokens"
)

// Deps are what the handlers need from BacklogService at construction. Every func is required.
type Deps struct {
	// Storage may be nil; each RPC then answers empty or Unavailable.
	Storage *session.Storage
	Engine  domain.WorkflowEngine

	// EventBus and TokenData are read per call because the core installs them after
	// construction; they may return nils.
	EventBus  func() *events.EventBus
	TokenData func() (tokens.TokenStoreReader, *tokens.PricingTable)

	EnterpriseHosts    func() []string
	AttachDependencies func(ctx context.Context, item *sessionv1.BacklogItem)
	AttachPRSet        func(ctx context.Context, p *sessionv1.BacklogItem, item *backlogdto.BacklogItemData)
	// BuildCostLookup may return nil when token data is not wired.
	BuildCostLookup      func() func(tmuxUUID string) float64
	CheckWorkStageBudget func(itemID string, thresholdUSD *float64, totalCostUSD float64)
}

// ReadHandlers serves the backlog read and watch RPCs. BacklogService embeds it, so
// the RPCs are promoted unchanged.
type ReadHandlers struct {
	storage *session.Storage
	engine  domain.WorkflowEngine

	eventBus  func() *events.EventBus
	tokenData func() (tokens.TokenStoreReader, *tokens.PricingTable)

	enterpriseHosts      func() []string
	attachDependencies   func(ctx context.Context, item *sessionv1.BacklogItem)
	attachPRSet          func(ctx context.Context, p *sessionv1.BacklogItem, item *backlogdto.BacklogItemData)
	buildCostLookup      func() func(tmuxUUID string) float64
	checkWorkStageBudget func(itemID string, thresholdUSD *float64, totalCostUSD float64)
}

// New builds the handlers.
func New(d Deps) *ReadHandlers {
	return &ReadHandlers{
		storage:              d.Storage,
		engine:               d.Engine,
		eventBus:             d.EventBus,
		tokenData:            d.TokenData,
		enterpriseHosts:      d.EnterpriseHosts,
		attachDependencies:   d.AttachDependencies,
		attachPRSet:          d.AttachPRSet,
		buildCostLookup:      d.BuildCostLookup,
		checkWorkStageBudget: d.CheckWorkStageBudget,
	}
}
