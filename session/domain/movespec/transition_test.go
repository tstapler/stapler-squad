package movespec

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// legalSource is the independent oracle: every legal (phase, event) pair.
var legalSource = map[MovePhase]map[Event]MovePhase{
	PhasePreparing:       {EventQuiesceRequested: PhaseQuiescing, EventAbortRequested: PhaseAborted},
	PhaseQuiescing:       {EventQuiesced: PhaseTransferring, EventAbortRequested: PhaseAborted},
	PhaseTransferring:    {EventUploadCommitted: PhaseImportRequested, EventAbortRequested: PhaseAborted},
	PhaseImportRequested: {EventImportConfirmed: PhaseImported, EventAbortRequested: PhaseAborted},
	PhaseImported:        {EventFenceCommitted: PhaseFenced, EventAbortRequested: PhaseAborted},
	PhaseFenced: {
		EventGrantSent: PhaseActivating, EventRollbackAttested: PhaseRolledBack, EventForcedTakeover: PhaseForcedTakeover,
	},
	PhaseActivating: {
		EventTargetActive: PhaseFinalized, EventRollbackAttested: PhaseRolledBack, EventForcedTakeover: PhaseForcedTakeover,
	},
}

func TestApply_should_MatchOracle_When_EveryPhaseAndEventIsTried(t *testing.T) {
	t.Parallel()
	for _, p := range AllMovePhases() {
		for _, e := range AllEvents() {
			got, err := Apply(p, e)
			want, legal := legalSource[p][e]
			if legal {
				require.NoError(t, err, "%s/%s", p, e)
				require.Equal(t, want, got, "%s/%s", p, e)
				continue
			}
			require.Error(t, err, "%s/%s", p, e)
			require.Equal(t, p, got, "illegal event must not advance %s/%s", p, e)
			require.True(t, errors.Is(err, ErrIllegalTransition) || errors.Is(err, ErrPostCommitAbort), "%s/%s: %v", p, e, err)
		}
	}
}

func TestApply_should_ReturnIllegalTransition_When_UploadCommittedDuringQuiescing(t *testing.T) {
	t.Parallel()
	_, err := Apply(PhaseQuiescing, EventUploadCommitted)
	require.ErrorIs(t, err, ErrIllegalTransition)
}

func TestApply_should_ReturnPostCommitAbort_When_AbortRequestedAfterFence(t *testing.T) {
	t.Parallel()
	for _, p := range []MovePhase{PhaseFenced, PhaseActivating} {
		_, err := Apply(p, EventAbortRequested)
		require.ErrorIs(t, err, ErrPostCommitAbort, p)
	}
}

func TestApply_should_NeverLeaveTerminal_When_AnyEventIsApplied(t *testing.T) {
	t.Parallel()
	for _, p := range AllMovePhases() {
		if !p.IsTerminal() {
			continue
		}
		for _, e := range AllEvents() {
			got, err := Apply(p, e)
			require.Error(t, err)
			require.Equal(t, p, got)
		}
	}
}

func TestMovePhase_should_PartitionPreAndPostCommit_When_ClassifyingEveryPhase(t *testing.T) {
	t.Parallel()
	for _, p := range AllMovePhases() {
		if p == PhaseAborted {
			require.False(t, p.IsPreCommit())
			require.False(t, p.IsPostCommit())
			continue
		}
		require.NotEqual(t, p.IsPreCommit(), p.IsPostCommit(), p)
	}
}

func TestApply_should_ReachFinalized_When_HappyPathEventsApplied(t *testing.T) {
	t.Parallel()
	p := PhasePreparing
	for _, e := range []Event{
		EventQuiesceRequested, EventQuiesced, EventUploadCommitted, EventImportConfirmed,
		EventFenceCommitted, EventGrantSent, EventTargetActive,
	} {
		var err error
		p, err = Apply(p, e)
		require.NoError(t, err)
	}
	require.Equal(t, PhaseFinalized, p)
}

