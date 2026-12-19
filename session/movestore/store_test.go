package movestore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
)

const (
	testUUID   = "7f3c2a10-1111-4222-8333-944455556666"
	testMove   = "01JEXAMPLEMOVE00000000000A"
	testSource = "host_01JEXAMPLESRC"
	testTarget = "host_01JEXAMPLETGT"
)

var t0 = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

// recordingArchive stands in for instancestore.ArchiveSessionTx and records the call.
type recordingArchive struct {
	calls []string
	err   error
}

func (r *recordingArchive) fn(_ context.Context, _ *ent.Tx, uuid string, _ time.Time) error {
	r.calls = append(r.calls, uuid)
	return r.err
}

func newStore(t *testing.T, archive *recordingArchive) (*Moves, *Failpoints) {
	t.Helper()
	fp := &Failpoints{}
	s := New(entdbtest.NewClient(t), Ports{ArchiveSessionTx: archive.fn})
	s.SetFailpoints(fp)
	return s, fp
}

func sourceMove(id, uuid string, phase movespec.MovePhase) movespec.MoveRecord {
	return movespec.MoveRecord{
		ID: movespec.MoveID(id), SessionUUID: movespec.SessionUUID(uuid), Role: movespec.RoleSource,
		PeerHostID: testTarget, Phase: string(phase), IntentAt: t0,
	}
}

func seedOwnership(t *testing.T, s *Moves, epoch movespec.Epoch) {
	t.Helper()
	require.NoError(t, s.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: testSource, Epoch: epoch, State: movespec.OwnershipOwned, UpdatedAt: t0,
	}))
}

func TestListOwnershipByState_should_ReturnOnlyMatchingRows(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	seedOwnership(t, s, 1)
	other := movespec.OwnershipRecord{SessionUUID: "other-session", OwnerHostID: testSource, Epoch: 2, State: movespec.OwnershipImportPending, UpdatedAt: t0}
	require.NoError(t, s.PutOwnership(ctx, other))

	got, err := s.ListOwnershipByState(ctx, movespec.OwnershipImportPending)
	require.NoError(t, err)
	assert.Equal(t, []movespec.SessionUUID{"other-session"}, got)
	none, err := s.ListOwnershipByState(ctx, movespec.OwnershipMoved)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestCreateMove_should_ReturnErrMoveInProgress_When_SessionHasNonTerminalMove(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))

	err := s.CreateMove(ctx, sourceMove("01JEXAMPLEMOVE00000000000B", testUUID, movespec.PhasePreparing))

	require.ErrorIs(t, err, movespec.ErrMoveInProgress)
}

func TestCreateMove_should_Succeed_When_PriorMoveForSessionIsTerminal(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))
	_, err := s.AdvanceMove(ctx, testMove, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
	require.NoError(t, err)

	require.NoError(t, s.CreateMove(ctx, sourceMove("01JEXAMPLEMOVE00000000000B", testUUID, movespec.PhasePreparing)))
}

func TestCreateMove_should_AllowDifferentSessions_When_BothNonTerminal(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))

	require.NoError(t, s.CreateMove(ctx, sourceMove("01JEXAMPLEMOVE00000000000B", "aaaaaaaa-1111-4222-8333-944455556666", movespec.PhasePreparing)))
}

func TestGetMove_should_WrapNotFound_When_MoveMissing(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})

	_, err := s.GetMove(context.Background(), "01JEXAMPLEMISSING")

	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestAdvanceMove_should_ReturnErrStalePhase_When_ExpectedPhaseDiffers(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))

	_, err := s.AdvanceMove(ctx, testMove, string(movespec.PhaseQuiescing), string(movespec.PhaseTransferring))

	require.ErrorIs(t, err, movespec.ErrStalePhase)
	got, gerr := s.GetMove(ctx, testMove)
	require.NoError(t, gerr)
	assert.Equal(t, string(movespec.PhasePreparing), got.Phase)
}

