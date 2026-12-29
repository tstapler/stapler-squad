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
// dirtyRepoReader reports one worktree with uncommitted changes, so a scan caches a result.
type dirtyRepoReader struct{ repoReader }

func (dirtyRepoReader) ListWorktrees(string) ([]unfinished.WorktreeInfo, error) {
	return []unfinished.WorktreeInfo{{Path: "/repo-wt", Branch: "feature"}}, nil
}
func (dirtyRepoReader) HasUncommitted(string) (bool, error) { return true, nil }

func TestDismissWorktree_PersistsAndPublishesRemoval(t *testing.T) {
	t.Parallel()
	repo := t.TempDir() // reload drops entries whose repo path is gone
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := unfinished.NewStateStore(statePath)
	require.NoError(t, err)
	bus := events.NewEventBus(32)
	scanner := unfinished.NewScannerWithReader(bus, nil, dirtyRepoReader{})
	ctx, cancel := context.WithCancel(t.Context())
	published, _ := bus.Subscribe(ctx)
	scanner.Start(ctx)
	t.Cleanup(func() { cancel(); scanner.Wait(); bus.Close() })
	next := func(want events.EventType) *events.Event {
		deadline := time.After(10 * time.Second)
		for {
			select {
			case ev := <-published:
				if ev.Type == want {
					return ev
				}
			case <-deadline:
				t.Fatalf("no %v event", want)
				return nil
			}
		}
	}
	scanner.AddRepo(repo)
	next(unfinished.EventUnfinishedScanCompleted)
	_, found := scanner.GetResultByKey(repo, "feature")
	require.True(t, found, "the scan must cache the worktree before it can be dismissed")
	svc := NewUnfinishedWorkService(scanner, store, bus, nil, nil)

	_, err = svc.DismissWorktree(t.Context(), connect.NewRequest(&sessionv1.DismissWorktreeRequest{
		RepoPath: repo, Branch: "feature",
	}))
	require.NoError(t, err)

	assert.Equal(t, repo+"|feature", next(unfinished.EventUnfinishedWorkRemoved).Context)
	_, found = scanner.GetResultByKey(repo, "feature")
	assert.False(t, found, "the dismissed worktree must leave later listings")
	reloaded, err := unfinished.NewStateStore(statePath)
	require.NoError(t, err)
	assert.True(t, reloaded.IsDismissed(repo, "feature"))
}
