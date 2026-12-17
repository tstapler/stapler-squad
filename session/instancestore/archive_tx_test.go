package instancestore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
)

func TestArchiveSessionTx_should_SetArchivedAt_When_SessionExists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	seedBare(t, c, "movable")
	at := time.Date(2026, 12, 10, 10, 1, 0, 0, time.UTC)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)

	require.NoError(t, ArchiveSessionTx(ctx, tx, "u-movable", at))
	require.NoError(t, tx.Commit())

	got := row(t, c, "movable")
	require.NotNil(t, got.ArchivedAt)
	assert.True(t, got.ArchivedAt.Equal(at))
}

func TestArchiveSessionTx_should_ReturnNotFound_When_SessionMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })

	err = ArchiveSessionTx(ctx, tx, "u-absent", time.Now())

	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestArchiveSessionTx_should_KeepEarlierArchivedAt_When_AlreadyArchived(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	seedBare(t, c, "movable")
	first := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	_, err := c.Session.UpdateOneID(row(t, c, "movable").ID).SetArchivedAt(first).Save(ctx)
	require.NoError(t, err)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)

	require.NoError(t, ArchiveSessionTx(ctx, tx, "u-movable", first.Add(time.Hour)))
	require.NoError(t, tx.Commit())

	assert.True(t, row(t, c, "movable").ArchivedAt.Equal(first), "the first archive time is the record")
}
