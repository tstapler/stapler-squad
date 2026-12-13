package reads

import (
	"context"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/tokens"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// newTestReadHandlers fills every port with an inert stand-in. The core's real
// wiring is covered by backlogsvc's own wiring test.
func newTestReadHandlers(storage *session.Storage, bus *events.EventBus) *ReadHandlers {
	return New(Deps{
		Storage:              storage,
		Engine:               workflowengine.NewDefaultWorkflowEngine(),
		EventBus:             func() *events.EventBus { return bus },
		TokenData:            func() (tokens.TokenStoreReader, *tokens.PricingTable) { return nil, nil },
		EnterpriseHosts:      func() []string { return nil },
		AttachDependencies:   func(context.Context, *sessionv1.BacklogItem) {},
		AttachPRSet:          func(context.Context, *sessionv1.BacklogItem, *backlogdto.BacklogItemData) {},
		BuildCostLookup:      func() func(string) float64 { return nil },
		CheckWorkStageBudget: func(string, *float64, float64) {},
	})
}
