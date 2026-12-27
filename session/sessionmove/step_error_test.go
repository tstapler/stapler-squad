package sessionmove

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type failureSink struct {
	mu  sync.Mutex
	got []StepFailure
}

func (s *failureSink) add(f StepFailure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, f)
}

func (s *failureSink) all() []StepFailure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]StepFailure(nil), s.got...)
}

func TestDrive_should_RecordAndReportTheFailingStep_When_AStepFails(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.quiesceErr = errors.New("commit exploded")
	sink := &failureSink{}
	a.svc.OnStepError = sink.add

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	require.NotEmpty(t, id)
	got := sink.all()
	require.Len(t, got, 1)
	assert.Equal(t, id, got[0].MoveID)
	assert.Equal(t, "source", got[0].Side)
	assert.Equal(t, "QUIESCING", got[0].Step)
	assert.ErrorContains(t, got[0].Err, "commit exploded")
	rec := mustMove(t, a, id)
	assert.Equal(t, "QUIESCING", rec.LastErrorStep)
	assert.Contains(t, rec.LastError, "commit exploded")
	assert.Equal(t, "internal", rec.LastErrorClass)
}

func TestDrive_should_NotReportAFailure_When_TheMoveCompletes(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, randomBytes(t, 1<<10))
	sink := &failureSink{}
	a.svc.OnStepError = sink.add

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Empty(t, sink.all())
	assert.Empty(t, mustMove(t, a, id).LastError)
}
