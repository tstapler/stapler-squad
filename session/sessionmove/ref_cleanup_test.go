package sessionmove

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// reconcilerFor wraps h's service in a Reconciler with no live or imported sessions.
func reconcilerFor(h *host) Reconciler { return Reconciler{Svc: h.svc, Inv: fakeInventory{}} }

func TestAbort_should_LeaveRefForTheReconciler_When_CleanupFails_And_ReconcilerDeletesIt(t *testing.T) {
	t.Parallel()
	remote := &sharedRemote{refs: map[movespec.MoveID]string{}}
	a, b := newHost(t, "A", remote), newHost(t, "B", remote)
	pair(t, a, b)
	serve(t, a, b, allowGate{allow: true})
	a.seedSession(t, []byte("conversation"))
	b.code.fetchErr = errors.New("branch not fetchable")
	a.code.setCleanupErr(errors.New("origin unreachable"))
	var failures []StepFailure
	a.svc.OnStepError = func(f StepFailure) { failures = append(failures, f) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.True(t, remote.has(id), "the failed cleanup leaves the ref on the remote")
	var cleanup []StepFailure
	for _, f := range failures {
		if f.Step == stepRefCleaned {
			cleanup = append(cleanup, f)
		}
	}
	require.Len(t, cleanup, 1, "a failed ref cleanup is reported, never swallowed")

	a.code.setCleanupErr(nil)
	fs, rerr := reconcilerFor(a).Run(context.Background())
	require.NoError(t, rerr)
	assert.Equal(t, []string{FindingRefCleaned}, kinds(fs))
	assert.Equal(t, id, fs[0].MoveID)
	assert.False(t, remote.has(id), "the reconciler deleted the leaked ref")

	fs, rerr = reconcilerFor(a).Run(context.Background())
	require.NoError(t, rerr)
	assert.Empty(t, fs, "a cleaned ref is recorded and never retried")

	before := a.log.count("cleanup-ref")
	require.NoError(t, a.svc.cleanupRef(context.Background(), id))
	assert.Equal(t, before, a.log.count("cleanup-ref"), "cleanupRef is a no-op once recorded")
}

func TestReconcile_should_RetryRefCleanup_When_FinalizedMoveCleanupFailed(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.code.setCleanupErr(errors.New("origin unreachable"))

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)
	require.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)

	r := reconcilerFor(a)
	fs, rerr := r.Run(context.Background())
	require.NoError(t, rerr)
	assert.Equal(t, []string{FindingFault}, kinds(fs), "still failing: reported, retried next pass")
	assert.Equal(t, 2, a.log.count("cleanup-ref"))

	a.code.setCleanupErr(nil)
	fs, rerr = r.Run(context.Background())
	require.NoError(t, rerr)
	assert.Equal(t, []string{FindingRefCleaned}, kinds(fs))
}

func TestReconcile_should_IgnoreMovesOutsideTheCleanupWindow(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.code.setCleanupErr(errors.New("origin unreachable"))
	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)
	a.code.setCleanupErr(nil)
	a.svc.Now = func() time.Time { return time.Now().Add(RefCleanupWindow + time.Hour) }

	fs, rerr := reconcilerFor(a).Run(context.Background())

	require.NoError(t, rerr)
	assert.Empty(t, fs)
	assert.Equal(t, 1, a.log.count("cleanup-ref"), "only the original attempt ran")
}

func TestReconcile_should_NotTouchTargetRowsOrLiveMoves_WhenSweepingRefs(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)

	fs, rerr := reconcilerFor(b).Run(context.Background())

	require.NoError(t, rerr)
	assert.Empty(t, fs)
	assert.Zero(t, b.log.count("cleanup-ref"), "the target published no ref")
}

func TestAbort_should_NotCallCodeCleanup_When_TheMoveNeverQuiesced(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	b.session.checks = []Check{{ID: "claude_authenticated", Status: CheckFail, Blocking: true}}

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrPreflightFailed)
	assert.Zero(t, a.log.count("cleanup-ref"), "nothing was published")
	_, done, gerr := a.store.GetStep(context.Background(), id, stepRefCleaned)
	require.NoError(t, gerr)
	assert.True(t, done, "recorded, so the reconciler never retries it")
}

func TestReconcile_should_KeepRetrying_When_CleanupFailsBecauseTheDirIsUnknown(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.code.setCleanupErr(errors.New("move dir unknown"))
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)

	for range 2 {
		fs, rerr := reconcilerFor(a).Run(context.Background())
		require.NoError(t, rerr)
		assert.Equal(t, []string{FindingFault}, kinds(fs))
	}
	_, done, _ := a.store.GetStep(context.Background(), id, stepRefCleaned)
	assert.False(t, done)
}
