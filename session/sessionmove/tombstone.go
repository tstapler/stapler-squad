package sessionmove

import (
	"context"
	"errors"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// CheckSessionAbsent names the preflight check that fails while the target already holds a copy of
// the session; CheckTombstoneRevival is the informational pass reported when that copy is the
// archived tombstone of an earlier move from the sender, which the import then revives.
const (
	CheckSessionAbsent    = "session_absent"
	CheckTombstoneRevival = "tombstone_revival"
)

// TombstonePort revives the archived copy a host kept when an earlier move of the same session
// fenced it (ADR-003, plan Story 8.13), so a return move needs no hand deletion. It is optional:
// a nil Service.Tomb keeps the refusal. The Service decides whether a copy is a revivable
// tombstone from the durable ownership row; the port only touches the copy.
type TombstonePort interface {
	// HoldsTombstone reports whether an archived copy of the session is held on this host.
	HoldsTombstone(ctx context.Context, uuid movespec.SessionUUID) bool
	// PreflightRevival returns the checks for replacing the held copy with the request's session.
	PreflightRevival(ctx context.Context, req PrepareRequest) []Check
	// Revive replaces the held copy in place: it fast-forwards its worktree to fetch.Tip, replaces
	// the transcript when the old one is a prefix of the incoming one, and updates the record,
	// which stays archived. The old copy is kept until Finalize and restored by Rollback. A
	// failed Revive restores the old copy itself; if that restore also fails the error says so and
	// the revival stays pending for Rollback. It refuses while another move's revival is pending.
	Revive(ctx context.Context, fetch FetchRequest, in ImportedSession) (movespec.TranscriptMode, error)
	// Rollback restores the copy Revive replaced. It reports false when no revival is pending for
	// the session, and is idempotent. A non-empty moveID restricts it to that move's revival: a
	// leftover from another move is not this move's to undo. An empty moveID undoes whichever
	// revival is pending (the reconciler has no move id).
	Rollback(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) (restored bool, err error)
	// Finalize drops what Revive kept aside once the revived session is running. moveID selects
	// the revival as in Rollback.
	Finalize(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) error
	// Pending lists the revivals that have replaced a copy and not yet been rolled back or finalized.
	// A damaged entry is skipped and reported in the error beside the entries that could be read.
	Pending(ctx context.Context) ([]PendingRevival, error)
}

// PendingRevival names a revival the port still holds the old copy for.
type PendingRevival struct {
	SessionUUID movespec.SessionUUID
	MoveID      movespec.MoveID
}

// tombstoneLeftBy reports whether this host's ownership row for the session says an earlier move
// to sender fenced it here. Only that is a revivable tombstone: a copy archived by the user, or
// fenced by a move to some other host, has no such row and stays a refusal.
func (s *Service) tombstoneLeftBy(ctx context.Context, uuid movespec.SessionUUID, sender movespec.HostID) (movespec.OwnershipRecord, bool) {
	if s.Tomb == nil {
		return movespec.OwnershipRecord{}, false
	}
	own, err := s.Store.GetOwnership(ctx, string(uuid))
	if err != nil {
		return movespec.OwnershipRecord{}, false
	}
	fenced := own.State == movespec.OwnershipMoved || own.State == movespec.OwnershipFencedAwaitingActivation
	return own, fenced && own.MovedToHostID == sender && own.OwnerHostID == sender
}

// withTombstoneChecks turns the session_absent failure into a pass when the held copy is the
// sender's tombstone, and adds the revival checks.
func (s *Service) withTombstoneChecks(ctx context.Context, from movespec.HostID, req PrepareRequest, checks []Check) []Check {
	if _, ok := s.tombstoneLeftBy(ctx, req.SessionUUID, from); !ok || !s.Tomb.HoldsTombstone(ctx, req.SessionUUID) {
		return checks
	}
	out := make([]Check, 0, len(checks)+2)
	for _, c := range checks {
		if c.ID == CheckSessionAbsent && c.Status == CheckFail {
			c.Status, c.FixHint = CheckPass, ""
		}
		out = append(out, c)
	}
	out = append(out, Check{ID: CheckTombstoneRevival, Status: CheckPass, FixHint: "the archived copy left by the earlier move is updated in place"})
	return append(out, s.Tomb.PreflightRevival(ctx, req)...)
}

// copyPreexisted reports whether the held archived copy was here before this move: its ownership
// row still carries the moved-tombstone hold (the fence wrote it, a fresh import never does) and
// the copy is archived here. Such a copy is never ours to delete.
func (s *Service) copyPreexisted(ctx context.Context, uuid movespec.SessionUUID) bool {
	own, err := s.Store.GetOwnership(ctx, string(uuid))
	if err != nil || own.RetentionHold != movespec.RetentionHoldMovedTombstone {
		return false
	}
	switch own.State {
	case movespec.OwnershipMoved, movespec.OwnershipFencedAwaitingActivation, movespec.OwnershipImportPending:
		return s.Tomb.HoldsTombstone(ctx, uuid)
	case movespec.OwnershipOwned:
		return false
	}
	return false
}

// discardImported removes what an import created. A pre-existing copy (a revived tombstone, or one
// whose revival was refused) is never deleted: it is rolled back if a revival touched it, and
// kept is true so the caller restores its ownership row. On an error with kept true the copy may
// be half-restored; the caller leaves the row alone so the reconciler retries.
func (s *Service) discardImported(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) (kept bool, err error) {
	if s.Tomb != nil {
		restored, err := s.Tomb.Rollback(ctx, uuid, moveID)
		if err != nil {
			return true, err
		}
		if restored || s.copyPreexisted(ctx, uuid) {
			return true, nil
		}
	}
	err = s.Session.DeleteImported(ctx, uuid)
	s.discardFetched(ctx, uuid, moveID)
	return false, err
}

// discardFetched undoes the code the target fetched for an import that was not kept. A failure is
// logged, not returned: the next attempt of the move heals a leftover, and it must not block the abort.
func (s *Service) discardFetched(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) {
	d, ok := s.Code.(FetchDiscarder)
	if !ok {
		return
	}
	if err := d.DiscardFetched(ctx, uuid, moveID); err != nil {
		s.warn(moveID, "discard_fetched_failed", err.Error())
	}
}

// restoreKeptCopy writes the tombstone back over an import_pending row after discardImported kept
// the copy, and reports a failed rollback instead of dropping it.
func (s *Service) restoreKeptCopy(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID, kept bool, err error) {
	switch {
	case err != nil:
		s.warn(moveID, "revival_rollback_failed", err.Error())
	case kept:
		if rerr := s.restoreTombstoneOwnership(ctx, uuid); rerr != nil {
			s.warn(moveID, "revival_ownership_restore_failed", rerr.Error())
		}
	}
}

func (s *Service) warn(id movespec.MoveID, code, detail string) {
	if s.OnWarning != nil {
		s.OnWarning(MoveWarning{MoveID: id, Code: code, Detail: detail})
	}
}

// restoreTombstoneOwnership writes the tombstone back over an import_pending row: the sender holds
// the session at the epoch the import recorded, and retention keeps the copy.
func (s *Service) restoreTombstoneOwnership(ctx context.Context, uuid movespec.SessionUUID) error {
	own, err := s.Store.GetOwnership(ctx, string(uuid))
	if err != nil {
		return err
	}
	if own.State != movespec.OwnershipImportPending {
		return nil
	}
	own.State, own.MovedToHostID = movespec.OwnershipMoved, own.OwnerHostID
	own.RetentionHold, own.UpdatedAt = movespec.RetentionHoldMovedTombstone, s.now()
	return s.Store.PutOwnership(ctx, own)
}

// recoverRevivals settles every pending revival a crash left behind. A port that skipped a
// damaged entry still returns the rest alongside its error, so one bad marker blocks nothing.
func (s *Service) recoverRevivals(ctx context.Context) error {
	if s.Tomb == nil {
		return nil
	}
	pending, err := s.Tomb.Pending(ctx)
	errs := []error{err}
	for _, p := range pending {
		errs = append(errs, s.settleRevival(ctx, p))
	}
	return errors.Join(errs...)
}

// settleLeftoverRevival settles the revivals a crash left for uuid before another move revives it.
// One that is still in flight stays; the port then refuses the new revival instead of undoing it.
func (s *Service) settleLeftoverRevival(ctx context.Context, uuid movespec.SessionUUID, current movespec.MoveID) error {
	pending, err := s.Tomb.Pending(ctx)
	if err != nil {
		// A damaged marker of some other session must not block this one; the port refuses a
		// damaged marker of this session itself.
		s.warn(current, "revival_pending_unreadable", err.Error())
	}
	var errs []error
	for _, p := range pending {
		if p.SessionUUID == uuid && p.MoveID != current {
			errs = append(errs, s.settleRevival(ctx, p))
		}
	}
	return errors.Join(errs...)
}

// settleRevival decides a pending revival by its move. A move that started the session (ACTIVE, or
// ownership already at or past its epoch because the crash hit between the ownership write and the
// phase advance) drops what the revival kept; one that never reached IMPORTED, was aborted or is
// unknown gives the old copy back; one still in flight is left alone.
func (s *Service) settleRevival(ctx context.Context, p PendingRevival) error {
	rec, err := s.Store.GetMove(ctx, p.MoveID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		// A transient store error must not roll back a revival that may be live.
		return err
	}
	phase := movespec.TargetPhase("")
	if err == nil && rec.Role == movespec.RoleTarget {
		phase = rec.TargetPhase()
	}
	switch phase {
	case movespec.TargetImported, movespec.TargetActivating:
		started, err := s.activationRecorded(ctx, rec)
		if err != nil || !started {
			return err
		}
		return s.Tomb.Finalize(ctx, p.SessionUUID, p.MoveID)
	case movespec.TargetActive:
		return s.Tomb.Finalize(ctx, p.SessionUUID, p.MoveID)
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived, movespec.TargetAborted, "":
		restored, err := s.Tomb.Rollback(ctx, p.SessionUUID, p.MoveID)
		if err != nil || !restored {
			return err
		}
		return s.restoreTombstoneOwnership(ctx, p.SessionUUID)
	}
	return nil
}

// activationRecorded reports whether the ownership row shows the move's session was started: the
// activation writes the row at the move's epoch, an import leaves it one below.
func (s *Service) activationRecorded(ctx context.Context, rec movespec.MoveRecord) (bool, error) {
	own, err := s.Store.GetOwnership(ctx, string(rec.SessionUUID))
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return own.Epoch >= rec.Epoch, nil
}
