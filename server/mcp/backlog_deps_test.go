package mcp

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/session"
)

type stubRefParser struct{ backlogtools.TrackerRefParser }

// Pins each line of backlogDeps: a dropped mapping would leave a tool silently unwired.
func TestBacklogDeps_should_MapEveryNewCoreArgument(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	var enabled, live int
	var openedRepo string
	d := coreDeps{
		store:          &mcptest.StubStore{},
		svc:            realSession{services.NewSessionService(storage, nil)},
		storage:        storage,
		eventBus:       events.NewEventBus(1),
		backlogEnabled: func() bool { enabled++; return true },
		autoReopener:   &mcptest.FakeAutoReopenSpawner{},
		backlogSvc:     &backlogsvc.BacklogService{},
		liveCheck:      func(string) bool { live++; return true },
		gate:           &mcpkit.CallerIdentityGate{},
		cfg: newCoreConfig([]CoreOption{
			WithPluginRegistry(&session.PluginRegistry{}),
			WithTrackerRefParser(stubRefParser{}),
			WithGitHub(mcptest.HTTPGitHub{}),
			WithWorktreeOpener(func(repoPath, _, _, _, _ string) Worktree { openedRepo = repoPath; return nil }),
		}),
	}

	got := backlogDeps(d)

	v := reflect.ValueOf(got)
	for i := range v.NumField() {
		require.False(t, v.Field(i).IsZero(), "backlogDeps leaves Deps.%s unset", v.Type().Field(i).Name)
	}
	assert.Same(t, d.gate, got.Gate)
	assert.Same(t, d.storage, got.Storage)
	assert.Same(t, d.store, got.Store)
	assert.Same(t, d.eventBus, got.EventBus)
	assert.Equal(t, d.svc, got.ReviewStopper)
	assert.Equal(t, d.svc, got.ReviewTrigger)
	assert.Same(t, d.autoReopener, got.AutoReopener)
	assert.Same(t, d.backlogSvc, got.BacklogSvc)
	assert.Same(t, d.cfg.plugins, got.Plugins)
	assert.Equal(t, d.cfg.refParser, got.RefParser)
	assert.Equal(t, d.cfg.github, got.GitHub)
	got.EnabledCheck()
	got.LiveCheck("s")
	got.PRCheckerFactory("repo")
	assert.Equal(t, [2]int{1, 1}, [2]int{enabled, live})
	assert.Equal(t, "repo", openedRepo)
}
