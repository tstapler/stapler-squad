package sessionmove

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// Finding kinds reported by Reconciler.Run.
const (
	FindingSelfFenced  = "self_fenced"
	FindingOrphanSwept = "orphan_import_swept"
	FindingMoveOverdue = "move_overdue"
	FindingFault       = "reconcile_fault"
	FindingRefCleaned  = "move_ref_cleaned"
)

// RefCleanupWindow bounds how long after a move ends the reconciler keeps retrying its ref delete.
const RefCleanupWindow = 7 * 24 * time.Hour

// Finding is one thing the reconciler did or saw. It carries ids only, never content.
type Finding struct {
	Kind    string
	Session movespec.SessionUUID
	MoveID  movespec.MoveID
	Detail  string
}

// Inventory lists what runs on this host. Live is every session with a running or unarchived
// local copy; ImportPending is every archived, unstarted session a move imported.
type Inventory interface {
	Live(ctx context.Context) ([]movespec.SessionUUID, error)
	ImportPending(ctx context.Context) ([]movespec.SessionUUID, error)
}

// Reconciler is the orphan sweeper, the self-fence and the detective control in one pass. It
// never touches a session that has a non-terminal move: the move engine owns that session.
type Reconciler struct {
	Svc *Service
	Inv Inventory
}

// Run is safe to repeat. It returns what it fenced, swept or flagged; a per-session failure is
// reported as a finding and does not stop the pass.
func (r Reconciler) Run(ctx context.Context) ([]Finding, error) {
	if !r.Svc.Enabled() {
		return nil, nil
	}
	moves, err := r.Svc.Store.ListNonTerminalMoves(ctx)
	if err != nil {
		return nil, fmt.Errorf("list moves: %w", err)
	}
	busy := make(map[movespec.SessionUUID]bool, len(moves))
	var out []Finding
	now := r.Svc.now()
	for _, m := range moves {
		busy[m.SessionUUID] = true
		if m.DeadlineAt != nil && now.After(*m.DeadlineAt) {
			out = append(out, Finding{Kind: FindingMoveOverdue, Session: m.SessionUUID, MoveID: m.ID, Detail: m.Phase})
		}
	}
	live, err := r.Inv.Live(ctx)
	if err != nil {
		return out, fmt.Errorf("list live sessions: %w", err)
	}
	for _, uuid := range live {
		if busy[uuid] {
			continue
		}
		out = append(out, r.selfFence(ctx, uuid)...)
	}
	pending, err := r.Inv.ImportPending(ctx)
	if err != nil {
		return out, fmt.Errorf("list imported sessions: %w", err)
	}
	for _, uuid := range pending {
		if busy[uuid] {
			continue
		}
		out = append(out, r.sweep(ctx, uuid)...)
	}
	return append(out, r.retryRefCleanup(ctx)...), nil
}

// retryRefCleanup deletes the remote ref of every recently ended source move whose cleanup did
// not complete, whatever phase the move ended in (finalized, aborted, rolled back, taken over).
func (r Reconciler) retryRefCleanup(ctx context.Context) []Finding {
	ended, err := r.Svc.Store.ListTerminalMoves(ctx, movespec.RoleSource, r.Svc.now().Add(-RefCleanupWindow))
	if err != nil {
		return []Finding{{Kind: FindingFault, Detail: "list ended moves: " + err.Error()}}
	}
	var out []Finding
	for _, m := range ended {
		if _, done, err := r.Svc.Store.GetStep(ctx, m.ID, stepRefCleaned); err != nil {
			out = append(out, Finding{Kind: FindingFault, Session: m.SessionUUID, MoveID: m.ID, Detail: "read ref cleanup: " + err.Error()})
			continue
		} else if done {
			continue
		}
		if err := r.Svc.cleanupRef(ctx, m.ID); err != nil {
			out = append(out, Finding{Kind: FindingFault, Session: m.SessionUUID, MoveID: m.ID, Detail: "ref cleanup: " + err.Error()})
			continue
		}
		out = append(out, Finding{Kind: FindingRefCleaned, Session: m.SessionUUID, MoveID: m.ID, Detail: m.Phase})
	}
	return out
}

// selfFence archives a live session whose durable ownership says another host runs it. A
// session with no ownership row was never moved and is left alone.
func (r Reconciler) selfFence(ctx context.Context, uuid movespec.SessionUUID) []Finding {
	own, err := r.Svc.Store.GetOwnership(ctx, string(uuid))
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return []Finding{{Kind: FindingFault, Session: uuid, Detail: "read ownership: " + err.Error()}}
	}
	if own.State == movespec.OwnershipOwned && own.OwnerHostID == r.Svc.Self {
		return nil
	}
	if err := r.Svc.Session.FenceLocal(ctx, uuid, r.Svc.now()); err != nil {
		return []Finding{{Kind: FindingFault, Session: uuid, Detail: "fence: " + err.Error()}}
	}
	return []Finding{{Kind: FindingSelfFenced, Session: uuid, Detail: string(own.State)}}
}

// sweep discards an imported session no move is working on: a fresh import is deleted and its
// ownership row stays (the epoch fence must outlive it); a revived tombstone is rolled back to
// the old copy and its row restored.
func (r Reconciler) sweep(ctx context.Context, uuid movespec.SessionUUID) []Finding {
	revived, err := r.Svc.discardImported(ctx, uuid)
	if err != nil {
		return []Finding{{Kind: FindingFault, Session: uuid, Detail: "sweep: " + err.Error()}}
	}
	if revived {
		if err := r.Svc.restoreTombstoneOwnership(ctx, uuid); err != nil {
			return []Finding{{Kind: FindingFault, Session: uuid, Detail: "sweep: restore tombstone ownership: " + err.Error()}}
		}
	}
	return []Finding{{Kind: FindingOrphanSwept, Session: uuid}}
}
