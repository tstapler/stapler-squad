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

// A save from a build or an instance that holds no pi session (an older build, a record loaded
// without one) must never wipe a stored ID: the full save is set-only for the pi columns.
func TestInstances_should_KeepTheStoredPiSession_When_UpdateCarriesNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	in := newWithPRPorts(c)
	data := sectionData("pi-keep", "a")
	attached := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	data.PiSession = domain.PiSessionData{SessionID: "pi-1", LastAttached: attached}
	require.NoError(t, in.Create(ctx, data))
	require.Equal(t, "pi-1", loadFull(t, in, "pi-keep").PiSession.SessionID)

	data.PiSession = domain.PiSessionData{}
	require.NoError(t, in.Update(ctx, data))

	got := loadFull(t, in, "pi-keep").PiSession
	assert.Equal(t, "pi-1", got.SessionID)
	assert.True(t, attached.Equal(got.LastAttached))
}

func TestInstances_should_ReplaceTheStoredPiSession_When_UpdateCarriesANewOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	in := newWithPRPorts(c)
	data := sectionData("pi-replace", "a")
	data.PiSession = domain.PiSessionData{SessionID: "pi-old"}
	require.NoError(t, in.Create(ctx, data))

	data.PiSession = domain.PiSessionData{SessionID: "pi-new"}
	require.NoError(t, in.Update(ctx, data))

	assert.Equal(t, "pi-new", loadFull(t, in, "pi-replace").PiSession.SessionID)
}

func TestUpdatePiSession_should_NeverClear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	in := newWithPRPorts(c)
	data := sectionData("pi-narrow-keep", "a")
	data.PiSession = domain.PiSessionData{SessionID: "pi-1"}
	require.NoError(t, in.Create(ctx, data))

	require.NoError(t, in.UpdatePiSession(ctx, "u-pi-narrow-keep", domain.PiSessionData{}))

	assert.Equal(t, "pi-1", loadFull(t, in, "pi-narrow-keep").PiSession.SessionID)
}

func TestUpdatePiSession_should_UpdateOnlyAnExistingRowKeyedByUUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	in := newWithPRPorts(c)
	require.NoError(t, in.Create(ctx, sectionData("pi-narrow", "a")))
	require.NoError(t, in.Create(ctx, sectionData("pi-other", "b")))
	attached := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)

	require.NoError(t, in.UpdatePiSession(ctx, "u-pi-narrow", domain.PiSessionData{SessionID: "pi-9", LastAttached: attached}))

	got := loadFull(t, in, "pi-narrow")
	assert.Equal(t, "pi-9", got.PiSession.SessionID)
	assert.True(t, attached.Equal(got.PiSession.LastAttached))
	assert.Empty(t, loadFull(t, in, "pi-other").PiSession.SessionID, "another session is untouched")
	assert.Equal(t, "pi-narrow", got.Title, "the rest of the row is untouched")
}

// A save that races a delete or a rename must neither re-create nor duplicate the row.
func TestUpdatePiSession_should_CreateNothing_When_NoRowHasThatUUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entdbtest.NewClient(t)
	in := newWithPRPorts(c)
	require.NoError(t, in.Create(ctx, sectionData("pi-gone", "a")))
	require.NoError(t, in.Delete(ctx, "pi-gone"))

	require.NoError(t, in.UpdatePiSession(ctx, "u-pi-gone", domain.PiSessionData{SessionID: "pi-9"}))

	assert.Zero(t, c.Session.Query().CountX(ctx))
}
