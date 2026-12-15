package sessionmove

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// fakeTomb is the target's TombstonePort: it records what the move asks of the held copy.
type fakeTomb struct {
	log *callLog

	mu        sync.Mutex
	held      bool
	pending   bool
	reviveErr error
	finalErr  error
}

func (f *fakeTomb) HoldsTombstone(context.Context, movespec.SessionUUID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held
}

func (f *fakeTomb) PreflightRevival(context.Context, PrepareRequest) []Check {
	return []Check{{ID: "stale_worktree_clean", Status: CheckPass}}
}

func (f *fakeTomb) Revive(_ context.Context, fetch FetchRequest, in ImportedSession) (movespec.TranscriptMode, error) {
	f.log.add("revive %s tip=%s", in.Projection.SessionUUID, fetch.Tip)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reviveErr != nil {
		return "", f.reviveErr
	}
	f.pending = true
	return movespec.TranscriptResumed, nil
}

func (f *fakeTomb) Rollback(_ context.Context, uuid movespec.SessionUUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending {
		return false, nil
	}
	f.log.add("rollback-revival %s", uuid)
	f.pending = false
	return true, nil
}

func (f *fakeTomb) Finalize(_ context.Context, uuid movespec.SessionUUID) error {
	f.log.add("finalize-revival %s", uuid)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = false
	return f.finalErr
}

// returnPair is host A (the sender, owning the session at epoch 2) and host B (the target, holding
// A's archived tombstone from an earlier move at epoch 1), so the return move fences at epoch 3.
func returnPair(t *testing.T) (a, b *host, tomb *fakeTomb) {
	t.Helper()
	a, b = movePair(t, []byte(`{"type":"user"}`+"\n"))
	tomb = &fakeTomb{log: b.log, held: true}
	b.svc.Tomb = tomb
	ctx := context.Background()
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	require.NoError(t, a.store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: a.id, Epoch: 2, State: movespec.OwnershipOwned, UpdatedAt: at,
	}))
	putTombstone(t, b, a.id, movespec.OwnershipFencedAwaitingActivation)
	b.session.checks = []Check{{ID: CheckSessionAbsent, Status: CheckFail, Blocking: true, FixHint: "archived copy held"}}
	return a, b, tomb
}

func putTombstone(t *testing.T, h *host, movedTo movespec.HostID, state movespec.OwnershipState) {
	t.Helper()
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	require.NoError(t, h.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: movedTo, Epoch: 1, State: state, MovedToHostID: movedTo,
		TombstoneAt: &at, RetentionHold: movespec.RetentionHoldMovedTombstone, UpdatedAt: at,
	}))
}

func failingChecks(resp PrepareResponse) []string {
	var ids []string
	for _, c := range resp.Checks {
		if c.Blocking && c.Status == CheckFail {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func TestStartMove_should_ReviveTheHeldTombstoneInPlace_When_TheSessionReturnsToTheHostThatFencedItForThisChain(t *testing.T) {
	t.Parallel()
	a, b, _ := returnPair(t)
	var midway movespec.OwnershipRecord
	b.session.activateFn = func(*movespec.ActivationToken) (string, error) {
		midway = mustOwnership(t, b) // read while the session is being started
		return "resumed", nil
	}

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	calls := b.log.all()
	assertOrder(t, calls, "revive ", "activate ", "finalize-revival ")
	assert.Equal(t, 0, b.log.count("create-imported"), "the row is updated in place, never created again")
	assert.Equal(t, 0, b.log.count("delete-imported"))

	assert.Equal(t, movespec.OwnershipImportPending, midway.State, "the revived copy is import_pending until the grant is honoured")
	assert.Equal(t, movespec.Epoch(2), midway.Epoch)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, midway.RetentionHold, "retention keeps the copy until the session runs")
	own := mustOwnership(t, b)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
	assert.Equal(t, b.id, own.OwnerHostID)
	assert.Equal(t, movespec.Epoch(3), own.Epoch, "the newer epoch wins")
	assert.Empty(t, own.RetentionHold, "the hold is released once the session runs")
}

func TestPrepare_should_PassSessionAbsentAndSayWhy_When_HeldCopyIsTheSendersTombstone(t *testing.T) {
	t.Parallel()
	a, b, _ := returnPair(t)

	resp, err := b.svc.Prepare(context.Background(), a.id, prepareRequestFor(mintID(t, b), a.session.info, 3, true))

	require.NoError(t, err)
	assert.True(t, resp.OK, "%+v", resp.Checks)
	byID := map[string]Check{}
	for _, c := range resp.Checks {
		byID[c.ID] = c
	}
	assert.Equal(t, CheckPass, byID[CheckSessionAbsent].Status)
	assert.Contains(t, byID, CheckTombstoneRevival)
	assert.Contains(t, byID, "stale_worktree_clean", "the held copy's own checks are reported")
}

func TestPrepare_should_StillRefuse_When_TheHeldCopyIsNotTheSendersTombstone(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// target returns the host that holds the copy, after arranging its ownership row.
		target func(t *testing.T, a, b *host, tomb *fakeTomb) *host
	}{
		{"fenced by a move to a different host", func(t *testing.T, _, b *host, _ *fakeTomb) *host {
			putTombstone(t, b, "host-z", movespec.OwnershipMoved)
			return b
		}},
		{"archived by the user with no ownership row", func(t *testing.T, a, _ *host, tomb *fakeTomb) *host {
			return freshTargetWithCopy(t, a, tomb)
		}},
		{"ownership says it is still owned here", func(t *testing.T, _, b *host, _ *fakeTomb) *host {
			require.NoError(t, b.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
				SessionUUID: testUUID, OwnerHostID: b.id, Epoch: 1, State: movespec.OwnershipOwned, UpdatedAt: time.Now(),
			}))
			return b
		}},
		{"revival port not wired", func(_ *testing.T, _, b *host, _ *fakeTomb) *host {
			b.svc.Tomb = nil
			return b
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b, tomb := returnPair(t)
			b = tc.target(t, a, b, tomb)

			resp, err := b.svc.Prepare(context.Background(), a.id, prepareRequestFor(mintID(t, b), a.session.info, 3, true))

			require.NoError(t, err)
			assert.False(t, resp.OK)
			assert.Equal(t, []string{CheckSessionAbsent}, failingChecks(resp))
			assert.Zero(t, b.log.count("revive "))
		})
	}
}

