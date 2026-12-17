package sessionmove

import (
	"context"
	"errors"
	"fmt"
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

	mu          sync.Mutex
	held        bool
	pending     bool
	pendingMove movespec.MoveID
	reviveErr   error
	finalErr    error
	rollbackErr error
	pendingErr  error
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
	if f.pending && f.pendingMove != fetch.MoveID {
		return "", errors.New("a revival of this session by another move is still pending")
	}
	f.pending, f.pendingMove = true, fetch.MoveID
	return movespec.TranscriptResumed, nil
}

func (f *fakeTomb) Rollback(_ context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending || (moveID != "" && moveID != f.pendingMove) {
		return false, nil
	}
	f.log.add("rollback-revival %s", uuid)
	if f.rollbackErr != nil {
		return true, f.rollbackErr
	}
	f.pending = false
	return true, nil
}

func (f *fakeTomb) Finalize(_ context.Context, uuid movespec.SessionUUID, _ movespec.MoveID) error {
	f.log.add("finalize-revival %s", uuid)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = false
	return f.finalErr
}

func (f *fakeTomb) Pending(context.Context) ([]PendingRevival, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending {
		return nil, f.pendingErr
	}
	return []PendingRevival{{SessionUUID: testUUID, MoveID: f.pendingMove}}, f.pendingErr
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
	assert.Zero(t, b.log.count("rollback-revival "), "the port rolled itself back; there is nothing pending")
	assert.Zero(t, b.log.count("delete-imported"), "a refused revival must not delete the copy it was refused on")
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

func TestDiscardImport_should_KeepAPreexistingCopy_When_NoRevivalIsPending(t *testing.T) {
	t.Parallel()
	_, b, _ := returnPair(t)
	rec := movespec.MoveRecord{ID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: testUUID, Epoch: 3}

	b.svc.discardImport(context.Background(), rec)

	assert.Zero(t, b.log.count("delete-imported"), "the archived copy was here before this move; it is not ours to delete")
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, mustOwnership(t, b).State)
}

func TestDiscardImport_should_DeleteTheImport_When_NoCopyPreexisted(t *testing.T) {
	t.Parallel()
	_, b, tomb := returnPair(t)
	tomb.held = false // the instance is gone: only a stale ownership row remains
	rec := movespec.MoveRecord{ID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: testUUID, Epoch: 3}

	b.svc.discardImport(context.Background(), rec)

	assert.Equal(t, 1, b.log.count("delete-imported"))
}

func TestDiscardImport_should_DeleteTheImport_When_TheRowCarriesNoMovedTombstoneHold(t *testing.T) {
	t.Parallel()
	_, b, _ := returnPair(t)
	own := mustOwnership(t, b)
	own.RetentionHold = ""
	require.NoError(t, b.store.PutOwnership(context.Background(), own))
	rec := movespec.MoveRecord{ID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: testUUID, Epoch: 3}

	b.svc.discardImport(context.Background(), rec)

	assert.Equal(t, 1, b.log.count("delete-imported"), "without the hold the row is a fresh import, not a kept tombstone")
}

func TestAbort_should_RollBackAMarkerLeftBeforeIMPORTED_And_IgnoreAnotherMovesMarker(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	ctx := context.Background()
	id := mintID(t, b)
	require.NoError(t, b.store.CreateMove(ctx, movespec.MoveRecord{
		ID: id, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
		Phase: string(movespec.TargetReceiving), Epoch: 3, IntentAt: b.svc.now(),
	}))
	tomb.pending, tomb.pendingMove = true, "01J5OTHERMOVE00000000000000"

	_, err := b.svc.Abort(ctx, a.id, AbortRequest{MoveID: id})
	require.NoError(t, err)
	assert.Zero(t, b.log.count("rollback-revival "), "another move's leftover is not this move's to undo")
	assert.Equal(t, 1, b.log.count("discard-fetched "), "nothing was restored, so the move's own fetch goes")

	id2 := mintID(t, b)
	tomb.pending, tomb.pendingMove = true, id2
	require.NoError(t, b.store.CreateMove(ctx, movespec.MoveRecord{
		ID: id2, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
		Phase: string(movespec.TargetReceiving), Epoch: 3, IntentAt: b.svc.now(),
	}))
	_, err = b.svc.Abort(ctx, a.id, AbortRequest{MoveID: id2})
	require.NoError(t, err)
	assert.Equal(t, 1, b.log.count("rollback-revival "), "a crash inside the revival is undone by the abort")
	assert.Equal(t, 1, b.log.count("discard-fetched "), "a restored copy is kept, so its worktree is not discarded")
	assert.Zero(t, b.log.count("delete-imported"))
}

