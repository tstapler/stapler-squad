package sessionretention

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/instance"
)

const heldUUID = "7f3c2a10-1111-4222-8333-944455556666"

type fakeMoveHold struct {
	held map[string]string
	err  error
	seen []string
}

func (f *fakeMoveHold) MoveHold(_ context.Context, uuid string) (string, bool, error) {
	f.seen = append(f.seen, uuid)
	if f.err != nil {
		return "", false, f.err
	}
	reason, ok := f.held[uuid]
	return reason, ok, nil
}

func archivedWithUUID(uuid string) func(*instance.Instance) {
	return func(inst *instance.Instance) { inst.UUID = uuid }
}

func TestSessionRetentionSweeper_should_KeepMovedTombstone_When_MoveHoldReportsIt(t *testing.T) {
	t.Parallel()
	fix := newFixture(t)
	addArchivedInstance(t, fix, "moved-away", time.Now().AddDate(0, 0, -400), archivedWithUUID(heldUUID))
	hold := &fakeMoveHold{held: map[string]string{heldUUID: "moved_tombstone"}}
	sweeper := NewSessionRetentionSweeper(fix.storage, config.DefaultConfig(), fix.svc)
	sweeper.SetMoveHold(NewMoveHoldAdapter(hold))

	sweeper.sweep(context.Background())

	assert.True(t, hasStoredTitle(t, fix, "moved-away"), "a tombstone for a moved session is never swept")
	assert.Contains(t, hold.seen, heldUUID)
}

func TestSessionRetentionSweeper_should_DeleteExpiredSession_When_MoveHoldReportsNone(t *testing.T) {
	t.Parallel()
	fix := newFixture(t)
	addArchivedInstance(t, fix, "plain-expired", time.Now().AddDate(0, 0, -400), archivedWithUUID(heldUUID))
	sweeper := NewSessionRetentionSweeper(fix.storage, config.DefaultConfig(), fix.svc)
	sweeper.SetMoveHold(NewMoveHoldAdapter(&fakeMoveHold{}))

	sweeper.sweep(context.Background())

	assert.False(t, hasStoredTitle(t, fix, "plain-expired"))
}

func TestSessionRetentionSweeper_should_FailClosed_When_MoveHoldLookupErrors(t *testing.T) {
	t.Parallel()
	fix := newFixture(t)
	addArchivedInstance(t, fix, "unknown-hold", time.Now().AddDate(0, 0, -400), archivedWithUUID(heldUUID))
	sweeper := NewSessionRetentionSweeper(fix.storage, config.DefaultConfig(), fix.svc)
	sweeper.SetMoveHold(NewMoveHoldAdapter(&fakeMoveHold{err: errors.New("db down")}))

	sweeper.sweep(context.Background())

	assert.True(t, hasStoredTitle(t, fix, "unknown-hold"), "an unreadable hold must withhold the delete")
}

func TestNewMoveHoldAdapter_should_ReturnReason_When_Held(t *testing.T) {
	t.Parallel()
	adapter := NewMoveHoldAdapter(&fakeMoveHold{held: map[string]string{heldUUID: "moved_tombstone"}})

	reason, held := adapter.Held(heldUUID)

	require.True(t, held)
	assert.Equal(t, "moved_tombstone", reason)
}
