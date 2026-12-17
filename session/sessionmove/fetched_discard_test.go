package sessionmove

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A target that fetched the code but failed to create the record has nothing for DeleteImported to
// delete, yet the worktree and branch it fetched stay behind and break every retry.
func TestAbort_should_DiscardTheFetchedCode_When_TheTargetFailedAfterFetchingIt(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	b.session.createErr = errors.New("persist failed")

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.Equal(t, 1, b.log.count("fetch "), "the target did fetch")
	assert.GreaterOrEqual(t, b.log.count("discard-fetched "+string(testUUID)), 1, "the aborted target must undo its fetch (idempotent, so more than once is fine)")
}

func TestAbort_should_DiscardTheFetchedCode_When_AnImportedTargetIsCancelled(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	id := fencedMove(t, a, b)

	require.NoError(t, b.svc.CancelMove(context.Background(), id))

	assert.GreaterOrEqual(t, b.log.count("discard-fetched "+string(testUUID)), 1)
}

// A crash between the fetch and the import record leaves a worktree no record points at; the
// operator's cancel on the pre-IMPORTED target must clear it.
func TestCancelMove_should_DiscardTheFetchedCode_When_TheTargetNeverReachedImported(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	id := mintID(t, a)
	_, err := b.svc.Prepare(ctx, a.id, prepareRequestFor(id, a.session.info, 1, false))
	require.NoError(t, err)

	require.NoError(t, b.svc.CancelMove(ctx, id))

	assert.GreaterOrEqual(t, b.log.count("discard-fetched "+string(testUUID)), 1)
}