func TestRecover_should_SettleRevivalsByTheirMovesPhase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		phase    movespec.TargetPhase
		rollback int
		finalize int
		// ownEpoch, when set, is the epoch of the ownership row the crash left behind.
		ownEpoch movespec.Epoch
	}{
		{movespec.TargetReceiving, 1, 0, 0},
		{movespec.TargetAborted, 1, 0, 0},
		{movespec.TargetImported, 0, 0, 0},
		{movespec.TargetActivating, 0, 0, 0},
		{movespec.TargetActive, 0, 1, 0},
		{movespec.TargetActivating, 0, 1, 3},
		{movespec.TargetActivating, 0, 0, 2},
		{movespec.TargetImported, 0, 1, 4},
	} {
		t.Run(fmt.Sprintf("%s/ownership-epoch-%d", tc.phase, tc.ownEpoch), func(t *testing.T) {
			t.Parallel()
			a, b, tomb := returnPair(t)
			ctx := context.Background()
			id := mintID(t, b)
			require.NoError(t, b.store.CreateMove(ctx, movespec.MoveRecord{
				ID: id, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
				Phase: string(movespec.TargetPrepared), Epoch: 3, IntentAt: b.svc.now(),
			}))
			setTargetPhase(t, b, id, tc.phase)
			tomb.pending, tomb.pendingMove = true, id
			if tc.ownEpoch != 0 {
				own := mustOwnership(t, b)
				own.Epoch, own.State = tc.ownEpoch, movespec.OwnershipOwned
				require.NoError(t, b.store.PutOwnership(ctx, own))
			}

			require.NoError(t, b.svc.Recover(ctx))

			assert.Equal(t, tc.rollback, b.log.count("rollback-revival "))
			assert.Equal(t, tc.finalize, b.log.count("finalize-revival "))
		})
	}
}

type getMoveFailsStore struct {
	Store
	err error
}

func (s getMoveFailsStore) GetMove(context.Context, movespec.MoveID) (movespec.MoveRecord, error) {
	return movespec.MoveRecord{}, s.err
}

func TestRecover_should_LeaveARevivalAlone_When_TheMoveLookupFailsTransiently(t *testing.T) {
	t.Parallel()
	_, b, tomb := returnPair(t)
	ctx := context.Background()
	tomb.pending, tomb.pendingMove = true, mintID(t, b)
	b.svc.Store = getMoveFailsStore{Store: b.svc.Store, err: errors.New("database is locked")}

	err := b.svc.Recover(ctx)

	require.Error(t, err)
	assert.Zero(t, b.log.count("rollback-revival "), "a store error must not roll back a revival that may be live")
	assert.Zero(t, b.log.count("finalize-revival "))
}

func TestRecover_should_RollBackARevival_When_ItsMoveRecordIsGone(t *testing.T) {
	t.Parallel()
	_, b, tomb := returnPair(t)
	tomb.pending, tomb.pendingMove = true, mintID(t, b)

	require.NoError(t, b.svc.Recover(context.Background()))

	assert.Equal(t, 1, b.log.count("rollback-revival "))
}

func setTargetPhase(t *testing.T, h *host, id movespec.MoveID, to movespec.TargetPhase) {
	t.Helper()
	if to == movespec.TargetPrepared {
		return
	}
	_, err := h.store.AdvanceMove(context.Background(), id, string(movespec.TargetPrepared), string(to))
	require.NoError(t, err)
}

func TestRestoreKeptCopy_should_LeaveTheRowForTheReconciler_When_TheRollbackFailed(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{pending: []movespec.SessionUUID{testUUID}})
	tomb := &fakeTomb{log: h.log, held: true, pending: true, rollbackErr: errors.New("worktree has changes")}
	h.svc.Tomb = tomb
	require.NoError(t, h.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: "host-a", Epoch: 2, State: movespec.OwnershipImportPending,
		RetentionHold: movespec.RetentionHoldMovedTombstone, UpdatedAt: time.Now(),
	}))

	fs, err := r.Run(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []string{FindingFault}, kinds(fs))
	assert.Zero(t, h.log.count("delete-imported"), "a failed rollback never falls through to deleting the copy")
	assert.Equal(t, movespec.OwnershipImportPending, mustOwnership(t, h).State, "the row stays so the next pass retries")
}

// leftoverFromEarlierMove records the marker a crash left on b: an earlier move (epoch 1) revived
// the copy, and the session has run on b since.
func leftoverFromEarlierMove(t *testing.T, a, b *host, tomb *fakeTomb, phase movespec.TargetPhase) {
	t.Helper()
	ctx := context.Background()
	id := mintID(t, b)
	require.NoError(t, b.store.CreateMove(ctx, movespec.MoveRecord{
		ID: id, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
		Phase: string(movespec.TargetPrepared), Epoch: 1, IntentAt: b.svc.now(),
	}))
	setTargetPhase(t, b, id, phase)
	tomb.pending, tomb.pendingMove = true, id
}

