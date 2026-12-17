package sessionmove

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

type fakeInventory struct{ live, pending []movespec.SessionUUID }

func (f fakeInventory) Live(context.Context) ([]movespec.SessionUUID, error) { return f.live, nil }
func (f fakeInventory) ImportPending(context.Context) ([]movespec.SessionUUID, error) {
	return f.pending, nil
}

func newReconciler(t *testing.T, inv fakeInventory) (Reconciler, *host) {
	t.Helper()
	h := newHost(t, "R", &sharedRemote{refs: map[movespec.MoveID]string{}})
	return Reconciler{Svc: h.svc, Inv: inv}, h
}

func putOwner(t *testing.T, h *host, owner movespec.HostID, state movespec.OwnershipState) {
	t.Helper()
	require.NoError(t, h.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: owner, Epoch: 3, State: state, UpdatedAt: time.Now(),
	}))
}

func kinds(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

func TestReconcile_should_FenceLiveSession_When_AnotherHostOwnsIt(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{live: []movespec.SessionUUID{testUUID}})
	putOwner(t, h, "other-host", movespec.OwnershipOwned)
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{FindingSelfFenced}, kinds(fs))
	assert.Equal(t, 1, h.log.count("fence-local"))
}

func TestReconcile_should_FenceLiveSession_When_StateIsMovedAwayEvenForSelf(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{live: []movespec.SessionUUID{testUUID}})
	putOwner(t, h, h.id, movespec.OwnershipMoved)
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{FindingSelfFenced}, kinds(fs))
}

func TestReconcile_should_LeaveSessionAlone_When_OwnedHereOrNeverMoved(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{live: []movespec.SessionUUID{testUUID}})
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Empty(t, fs, "no ownership row means never moved")
	putOwner(t, h, h.id, movespec.OwnershipOwned)
	fs, err = r.Run(context.Background())
	require.NoError(t, err)
	assert.Empty(t, fs)
	assert.Zero(t, h.log.count("fence-local"))
}

func TestReconcile_should_SkipSession_When_AMoveIsInFlight(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{live: []movespec.SessionUUID{testUUID}, pending: []movespec.SessionUUID{testUUID}})
	putOwner(t, h, "other-host", movespec.OwnershipOwned)
	require.NoError(t, h.store.CreateMove(context.Background(), movespec.MoveRecord{
		ID: mintID(t, h), SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: "p",
		Phase: string(movespec.TargetActivating), Epoch: 4, IntentAt: time.Now(),
	}))
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Empty(t, fs, "the move engine owns a session with a non-terminal move")
	assert.Zero(t, h.log.count("fence-local"))
	assert.Zero(t, h.log.count("delete-imported"))
}

func TestReconcile_should_SweepImport_When_NoMoveWorksOnIt(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{pending: []movespec.SessionUUID{testUUID}})
	putOwner(t, h, "other-host", movespec.OwnershipImportPending)
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{FindingOrphanSwept}, kinds(fs))
	assert.Equal(t, 1, h.log.count("delete-imported"))
	assert.Equal(t, movespec.OwnershipImportPending, mustOwnership(t, h).State, "the fence row must survive the sweep")
}

func TestReconcile_should_FlagOverdueMove_When_DeadlinePassed(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{})
	past := time.Now().Add(-time.Hour)
	id := mintID(t, h)
	// A source row: target rows have their own lease handling and never report move_overdue.
	require.NoError(t, h.store.CreateMove(context.Background(), movespec.MoveRecord{
		ID: id, SessionUUID: testUUID, Role: movespec.RoleSource, PeerHostID: "p",
		Phase: string(movespec.PhaseTransferring), Epoch: 4, IntentAt: time.Now(), DeadlineAt: &past,
	}))
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	require.Len(t, fs, 1)
	assert.Equal(t, FindingMoveOverdue, fs[0].Kind)
	assert.Equal(t, id, fs[0].MoveID)
}

func TestReconcile_should_DoNothing_When_FlagsOff(t *testing.T) {
	t.Parallel()
	r, h := newReconciler(t, fakeInventory{live: []movespec.SessionUUID{testUUID}})
	putOwner(t, h, "other-host", movespec.OwnershipOwned)
	h.flags.on = false
	fs, err := r.Run(context.Background())
	require.NoError(t, err)
	assert.Empty(t, fs)
	assert.Zero(t, h.log.count("fence-local"))
}
