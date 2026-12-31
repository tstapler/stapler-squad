package sessionmove

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A client that gives up on StartMove (ssq's 15s default timeout) must not strand the move: the
// engine drives on a context the caller cannot cancel.
func TestStartMove_should_FinishTheMove_When_TheCallerContextIsCanceledMidDrive(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, randomBytes(t, 1<<10))
	ctx, cancel := context.WithCancel(context.Background())
	a.session.onQuiesce = cancel

	id, err := a.svc.StartMove(ctx, testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	rec := mustMove(t, a, id)
	assert.True(t, rec.Terminal)
	assert.Equal(t, "FINALIZED", rec.Phase)
}
