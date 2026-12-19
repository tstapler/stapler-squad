package sessionmove

import (
	"context"
	"errors"
	"fmt"
	"sort"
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
	// FindingTargetExpired reports a target-side record the reconciler aborted because its lease lapsed without progress.
	FindingTargetExpired = "target_move_expired"
	// FindingAbortNoticed reports an abort notice that reached the target on a retry.
	FindingAbortNoticed = "abort_notice_delivered"
	// FindingAbortAbandoned reports an abort notice the reconciler gave up on (refused outright or out of attempts).
	FindingAbortAbandoned = "abort_notice_abandoned"
	// FindingImportedStalled reports an imported target record past its lease, once per process. It is
	// never expired automatically; see docs/how-to/move-a-session-between-instances.md.
	FindingImportedStalled = "target_import_stalled"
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
	openImports := map[movespec.MoveID]bool{}
	defer func() { r.Svc.notices.pruneStalled(openImports) }()
	var out []Finding
	now := r.Svc.now()
	for _, m := range moves {
		busy[m.SessionUUID] = true
		if m.Role == movespec.RoleTarget && leaseExpirable(m.TargetPhase()) {
			out = append(out, r.checkLease(ctx, m, now)...)
			continue
		}
		if m.Role == movespec.RoleTarget {
			openImports[m.ID] = true
			out = append(out, r.checkImportedStall(m, now)...)
			continue
		}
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
	out = append(out, r.retryRefCleanup(ctx)...)
	return append(out, r.retryAbortNotices(ctx)...), nil
}

// checkLease expires a target record whose lease lapsed without progress, or gives a record
// that predates leases its first lease. A source that died mid-move leaves such a record, and
// it would otherwise refuse every later move of the session.
func (r Reconciler) checkLease(ctx context.Context, m movespec.MoveRecord, now time.Time) []Finding {
	if m.DeadlineAt == nil {
		r.Svc.renewLease(ctx, m.ID)
		return nil
	}
	if !now.After(*m.DeadlineAt) {
		return nil
	}
	expired, err := r.Svc.expireTargetMove(ctx, m)
	switch {
	case err != nil:
		return []Finding{{Kind: FindingFault, Session: m.SessionUUID, MoveID: m.ID, Detail: "expire target move: " + err.Error()}}
	case expired:
		return []Finding{{Kind: FindingTargetExpired, Session: m.SessionUUID, MoveID: m.ID, Detail: m.Phase}}
	}
	return nil
}

// checkImportedStall reports, once, an imported target record whose lease lapsed. Imported and
// later records are never expired automatically: the source imports before it fences, and a
// fenced source may be waiting to activate this copy, so only the source's rollback or an
// operator (cancel-session-move) may end it.
func (r Reconciler) checkImportedStall(m movespec.MoveRecord, now time.Time) []Finding {
	if m.TargetPhase() != movespec.TargetImported || m.DeadlineAt == nil || !now.After(*m.DeadlineAt) || !r.Svc.notices.firstStall(m.ID) {
		return nil
	}
	return []Finding{{Kind: FindingImportedStalled, Session: m.SessionUUID, MoveID: m.ID, Detail: "run cancel-session-move on this host if the source is gone"}}
}

// retryAbortNotices re-sends the abort notice of every recently aborted source move whose notice
// never reached the target, for example because the tunnel died with the move. It goes newest
// first, backs off per move, sends at most maxNoticesPerPass per pass (which also bounds the
// burst on the first pass after an upgrade, when old aborted moves have no ledger step), skips a
// peer after its first failure in a pass, and gives up on a move after maxNoticeAttempts.
func (r Reconciler) retryAbortNotices(ctx context.Context) []Finding {
	if r.Svc.Peers == nil {
		return nil
	}
	now := r.Svc.now()
	ended, err := r.Svc.Store.ListTerminalMoves(ctx, movespec.RoleSource, now.Add(-RefCleanupWindow))
	if err != nil {
		return []Finding{{Kind: FindingFault, Detail: "list ended moves: " + err.Error()}}
	}
	sort.Slice(ended, func(i, j int) bool { return ended[i].UpdatedAt.After(ended[j].UpdatedAt) })
	var out []Finding
	unreachable := map[movespec.HostID]bool{}
	budget := maxNoticesPerPass
	for _, m := range ended {
		if ctx.Err() != nil || budget == 0 {
			break
		}
		if m.SourcePhase() != movespec.PhaseAborted || unreachable[m.PeerHostID] || !r.Svc.notices.due(m.ID, now) {
			continue
		}
		if settled, err := r.noticeSettled(ctx, m.ID); err != nil {
			out = append(out, Finding{Kind: FindingFault, Session: m.SessionUUID, MoveID: m.ID, Detail: "read abort notice: " + err.Error()})
			continue
		} else if settled {
			continue
		}
		budget--
		out = append(out, r.sendNotice(ctx, m, now, unreachable)...)
	}
	return out
}

func (r Reconciler) noticeSettled(ctx context.Context, id movespec.MoveID) (bool, error) {
	for _, step := range []string{stepAbortNotified, stepAbortAbandoned} {
		if _, done, err := r.Svc.Store.GetStep(ctx, id, step); err != nil || done {
			return done, err
		}
	}
	return false, nil
}

func (r Reconciler) sendNotice(ctx context.Context, m movespec.MoveRecord, now time.Time, unreachable map[movespec.HostID]bool) []Finding {
	f := Finding{Session: m.SessionUUID, MoveID: m.ID}
	switch r.Svc.noticeAbort(ctx, m) {
	case noticeDelivered:
		r.Svc.notices.forget(m.ID)
		f.Kind = FindingAbortNoticed
	case noticeAbandoned:
		r.Svc.notices.forget(m.ID)
		f.Kind, f.Detail = FindingAbortAbandoned, "the target refused the notice"
	default:
		unreachable[m.PeerHostID] = true
		if r.Svc.notices.failed(m.ID, now) < maxNoticeAttempts {
			return nil
		}
		r.Svc.recordNoticeOutcome(ctx, m.ID, noticeAbandoned)
		r.Svc.notices.forget(m.ID)
		f.Kind, f.Detail = FindingAbortAbandoned, "no answer after repeated attempts; the target's lease expires a pre-import record, and the next Prepare supersedes an imported one"
	}
	return []Finding{f}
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
	kept, err := r.Svc.discardImported(ctx, uuid, "")
	if err != nil {
		return []Finding{{Kind: FindingFault, Session: uuid, Detail: "sweep: " + err.Error()}}
	}
	if kept {
		if err := r.Svc.restoreTombstoneOwnership(ctx, uuid); err != nil {
			return []Finding{{Kind: FindingFault, Session: uuid, Detail: "sweep: restore tombstone ownership: " + err.Error()}}
		}
	}
	return []Finding{{Kind: FindingOrphanSwept, Session: uuid}}
}
