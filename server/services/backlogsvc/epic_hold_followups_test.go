package backlogsvc

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestHeldIntegrationCheck_should_OnlyPassTheReviewReopenGate(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ctx := context.Background()
	checkID := f.failedCheck(t)
	require.NotEmpty(t, f.svc.escalateEpic(ctx, f.reload(t, f.epic.ID), "test", "hold the epic?"))

	assert.True(t, f.svc.DispatchHeld(ctx, checkID), "stale-work, autonomous-stall and PR-fix gates hold the check")
	assert.True(t, f.svc.remediationWouldBeHeld(ctx, checkID, domain.StuckReasonStaleWork))
	assert.True(t, f.svc.remediationWouldBeHeld(ctx, checkID, domain.StuckReasonAutonomousStuck))
	assert.True(t, f.svc.remediationWouldBeHeld(ctx, checkID, domain.StuckReasonPRNeedsFix))
	assert.False(t, f.svc.remediationWouldBeHeld(ctx, checkID, domain.StuckReasonBouncing), "a failed check is handed off")

	f.svc.epicItemsFlag = func() bool { return false }
	assert.True(t, f.svc.remediationWouldBeHeld(ctx, checkID, domain.StuckReasonBouncing), "with epics off nothing hands the check off")
}

func TestDispatchHeld_should_ResolveHoldRows_When_TheHoldLifts(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixtureWith(t, 1, 0)
	ctx := context.Background()
	a := f.child(t, "a", epicplan.SubtypeContract, []string{"a"})
	b := f.child(t, "b", epicplan.SubtypeTracerBullet, []string{"b"})
	f.move(t, a.ID, "in_progress")
	f.move(t, b.ID, "in_progress")
	require.True(t, f.svc.DispatchHeld(ctx, b.ID))
	require.Contains(t, f.stuckReasons(t, b.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP)

	_, err := f.svc.TransitionBacklogItemStatus(ctx, connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{ItemId: a.ID, TargetStatus: "ready", OverrideReason: "free the slot"}))
	require.NoError(t, err)

	require.False(t, f.svc.DispatchHeld(ctx, b.ID))
	assert.NotContains(t, f.stuckReasons(t, b.ID), sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP)
}

// gatedCreator holds each spawn until release closes and, like the real session creator,
// ignores its context.
type gatedCreator struct {
	SessionCreator
	started chan struct{}
	release chan struct{}
	once    sync.Once
	spawns  atomic.Int32
}

func (c *gatedCreator) gate() {
	c.spawns.Add(1)
	c.once.Do(func() { close(c.started) })
	<-c.release
}

func (c *gatedCreator) CreateDirectorySession(ctx context.Context, path string, opts domain.SessionSpawnOptions) (*instance.Instance, error) {
	c.gate()
	return c.SessionCreator.CreateDirectorySession(ctx, path, opts)
}

func (c *gatedCreator) CreateWorktreeSession(ctx context.Context, repo, path string, opts domain.SessionSpawnOptions) (*instance.Instance, error) {
	c.gate()
	return c.SessionCreator.CreateWorktreeSession(ctx, repo, path, opts)
}

func (f *epicDecompFixture) queuedItem(t *testing.T, title string) string {
	t.Helper()
	item, err := f.svc.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: title, RepoPath: f.repo, SkipPlanning: true, Status: string(domain.BacklogStatusQueued)})
	require.NoError(t, err)
	return item.ID
}

// shutdownMidSpawn runs an epic dispatch and shuts the service down while its first spawn is
// still in the creator.
func (f *epicDecompFixture) shutdownMidSpawn(t *testing.T) *gatedCreator {
	t.Helper()
	creator := &gatedCreator{SessionCreator: f.creator, started: make(chan struct{}), release: make(chan struct{})}
	f.svc.sessionCreator = creator
	open := sync.OnceFunc(func() { close(creator.release) })
	t.Cleanup(open) // runs before the fixture's Shutdown

	f.svc.dispatchEpicsSoon()
	select {
	case <-creator.started:
	case <-time.After(e2eWait):
		t.Fatal("the dispatch never reached the session creator")
	}
	stopped := make(chan struct{})
	go func() {
		f.svc.Shutdown()
		close(stopped)
	}()
	select {
	case <-f.svc.shutdownCtx.Done():
	case <-time.After(e2eWait):
		t.Fatal("Shutdown did not cancel the service context")
	}
	open()
	select {
	case <-stopped:
	case <-time.After(e2eWait):
		t.Fatal("Shutdown did not return")
	}
	return creator
}

func TestShutdown_should_LinkTheSpawnInFlight_And_StartNoOther_When_EpicDispatchIsCancelled(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	ids := []string{f.queuedItem(t, "first"), f.queuedItem(t, "second")}

	creator := f.shutdownMidSpawn(t)

	assert.EqualValues(t, 1, creator.spawns.Load(), "no spawn starts after Shutdown")
	statuses := make([]string, 0, len(ids))
	for _, id := range ids {
		status := f.status(t, id)
		statuses = append(statuses, status)
		sessions, err := f.svc.storage.ListItemSessions(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, status == "in_progress", len(sessions) == 1, "a started agent stays linked to its claimed item")
	}
	assert.ElementsMatch(t, []string{"in_progress", "queued"}, statuses)
}

func TestShutdown_should_SpendNoRetryAttempt_When_TheSpawnInFlightFails(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	id := f.queuedItem(t, "only")
	f.creator.setErr(errors.New("tmux server is gone"))

	f.shutdownMidSpawn(t)

	assert.Equal(t, "queued", f.status(t, id))
	assert.NotContains(t, f.stuckReasons(t, id), sessionv1.StuckReason_STUCK_REASON_SPAWN_FAILED)
}