func TestAdvanceMove_should_MarkTerminal_When_PhaseIsTerminalForRole(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	target := sourceMove(testMove, testUUID, movespec.PhasePreparing)
	target.Role, target.Phase = movespec.RoleTarget, string(movespec.TargetImported)
	require.NoError(t, s.CreateMove(ctx, target))

	// ACTIVE is terminal for a target row but not for a source row.
	got, err := s.AdvanceMove(ctx, testMove, string(movespec.TargetImported), string(movespec.TargetActive))

	require.NoError(t, err)
	assert.True(t, got.Terminal)
}

func TestAdvanceMove_should_LetExactlyOneCaller_When_ActivateAndAbortRace(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	target := sourceMove(testMove, testUUID, movespec.PhasePreparing)
	target.Role, target.Phase = movespec.RoleTarget, string(movespec.TargetImported)
	require.NoError(t, s.CreateMove(ctx, target))

	_, errA := s.AdvanceMove(ctx, testMove, string(movespec.TargetImported), string(movespec.TargetActivating))
	_, errB := s.AdvanceMove(ctx, testMove, string(movespec.TargetImported), string(movespec.TargetAborted))

	require.NoError(t, errA)
	require.ErrorIs(t, errB, movespec.ErrStalePhase)
}

func importedSourceMove(t *testing.T, s *Moves) {
	t.Helper()
	require.NoError(t, s.CreateMove(context.Background(), sourceMove(testMove, testUUID, movespec.PhaseImported)))
}

func fenceInput(epoch movespec.Epoch) FenceInput {
	return FenceInput{MoveID: testMove, SessionUUID: testUUID, NewEpoch: epoch, TargetHostID: testTarget, At: t0.Add(time.Minute)}
}

func TestCommitFence_should_ReturnErrEpochNotMonotone_When_EpochNotGreater(t *testing.T) {
	t.Parallel()
	arch := &recordingArchive{}
	s, _ := newStore(t, arch)
	ctx := context.Background()
	seedOwnership(t, s, 2)
	importedSourceMove(t, s)

	_, err := s.CommitFence(ctx, fenceInput(2))

	require.ErrorIs(t, err, movespec.ErrEpochNotMonotone)
	own, gerr := s.GetOwnership(ctx, testUUID)
	require.NoError(t, gerr)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
	assert.Equal(t, movespec.Epoch(2), own.Epoch)
	assert.Empty(t, arch.calls)
}

func TestCommitFence_should_WriteAllFiveEffects_When_EpochGreater(t *testing.T) {
	t.Parallel()
	arch := &recordingArchive{}
	s, _ := newStore(t, arch)
	ctx := context.Background()
	seedOwnership(t, s, 2)
	importedSourceMove(t, s)

	own, err := s.CommitFence(ctx, fenceInput(3))

	require.NoError(t, err)
	assert.Equal(t, movespec.Epoch(3), own.Epoch)
	assert.Equal(t, movespec.HostID(testTarget), own.OwnerHostID)
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, own.State)
	assert.Equal(t, movespec.HostID(testTarget), own.MovedToHostID)
	require.NotNil(t, own.TombstoneAt)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, own.RetentionHold)
	mv, gerr := s.GetMove(ctx, testMove)
	require.NoError(t, gerr)
	assert.Equal(t, string(movespec.PhaseFenced), mv.Phase)
	assert.Equal(t, movespec.Epoch(3), mv.Epoch)
	assert.Equal(t, []string{testUUID}, arch.calls)
}

func TestCommitFence_should_RollBackAllWrites_When_AnyLaterWriteFails(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FPFenceAfterOwnership, FPFenceAfterPhase, FPFenceBeforeArchive} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			arch := &recordingArchive{}
			s, fp := newStore(t, arch)
			ctx := context.Background()
			seedOwnership(t, s, 2)
			importedSourceMove(t, s)
			fp.Set(name, errors.New("injected"))

			_, err := s.CommitFence(ctx, fenceInput(3))

			require.Error(t, err)
			own, gerr := s.GetOwnership(ctx, testUUID)
			require.NoError(t, gerr)
			assert.Equal(t, movespec.OwnershipOwned, own.State, "ownership rolled back")
			assert.Equal(t, movespec.Epoch(2), own.Epoch)
			assert.Empty(t, own.RetentionHold)
			mv, merr := s.GetMove(ctx, testMove)
			require.NoError(t, merr)
			assert.Equal(t, string(movespec.PhaseImported), mv.Phase, "phase rolled back")
		})
	}
}