// freshTargetWithCopy is a target that holds an archived copy but has no ownership row for it, as
// when the user archived the session by hand.
func freshTargetWithCopy(t *testing.T, a *host, tomb *fakeTomb) *host {
	t.Helper()
	b := newHost(t, "B2", &sharedRemote{refs: map[movespec.MoveID]string{}})
	b.svc.Tomb = tomb
	b.session.checks = []Check{{ID: CheckSessionAbsent, Status: CheckFail, Blocking: true}}
	pair(t, a, b)
	return b
}

func TestStartMove_should_RestoreTheOldCopyAndOwnership_When_TheMoveAbortsAfterTheRevival(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	a.session.fenceErr = errors.New("pane refused to stop")

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.Equal(t, 1, b.log.count("revive "))
	assert.Equal(t, 1, b.log.count("rollback-revival "), "the old copy is restored")
	assert.Equal(t, 0, b.log.count("finalize-revival "))
	assert.Equal(t, 0, b.log.count("delete-imported"), "the held copy is never deleted")
	assert.Equal(t, 0, b.log.count("activate "))
	assert.False(t, tomb.pending)
	own := mustOwnership(t, b)
	assert.Equal(t, movespec.OwnershipMoved, own.State, "the tombstone is a tombstone again")
	assert.Equal(t, a.id, own.MovedToHostID)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, own.RetentionHold)
	assert.Equal(t, movespec.Epoch(2), own.Epoch)
}

func TestStartMove_should_AbortBeforeTheFence_When_TheRevivalIsRefused(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	tomb.reviveErr = errors.New("movetranscript: existing transcript is not a prefix of the incoming one")

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.ErrorContains(t, err, "not a prefix", "the source learns why")
	assert.Equal(t, 0, a.archived.count("archive "), "the source was never fenced")
	assert.Equal(t, movespec.OwnershipOwned, mustOwnership(t, a).State)
	own := mustOwnership(t, b)
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, own.State, "the held copy's row is untouched")
	assert.Equal(t, movespec.Epoch(1), own.Epoch)
}

func TestImportTombstone_should_RefuseAReplay_When_TheRecordedEpochIsNotBelowTheMove(t *testing.T) {
	t.Parallel()
	_, b, tomb := returnPair(t)
	rec := movespec.MoveRecord{ID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: testUUID, Epoch: 1}
	own, err := b.store.GetOwnership(context.Background(), testUUID)
	require.NoError(t, err)

	_, err = b.svc.reviveTombstone(context.Background(), rec, own, FetchRequest{}, ImportedSession{})

	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, CodeStaleEpoch, pe.Code)
	assert.Zero(t, b.log.count("revive "))
	assert.False(t, tomb.pending)
}

func TestReconcile_should_RollBackARevivedTombstoneInsteadOfDeletingIt_When_NoMoveOwnsIt(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{pending: []movespec.SessionUUID{testUUID}})
	tomb := &fakeTomb{log: h.log, held: true, pending: true}
	h.svc.Tomb = tomb
	require.NoError(t, h.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: "host-a", Epoch: 2, State: movespec.OwnershipImportPending,
		RetentionHold: movespec.RetentionHoldMovedTombstone, UpdatedAt: time.Now(),
	}))

	fs, err := r.Run(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []string{FindingOrphanSwept}, kinds(fs))
	assert.Equal(t, 1, h.log.count("rollback-revival "))
	assert.Zero(t, h.log.count("delete-imported"), "sweeping must not delete the tombstone it revived")
	own := mustOwnership(t, h)
	assert.Equal(t, movespec.OwnershipMoved, own.State)
	assert.Equal(t, movespec.HostID("host-a"), own.MovedToHostID)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, own.RetentionHold)
}

func TestStartMove_should_WarnAndStillFinish_When_DroppingTheOldCopyFails(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	tomb.finalErr = errors.New("disk busy")
	var warned []MoveWarning
	b.svc.OnWarning = func(w MoveWarning) { warned = append(warned, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	require.Len(t, warned, 1)
	assert.Equal(t, "revival_finalize_failed", warned[0].Code)
}
