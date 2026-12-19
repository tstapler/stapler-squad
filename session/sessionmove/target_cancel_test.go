package sessionmove

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// A source that dies mid-move never sends its abort, so the target keeps a PREPARED row that
// refuses every later move of the session; the operator must be able to cancel it there.
func TestCancelMove_should_AbortAPreparedTargetMove_When_TheSourceNeverSentItsAbort(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	id := mintID(t, a)
	_, err := b.svc.Prepare(ctx, a.id, prepareRequestFor(id, a.session.info, 1, false))
	require.NoError(t, err)

	require.NoError(t, b.svc.CancelMove(ctx, id))

	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
	_, err = b.svc.Prepare(ctx, a.id, prepareRequestFor(mintID(t, a), a.session.info, 1, false))
	assert.NoError(t, err, "the session can be prepared again")
}

// Cancelling an imported target must stay possible (its source may be dead), and when the
// source had already fenced, its RollbackMove still recovers the session off the aborted row.
func TestCancelMove_should_LetTheFencedSourceRollBack_When_AnImportedTargetWasCancelled(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	id := fencedMove(t, a, b)
	ctx := context.Background()

	require.NoError(t, b.svc.CancelMove(ctx, id))

	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
	assert.NoError(t, a.svc.RollbackMove(ctx, id, false), "the aborted target attests it never started the session")
}
