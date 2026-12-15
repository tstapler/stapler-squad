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

// An imported target may pair with a source that already fenced; cancelling it there would
// strand the session on neither host, so only the source's RollbackMove may settle it.
func TestCancelMove_should_RefuseAnImportedTargetMove_When_TheSourceMayHaveFenced(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	id := fencedMove(t, a, b)

	err := b.svc.CancelMove(context.Background(), id)

	require.ErrorIs(t, err, movespec.ErrPostCommitAbort)
	assert.Equal(t, string(movespec.TargetImported), mustMove(t, b, id).Phase)
}