func TestStartMove_should_FinalizeAnEarlierMovesLeftoverMarkerThenRevive_When_ThatMoveIsActive(t *testing.T) {
	t.Parallel()
	// Only a terminal ACTIVE record gets past Prepare's one-move-per-session guard; the
	// ACTIVATING-with-ownership case is settled by Recover (see TestRecover_should_SettleRevivalsByTheirMovesPhase).
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetActive)

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	assertOrder(t, b.log.all(), "finalize-revival ", "revive ", "activate ")
	assert.Zero(t, b.log.count("rollback-revival "), "the earlier move's copy is the live one; never roll it back")
}

func TestSettleLeftoverRevival_should_LeaveAnInFlightRevivalAlone_And_ReviveRefuses(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetImported)
	own := mustOwnership(t, b)
	own.Epoch = 0 // the import has not started the session: ownership is still below the move's epoch
	require.NoError(t, b.store.PutOwnership(context.Background(), own))
	rec := movespec.MoveRecord{ID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: testUUID, Epoch: 3}

	require.NoError(t, b.svc.settleLeftoverRevival(context.Background(), testUUID, rec.ID))
	assert.Zero(t, b.log.count("rollback-revival "))
	assert.Zero(t, b.log.count("finalize-revival "))
	assert.True(t, tomb.pending, "an in-flight revival is left alone")

	_, err := b.svc.reviveTombstone(context.Background(), rec, mustOwnership(t, b), FetchRequest{MoveID: rec.ID}, ImportedSession{})
	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, CodePreflightFailed, pe.Code, "the port refuses to build on another move's revival")
}

func TestSettleLeftoverRevival_should_OnlyTouchTheSessionBeingRevived(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetActive)

	require.NoError(t, b.svc.settleLeftoverRevival(context.Background(), "some-other-session", "01J5ZZZZZZZZZZZZZZZZZZZZZZ"))

	assert.Zero(t, b.log.count("finalize-revival "))
	assert.Zero(t, b.log.count("rollback-revival "))
}

func TestSettleRevival_should_ReportAPortFailure_And_NotSwallowIt(t *testing.T) {
	t.Parallel()
	for name, arrange := range map[string]func(*fakeTomb) movespec.TargetPhase{
		"finalize fails": func(f *fakeTomb) movespec.TargetPhase {
			f.finalErr = errors.New("disk busy")
			return movespec.TargetActive
		},
		"rollback fails": func(f *fakeTomb) movespec.TargetPhase {
			f.rollbackErr = errors.New("worktree has changes")
			return movespec.TargetAborted
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b, tomb := returnPair(t)
			phase := arrange(tomb)
			leftoverFromEarlierMove(t, a, b, tomb, phase)

			err := b.svc.Recover(context.Background())

			require.Error(t, err)
		})
	}
}

func TestStartMove_should_NotLeakLocalDetailToThePeer_When_AnEarlierRevivalCannotBeSettled(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetAborted)
	tomb.rollbackErr = errors.New("movegit: worktree at /Users/x/secret-dir is at abc123")
	var warned []MoveWarning
	b.svc.OnWarning = func(w MoveWarning) { warned = append(warned, w) }

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret-dir")
	require.NotEmpty(t, warned)
	assert.Contains(t, warned[len(warned)-1].Detail, "secret-dir", "the detail is kept in the target's own log")
}

func TestStartMove_should_RollBackAnAbortedMovesMarkerThenRevive(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetAborted)

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assertOrder(t, b.log.all(), "rollback-revival ", "revive ", "activate ")
}

func TestRecover_should_SettleTheReadableRevivals_And_ReportTheDamagedOne(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	leftoverFromEarlierMove(t, a, b, tomb, movespec.TargetActive)
	tomb.pendingErr = errors.New("skipped bad.json: decode revival marker")

	err := b.svc.Recover(context.Background())

	require.ErrorContains(t, err, "bad.json")
	assert.Equal(t, 1, b.log.count("finalize-revival "), "one damaged marker must not stop the others settling")
}

func TestStartMove_should_StillRevive_When_ADamagedMarkerBelongsToAnotherSession(t *testing.T) {
	t.Parallel()
	a, b, tomb := returnPair(t)
	tomb.pendingErr = errors.New("skipped other-session.json: decode revival marker")
	var warned []MoveWarning
	b.svc.OnWarning = func(w MoveWarning) { warned = append(warned, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	require.NotEmpty(t, warned)
	assert.Equal(t, "revival_pending_unreadable", warned[0].Code)
}
