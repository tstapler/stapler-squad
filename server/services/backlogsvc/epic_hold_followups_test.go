package backlogsvc

import (
	"context"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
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

// blockingCreator never finishes a spawn until its context ends or release is closed.
type blockingCreator struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (c *blockingCreator) block(ctx context.Context) (*instance.Instance, error) {
	c.once.Do(func() { close(c.started) })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.release:
		return nil, context.Canceled
	}
}

func (c *blockingCreator) CreateDirectorySession(ctx context.Context, _ string, _ domain.SessionSpawnOptions) (*instance.Instance, error) {
	return c.block(ctx)
}

func (c *blockingCreator) CreateWorktreeSession(ctx context.Context, _, _ string, _ domain.SessionSpawnOptions) (*instance.Instance, error) {
	return c.block(ctx)
}

func TestShutdown_should_CancelAnEpicDispatch_And_RollItsClaimBack(t *testing.T) {
	t.Parallel()
	f := newEpicDecompFixture(t)
	child := f.child(t, "contract", epicplan.SubtypeContract, []string{"api"})
	creator := &blockingCreator{started: make(chan struct{}), release: make(chan struct{})}
	f.svc.sessionCreator = creator
	t.Cleanup(func() { close(creator.release) }) // runs before the fixture's Shutdown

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
	case <-stopped:
	case <-time.After(e2eWait):
		t.Fatal("Shutdown waited for the dispatch instead of cancelling it")
	}
	assert.Equal(t, "ready", f.status(t, child.ID), "a cancelled spawn must not strand the claim in in_progress")
}
