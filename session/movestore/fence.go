package movestore

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
)

// FenceInput describes the commit point of one move.
type FenceInput struct {
	MoveID       movespec.MoveID
	SessionUUID  movespec.SessionUUID
	NewEpoch     movespec.Epoch
	TargetHostID movespec.HostID
	At           time.Time
}

// CommitFence is the single commit point: in one transaction it writes the new
// ownership (owner, epoch, state), the tombstone, the retention hold, the move
// phase FENCED and the hub archive timestamp (through Ports.ArchiveSessionTx). Any
// failure rolls all of it back. It refuses a non-greater epoch and a move that is
// not in IMPORTED.
func (m *Moves) CommitFence(ctx context.Context, in FenceInput) (movespec.OwnershipRecord, error) {
	if m.ports.ArchiveSessionTx == nil {
		return movespec.OwnershipRecord{}, fmt.Errorf("movestore: Ports.ArchiveSessionTx is not wired")
	}
	var out movespec.OwnershipRecord
	err := m.withTx(ctx, func(tx *ent.Tx) error {
		cur, err := tx.SessionOwnership.Get(ctx, string(in.SessionUUID))
		if err != nil {
			return notFound(err, "ownership "+string(in.SessionUUID))
		}
		if uint64(in.NewEpoch) <= cur.Epoch {
			return fmt.Errorf("%w: have %d, fence at %d", movespec.ErrEpochNotMonotone, cur.Epoch, in.NewEpoch)
		}
		next, err := movespec.Apply(movespec.PhaseImported, movespec.EventFenceCommitted)
		if err != nil {
			return fmt.Errorf("fence transition: %w", err)
		}
		if err := tx.SessionOwnership.UpdateOneID(string(in.SessionUUID)).
			SetOwnerHostID(string(in.TargetHostID)).
			SetEpoch(uint64(in.NewEpoch)).
			SetState(string(movespec.OwnershipFencedAwaitingActivation)).
			SetMovedToHostID(string(in.TargetHostID)).
			SetTombstoneAt(in.At).
			SetRetentionHold(movespec.RetentionHoldMovedTombstone).
			SetUpdatedAt(in.At).
			Exec(ctx); err != nil {
			return fmt.Errorf("write ownership: %w", err)
		}
		if err := m.fp.Hit(FPFenceAfterOwnership); err != nil {
			return err
		}
		if _, err := advanceTx(ctx, tx, in.MoveID, string(movespec.PhaseImported), string(next)); err != nil {
			return err
		}
		if err := tx.SessionMove.UpdateOneID(string(in.MoveID)).SetEpoch(uint64(in.NewEpoch)).Exec(ctx); err != nil {
			return fmt.Errorf("write move epoch: %w", err)
		}
		if err := m.fp.Hit(FPFenceAfterPhase); err != nil {
			return err
		}
		if err := m.fp.Hit(FPFenceBeforeArchive); err != nil {
			return err
		}
		if err := m.ports.ArchiveSessionTx(ctx, tx, string(in.SessionUUID), in.At); err != nil {
			return fmt.Errorf("archive session: %w", err)
		}
		row, err := tx.SessionOwnership.Get(ctx, string(in.SessionUUID))
		if err != nil {
			return notFound(err, "ownership "+string(in.SessionUUID))
		}
		out = ownershipToRecord(row)
		return nil
	})
	if err != nil {
		return movespec.OwnershipRecord{}, err
	}
	return out, nil
}
