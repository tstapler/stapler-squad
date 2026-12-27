package server

import (
	"context"
	"errors"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/instance"
)

// moveBootStore is the slice of the move store the boot reconciliation reads.
type moveBootStore interface {
	GetOwnership(ctx context.Context, sessionUUID string) (movespec.OwnershipRecord, error)
}

// applyMoveStateAtBoot closes the crash window between the CommitFence transaction and
// the live archive: for every loaded instance whose persisted ownership is
// fenced_awaiting_activation or moved, it archives the instance in memory so the
// noarchivedrevival guards hold before any automation registers or the boot start loop
// runs. It starts nothing and returns how many instances it archived. Re-entering the
// MoveHold for a non-terminal pre-FENCED move is a later story (plan 8.12d).
func applyMoveStateAtBoot(ctx context.Context, store moveBootStore, instances []*instance.Instance) int {
	archived := 0
	for _, inst := range instances {
		snap := inst.Snapshot()
		if snap.ArchivedAt != nil {
			continue
		}
		own, err := store.GetOwnership(ctx, snap.UUID)
		if err != nil {
			if !errors.Is(err, domain.ErrNotFound) {
				log.Warn("move boot: read ownership failed", "uuid", snap.UUID, "err", err)
			}
			continue
		}
		if own.State != movespec.OwnershipFencedAwaitingActivation && own.State != movespec.OwnershipMoved {
			continue
		}
		at := time.Now().UTC()
		if own.TombstoneAt != nil {
			at = *own.TombstoneAt
		}
		if inst.SetArchivedAtIfNilAndStop(at) {
			archived++
			log.Info("move boot: archived fenced instance", "uuid", snap.UUID, "ownership", string(own.State))
		}
	}
	return archived
}
