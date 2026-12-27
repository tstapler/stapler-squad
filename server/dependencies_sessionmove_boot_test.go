package server

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

type fakeMoveBootStore struct {
	own map[string]movespec.OwnershipRecord
	err error
}

func (f fakeMoveBootStore) GetOwnership(_ context.Context, uuid string) (movespec.OwnershipRecord, error) {
	if f.err != nil {
		return movespec.OwnershipRecord{}, f.err
	}
	r, ok := f.own[uuid]
	if !ok {
		return movespec.OwnershipRecord{}, domain.ErrNotFound
	}
	return r, nil
}

func bootInst(uuid string) *instance.Instance {
	return instance.NewWithData(fields.Data{UUID: uuid, Title: "t-" + uuid, Path: "/tmp/x", Program: "claude", Status: domain.Paused})
}

var tombstoneAt = time.Date(2026, 12, 10, 10, 1, 0, 0, time.UTC)

// TestApplyMoveStateAtBoot_should_ArchiveFencedInstance_When_SnapshotStale covers the
// crash between the CommitFence transaction and the live archive: the persisted
// ownership says fenced, the loaded instance still reads as not archived.
func TestApplyMoveStateAtBoot_should_ArchiveFencedInstance_When_SnapshotStale(t *testing.T) {
	t.Parallel()
	fenced, moved, owned, unknown := bootInst("u-fenced"), bootInst("u-moved"), bootInst("u-owned"), bootInst("u-unknown")
	store := fakeMoveBootStore{own: map[string]movespec.OwnershipRecord{
		"u-fenced": {State: movespec.OwnershipFencedAwaitingActivation, TombstoneAt: &tombstoneAt},
		"u-moved":  {State: movespec.OwnershipMoved, TombstoneAt: &tombstoneAt},
		"u-owned":  {State: movespec.OwnershipOwned},
	}}

	n := applyMoveStateAtBoot(context.Background(), store, []*instance.Instance{fenced, moved, owned, unknown})

	assert.Equal(t, 2, n)
	assert.NotNil(t, fenced.Snapshot().ArchivedAt)
	assert.NotNil(t, moved.Snapshot().ArchivedAt)
	assert.Nil(t, owned.Snapshot().ArchivedAt, "an owned session stays live")
	assert.Nil(t, unknown.Snapshot().ArchivedAt, "a session with no ownership row is untouched")
}

func TestApplyMoveStateAtBoot_should_UseTombstoneTime_When_Archiving(t *testing.T) {
	t.Parallel()
	inst := bootInst("u-fenced")
	store := fakeMoveBootStore{own: map[string]movespec.OwnershipRecord{
		"u-fenced": {State: movespec.OwnershipFencedAwaitingActivation, TombstoneAt: &tombstoneAt},
	}}

	applyMoveStateAtBoot(context.Background(), store, []*instance.Instance{inst})

	require.NotNil(t, inst.Snapshot().ArchivedAt)
	assert.True(t, inst.Snapshot().ArchivedAt.Equal(tombstoneAt))
}

func TestApplyMoveStateAtBoot_should_KeepGoing_When_StoreErrorsForOneInstance(t *testing.T) {
	t.Parallel()
	inst := bootInst("u-fenced")

	n := applyMoveStateAtBoot(context.Background(), fakeMoveBootStore{err: errors.New("db down")}, []*instance.Instance{inst})

	assert.Zero(t, n)
	assert.Nil(t, inst.Snapshot().ArchivedAt)
}

func TestApplyMoveStateAtBoot_should_NotArchiveAgain_When_AlreadyArchived(t *testing.T) {
	t.Parallel()
	inst := bootInst("u-moved")
	earlier := tombstoneAt.Add(-time.Hour)
	inst.SetArchivedAt(&earlier)
	store := fakeMoveBootStore{own: map[string]movespec.OwnershipRecord{
		"u-moved": {State: movespec.OwnershipMoved, TombstoneAt: &tombstoneAt},
	}}

	n := applyMoveStateAtBoot(context.Background(), store, []*instance.Instance{inst})

	assert.Zero(t, n)
	assert.True(t, inst.Snapshot().ArchivedAt.Equal(earlier))
}

// D23: the apply runs inside wireLoadedInstances before any poller receives the instance
// list, and that function is called before startInstanceBootInit's start loop.
func TestWireLoadedInstances_should_ApplyMoveStateBeforeRegisteringPollers(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("dependencies_instances.go")
	require.NoError(t, err)
	src := string(raw)
	apply := strings.Index(src, "applyMoveStateAtBoot(")
	pollers := strings.Index(src, "ReviewQueuePoller.Instances")
	require.GreaterOrEqual(t, apply, 0, "wireLoadedInstances must call applyMoveStateAtBoot")
	require.GreaterOrEqual(t, pollers, 0)
	assert.Less(t, apply, pollers)
}
