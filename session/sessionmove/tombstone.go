package sessionmove

import (
	"context"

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
	// which stays archived. The old copy is kept until Finalize and restored by Rollback; a
	// failure inside Revive leaves the old copy as it was.
	Revive(ctx context.Context, fetch FetchRequest, in ImportedSession) (movespec.TranscriptMode, error)
	// Rollback restores the copy Revive replaced. It reports false when no revival is pending for
	// the session, and is idempotent.
	Rollback(ctx context.Context, uuid movespec.SessionUUID) (restored bool, err error)
	// Finalize drops what Revive kept aside once the revived session is running.
	Finalize(ctx context.Context, uuid movespec.SessionUUID) error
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

// discardImported removes what an import created. A revived tombstone is rolled back to the old
// copy and its ownership row restored to the tombstone; anything else is deleted.
func (s *Service) discardImported(ctx context.Context, uuid movespec.SessionUUID) (revived bool, err error) {
	if s.Tomb != nil {
		restored, err := s.Tomb.Rollback(ctx, uuid)
		if err != nil || restored {
			return restored, err
		}
	}
	return false, s.Session.DeleteImported(ctx, uuid)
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
