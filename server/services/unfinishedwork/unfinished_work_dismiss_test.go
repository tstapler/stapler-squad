package unfinishedwork

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/unfinished"
)

// The e2e Dismiss test stubs this RPC, so the handler's effects are asserted here.
func TestDismissWorktree_PersistsAndPublishesRemoval(t *testing.T) {
	t.Parallel()
	store, err := unfinished.NewStateStore(filepath.Join(t.TempDir(), "state.json"))
	require.NoError(t, err)
	bus := events.NewEventBus(8)
	t.Cleanup(bus.Close)
	published, _ := bus.Subscribe(t.Context())
	svc := NewUnfinishedWorkService(unfinished.NewScannerWithReader(bus, nil, repoReader{}), store, bus, nil, nil)

	_, err = svc.DismissWorktree(context.Background(), connect.NewRequest(&sessionv1.DismissWorktreeRequest{
		RepoPath: "/repo", Branch: "feature",
	}))
	require.NoError(t, err)

	assert.True(t, store.IsDismissed("/repo", "feature"))
	select {
	case ev := <-published:
		assert.Equal(t, unfinished.EventUnfinishedWorkRemoved, ev.Type)
		assert.Equal(t, "/repo|feature", ev.Context)
	case <-time.After(10 * time.Second):
		t.Fatal("no removal event")
	}
}