func TestCommitFence_should_RollBackAllWrites_When_ArchiveWriteFails(t *testing.T) {
	t.Parallel()
	arch := &recordingArchive{err: errors.New("archive failed")}
	s, _ := newStore(t, arch)
	ctx := context.Background()
	seedOwnership(t, s, 2)
	importedSourceMove(t, s)

	_, err := s.CommitFence(ctx, fenceInput(3))

	require.ErrorContains(t, err, "archive failed")
	own, gerr := s.GetOwnership(ctx, testUUID)
	require.NoError(t, gerr)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
}

func TestCommitFence_should_RefuseFence_When_MoveNotImported(t *testing.T) {
	t.Parallel()
	arch := &recordingArchive{}
	s, _ := newStore(t, arch)
	ctx := context.Background()
	seedOwnership(t, s, 2)
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhaseTransferring)))

	_, err := s.CommitFence(ctx, fenceInput(3))

	require.ErrorIs(t, err, movespec.ErrStalePhase)
	assert.Empty(t, arch.calls)
}

func TestCommitFence_should_ReturnNotFound_When_OwnershipMissing(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	importedSourceMove(t, s)

	_, err := s.CommitFence(context.Background(), fenceInput(3))

	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMoveHold_should_ReportMovedTombstone_When_Fenced(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	seedOwnership(t, s, 2)
	importedSourceMove(t, s)
	reason, held, err := s.MoveHold(ctx, testUUID)
	require.NoError(t, err)
	assert.False(t, held)
	assert.Empty(t, reason)

	_, err = s.CommitFence(ctx, fenceInput(3))
	require.NoError(t, err)
	reason, held, err = s.MoveHold(ctx, testUUID)

	require.NoError(t, err)
	assert.True(t, held)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, reason)
}

func TestListNonTerminalMoves_should_ReturnOnlyNonTerminal(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))
	require.NoError(t, s.CreateMove(ctx, sourceMove("01JEXAMPLEMOVE00000000000B", "aaaaaaaa-1111-4222-8333-944455556666", movespec.PhaseAborted)))

	got, err := s.ListNonTerminalMoves(ctx)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, movespec.MoveID(testMove), got[0].ID)
}

func TestMovedTo_should_NameTheTarget_When_FencedOrMoved(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	seedOwnership(t, s, 2)
	importedSourceMove(t, s)
	host, moved, err := s.MovedTo(ctx, testUUID)
	require.NoError(t, err)
	assert.False(t, moved, "an owned session has not moved")
	assert.Empty(t, host)

	_, err = s.CommitFence(ctx, fenceInput(3))
	require.NoError(t, err)
	host, moved, err = s.MovedTo(ctx, testUUID)

	require.NoError(t, err)
	assert.True(t, moved)
	assert.Equal(t, movespec.HostID(testTarget), host)
}

func TestMovedTo_should_ReportNotMoved_When_NoOwnershipRow(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})

	_, moved, err := s.MovedTo(context.Background(), testUUID)

	require.NoError(t, err)
	assert.False(t, moved)
}

func TestRecordMoveError_should_StoreClassStepAndBoundedMessage_When_AMoveExists(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))

	require.NoError(t, s.RecordMoveError(ctx, testMove, "internal", "QUIESCING", strings.Repeat("x", 4000)))

	got, err := s.GetMove(ctx, testMove)
	require.NoError(t, err)
	assert.Equal(t, "internal", got.LastErrorClass)
	assert.Equal(t, "QUIESCING", got.LastErrorStep)
	assert.Len(t, got.LastError, 512)
	assert.Equal(t, string(movespec.PhasePreparing), got.Phase, "recording a failure must not move the phase")
}