func TestApplyTarget_should_MatchOracle_When_EveryPhaseAndEventIsTried(t *testing.T) {
	t.Parallel()
	legal := map[TargetPhase]map[TargetEvent]TargetPhase{
		TargetPrepared:   {TargetEventChunkReceived: TargetReceiving, TargetEventAbort: TargetAborted},
		TargetReceiving:  {TargetEventChunkReceived: TargetReceiving, TargetEventUploadCommitted: TargetReceived, TargetEventAbort: TargetAborted},
		TargetReceived:   {TargetEventImported: TargetImported, TargetEventAbort: TargetAborted},
		TargetImported:   {TargetEventActivateGranted: TargetActivating, TargetEventAbort: TargetAborted},
		TargetActivating: {TargetEventStarted: TargetActive, TargetEventReleaseActivating: TargetImported},
	}
	for _, p := range AllTargetPhases() {
		for _, e := range AllTargetEvents() {
			got, err := ApplyTarget(p, e)
			if want, ok := legal[p][e]; ok {
				require.NoError(t, err, "%s/%s", p, e)
				require.Equal(t, want, got)
				continue
			}
			require.Error(t, err, "%s/%s", p, e)
			require.Equal(t, p, got)
		}
	}
}

func TestApplyTarget_should_ReturnAlreadyActivating_When_AbortLosesTheImportedCAS(t *testing.T) {
	t.Parallel()
	for _, p := range []TargetPhase{TargetActivating, TargetActive} {
		_, err := ApplyTarget(p, TargetEventAbort)
		require.ErrorIs(t, err, ErrAlreadyActivating, p)
	}
}

func TestParseMoveID_should_RejectNonULID_When_InputIsMalformed(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "not-a-ulid", "01JEXAMPLEMOVE", "8ZZZZZZZZZZZZZZZZZZZZZZZZZ", "01J5ILOU0000000000000000AA"} {
		_, err := ParseMoveID(bad)
		require.ErrorIs(t, err, ErrInvalidMoveID, bad)
	}
	id, err := ParseMoveID("01J5ZZZZZZZZZZZZZZZZZZZZZZ")
	require.NoError(t, err)
	require.Equal(t, "01J5ZZZZZZZZZZZZZZZZZZZZZZ", id.String())
}

func TestMintMoveID_should_ProduceParseableMonotoneIDs_When_ClockAdvances(t *testing.T) {
	t.Parallel()
	zero := bytes.NewReader(make([]byte, 64))
	a, err := MintMoveID(time.UnixMilli(1_700_000_000_000), zero)
	require.NoError(t, err)
	b, err := MintMoveID(time.UnixMilli(1_700_000_000_001), zero)
	require.NoError(t, err)
	_, err = ParseMoveID(a.String())
	require.NoError(t, err)
	require.Less(t, a.String(), b.String())
	require.Equal(t, "01HF7YAT000000000000000000", a.String())
}

func TestMintMoveID_should_Fail_When_EntropyIsShort(t *testing.T) {
	t.Parallel()
	_, err := MintMoveID(time.UnixMilli(1), bytes.NewReader([]byte{1, 2}))
	require.Error(t, err)
}

func TestParseHostIDAndUUID_should_RejectBadValues(t *testing.T) {
	t.Parallel()
	_, err := ParseHostID("host_01JEXAMPLESRC")
	require.NoError(t, err)
	for _, bad := range []string{"", "-x", "a b", "a/b", "../x"} {
		_, err := ParseHostID(bad)
		require.ErrorIs(t, err, ErrInvalidHostID, bad)
	}
	_, err = ParseSessionUUID("7f3c2a10-1111-4222-8333-944455556666")
	require.NoError(t, err)
	for _, bad := range []string{"", "../../x", "7F3C2A10-1111-4222-8333-944455556666", "7f3c2a10"} {
		_, err := ParseSessionUUID(bad)
		require.ErrorIs(t, err, ErrInvalidSessionUUID, bad)
	}
}

func TestEpoch_should_Increment(t *testing.T) {
	t.Parallel()
	require.Equal(t, Epoch(3), Epoch(2).Next())
}

func TestSubStateAndOwnership_should_ValidateClosedSets(t *testing.T) {
	t.Parallel()
	require.True(t, SubNeedsAttention.Valid())
	require.False(t, SubState("bogus").Valid())
	require.True(t, OwnershipOwned.MayRunLocally())
	for _, s := range []OwnershipState{OwnershipFencedAwaitingActivation, OwnershipMoved, OwnershipImportPending} {
		require.True(t, s.Valid())
		require.False(t, s.MayRunLocally(), s)
	}
}
