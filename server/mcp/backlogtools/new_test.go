package backlogtools

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/session"
)

type stubDriverStopper struct{}

func (stubDriverStopper) StopDriverForSession(string)    {}
func (stubDriverStopper) TriggerReviewForSession(string) {}

type stubRefParser struct{ TrackerRefParser }

// Every Deps field must reach the handler: a dropped line would silently disable a tool behaviour.
func TestNew_should_CarryEveryDepIntoTheHandlers(t *testing.T) {
	t.Parallel()
	var enabled, live, factory, armed int
	d := Deps{
		Gate:          &mcpkit.CallerIdentityGate{},
		Storage:       mcptest.NewTestBacklogStorage(t),
		Store:         &mcptest.StubStore{},
		EventBus:      events.NewEventBus(1),
		ReviewStopper: stubDriverStopper{},
		ReviewTrigger: stubDriverStopper{},
		EnabledCheck:  func() bool { enabled++; return true },
		AutoReopener:  &mcptest.FakeAutoReopenSpawner{},
		BacklogSvc:    &backlogsvc.BacklogService{},
		LiveCheck:     func(string) bool { live++; return true },
		Plugins:       &session.PluginRegistry{},
		RefParser:     stubRefParser{},
		PRCheckerFactory: func(string) StuckReportPRChecker {
			factory++
			return nil
		},
		GitHub: mcptest.HTTPGitHub{},
		ArmAnswerWake: func(context.Context, string, string) error {
			armed++
			return nil
		},
	}
	depsValue := reflect.ValueOf(d)
	for i := range depsValue.NumField() {
		require.False(t, depsValue.Field(i).IsZero(), "give Deps.%s a value here and assert it below", depsValue.Type().Field(i).Name)
	}

	h := New(d).h
	require.NoError(t, h.armAnswerWake(context.Background(), "asker", "id"))
	assert.Equal(t, 1, armed)

	assert.Same(t, d.Gate, h.gate)
	assert.Same(t, d.Storage, h.storage)
	assert.Same(t, d.Storage, h.guidance)
	assert.Same(t, d.Store, h.store)
	assert.Same(t, d.EventBus, h.eventBus)
	assert.Equal(t, d.ReviewStopper, h.reviewStopper)
	assert.Equal(t, d.ReviewTrigger, h.reviewTrigger)
	assert.Same(t, d.AutoReopener, h.autoReopener)
	assert.Same(t, d.BacklogSvc, h.backlogSvc)
	assert.Same(t, d.Plugins, h.plugins)
	assert.Equal(t, d.RefParser, h.refParser)
	assert.Equal(t, d.GitHub, h.github)
	require.NotNil(t, h.enabledCheck)
	require.NotNil(t, h.liveCheck)
	require.NotNil(t, h.prCheckerFactory)
	h.enabledCheck()
	h.liveCheck("s")
	h.prCheckerFactory("repo")
	assert.Equal(t, [3]int{1, 1, 1}, [3]int{enabled, live, factory})
}