func TestRecordMoveError_should_ReturnNotFound_When_TheMoveIsUnknown(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	err := s.RecordMoveError(context.Background(), "01JEXAMPLEMOVE0000000000ZZ", "internal", "x", "y")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestRecordMoveFallback_should_PersistReasonIdempotently_And_ErrOnUnknownMove(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhaseQuiescing)))

	require.NoError(t, s.RecordMoveFallback(ctx, testMove, movespec.FallbackTranscriptNotLinked))
	require.NoError(t, s.RecordMoveFallback(ctx, testMove, movespec.FallbackTranscriptNotLinked))

	got, err := s.GetMove(ctx, testMove)
	require.NoError(t, err)
	assert.Equal(t, movespec.FallbackTranscriptNotLinked, got.FallbackReason)
	assert.ErrorIs(t, s.RecordMoveFallback(ctx, "nope", movespec.FallbackTranscriptNotLinked), domain.ErrNotFound)
}

func TestListTerminalMoves_should_FilterByRoleTerminalAndWindow(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))
	_, err := s.AdvanceMove(ctx, testMove, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
	require.NoError(t, err)
	live := sourceMove("01JEXAMPLEMOVE00000000000B", "7f3c2a10-1111-4222-8333-944455557777", movespec.PhaseQuiescing)
	require.NoError(t, s.CreateMove(ctx, live))

	got, err := s.ListTerminalMoves(ctx, movespec.RoleSource, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, movespec.MoveID(testMove), got[0].ID)

	none, err := s.ListTerminalMoves(ctx, movespec.RoleSource, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Empty(t, none, "outside the window")
	none, err = s.ListTerminalMoves(ctx, movespec.RoleTarget, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.Empty(t, none, "other role")
}

func TestHasInFlightMove_should_BeTrueOnlyWhileASessionMoveIsNonTerminal(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()

	got, err := s.HasInFlightMove(ctx, testUUID)
	require.NoError(t, err)
	assert.False(t, got, "no move yet")

	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))
	got, err = s.HasInFlightMove(ctx, testUUID)
	require.NoError(t, err)
	assert.True(t, got)
	other, err := s.HasInFlightMove(ctx, "other-session")
	require.NoError(t, err)
	assert.False(t, other, "another session's move is not this session's")

	_, err = s.AdvanceMove(ctx, testMove, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
	require.NoError(t, err)
	got, err = s.HasInFlightMove(ctx, testUUID)
	require.NoError(t, err)
	assert.False(t, got, "a terminal move no longer holds the session")
}

func TestExtendDeadline_should_MoveTheDeadlineOfALiveMoveOnly(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))
	later := t0.Add(time.Hour)

	require.NoError(t, s.ExtendDeadline(ctx, testMove, later))
	rec, err := s.GetMove(ctx, testMove)
	require.NoError(t, err)
	require.NotNil(t, rec.DeadlineAt)
	assert.True(t, rec.DeadlineAt.Equal(later))

	_, err = s.AdvanceMove(ctx, testMove, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
	require.NoError(t, err)
	require.NoError(t, s.ExtendDeadline(ctx, testMove, later.Add(time.Hour)), "a late renewal of an ended move is not an error")
	rec, err = s.GetMove(ctx, testMove)
	require.NoError(t, err)
	assert.True(t, rec.DeadlineAt.Equal(later), "an ended move keeps its deadline")
}

func TestAdvanceMoveIfLapsed_should_RequireAPassedDeadline(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	rec := sourceMove(testMove, testUUID, movespec.PhasePreparing)
	deadline := t0.Add(time.Hour)
	rec.DeadlineAt = &deadline
	require.NoError(t, s.CreateMove(ctx, rec))
	from, to := string(movespec.PhasePreparing), string(movespec.PhaseAborted)

	_, err := s.AdvanceMoveIfLapsed(ctx, testMove, from, to, deadline.Add(-time.Second))
	require.ErrorIs(t, err, movespec.ErrStalePhase, "an unlapsed deadline refuses")

	_, err = s.AdvanceMoveIfLapsed(ctx, testMove, string(movespec.PhaseQuiescing), to, deadline.Add(time.Second))
	require.ErrorIs(t, err, movespec.ErrStalePhase, "another phase refuses")

	got, err := s.AdvanceMoveIfLapsed(ctx, testMove, from, to, deadline.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, to, got.Phase)
	assert.True(t, got.Terminal)
}
