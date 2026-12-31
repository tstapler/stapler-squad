package movestore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
)

func TestRecordStep_should_ReplayStoredResponse_When_SameRequestRepeats(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	first := movespec.StepRecord{MoveID: testMove, Step: "prepare", RequestSHA256: "aa", Status: 200, Body: []byte(`{"phase":"PREPARED"}`)}
	stored, replayed, err := s.RecordStep(ctx, first)
	require.NoError(t, err)
	assert.False(t, replayed)
	assert.Equal(t, first.Body, stored.Body)

	again := first
	again.Body = []byte(`{"phase":"DIFFERENT"}`)
	stored, replayed, err = s.RecordStep(ctx, again)

	require.NoError(t, err)
	assert.True(t, replayed)
	assert.Equal(t, first.Body, stored.Body, "the first response wins; the repeat has no effect")
}

func TestRecordStep_should_ReturnErrStepConflict_When_RequestHashDiffers(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	_, _, err := s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "prepare", RequestSHA256: "aa", Status: 200})
	require.NoError(t, err)

	_, _, err = s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "prepare", RequestSHA256: "bb", Status: 200})

	require.ErrorIs(t, err, movespec.ErrStepConflict)
}

func TestRecordStep_should_KeepStepsIndependent_When_StepNamesDiffer(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	_, _, err := s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "prepare", RequestSHA256: "aa", Status: 200})
	require.NoError(t, err)

	_, replayed, err := s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "abort", RequestSHA256: "bb", Status: 200})

	require.NoError(t, err)
	assert.False(t, replayed)
}

func TestRecordStepTx_should_RollBackLedgerRow_When_EffectFails(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()

	_, _, err := s.RecordStepWith(ctx, movespec.StepRecord{MoveID: testMove, Step: "import", RequestSHA256: "aa", Status: 200},
		func(context.Context, *ent.Tx) error { return assert.AnError })

	require.ErrorIs(t, err, assert.AnError)
	_, replayed, err := s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "import", RequestSHA256: "aa", Status: 200})
	require.NoError(t, err)
	assert.False(t, replayed, "a failed effect leaves no ledger row, so the retry runs the effect again")
}

func TestGetStep_should_ReturnStoredRecord_When_StepRecorded_AndNotFoundOtherwise(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t, &recordingArchive{})
	ctx := context.Background()
	require.NoError(t, s.CreateMove(ctx, sourceMove(testMove, testUUID, movespec.PhasePreparing)))

	_, found, err := s.GetStep(ctx, testMove, "quiesce")
	require.NoError(t, err)
	assert.False(t, found)

	_, _, err = s.RecordStep(ctx, movespec.StepRecord{MoveID: testMove, Step: "quiesce", RequestSHA256: "h", Status: 200, Body: []byte(`{"a":1}`)})
	require.NoError(t, err)
	got, found, err := s.GetStep(ctx, testMove, "quiesce")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, []byte(`{"a":1}`), got.Body)
	assert.Equal(t, 200, got.Status)
}
