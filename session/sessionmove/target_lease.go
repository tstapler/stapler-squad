package sessionmove

import (
	"context"
	"net/http"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// leaseExpirable reports whether a target record in phase p may be abandoned when its lease
// lapses. An imported record is left to the source's rollback or the operator: the source may
// already have fenced and be waiting to activate it.
func leaseExpirable(p movespec.TargetPhase) bool {
	switch p {
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived:
		return true
	case movespec.TargetImported, movespec.TargetActivating, movespec.TargetActive, movespec.TargetAborted:
		return false
	}
	return false
}

// blockingMove returns the non-terminal move that holds uuid on this host.
func (s *Service) blockingMove(ctx context.Context, uuid movespec.SessionUUID) (movespec.MoveRecord, bool, error) {
	moves, err := s.Store.ListNonTerminalMoves(ctx)
	if err != nil {
		return movespec.MoveRecord{}, false, err
	}
	for _, m := range moves {
		if m.SessionUUID == uuid {
			return m, true, nil
		}
	}
	return movespec.MoveRecord{}, false, nil
}

// supersedeBlocker clears the stale target record that blocks req, or says why it cannot. The
// caller is the authenticated sender of a signed body, so a claim is honored only when it comes
// from the host that owns the blocking record and names that record's id and epoch exactly: a
// stale-epoch, wrong-id or foreign claim never aborts a move.
func (s *Service) supersedeBlocker(ctx context.Context, from movespec.HostID, req PrepareRequest) error {
	stale, found, err := s.blockingMove(ctx, req.SessionUUID)
	if err != nil {
		return err
	}
	if !found {
		return nil // it ended on its own; the caller creates the record again
	}
	if !claimsSupersede(stale, from, req) {
		return s.inProgressError(stale, from)
	}
	if _, err := s.Abort(ctx, from, AbortRequest{MoveID: stale.ID}); err != nil {
		return err
	}
	s.warn(stale.ID, "superseded", "abandoned by the source's next move "+string(req.MoveID))
	return nil
}

func claimsSupersede(stale movespec.MoveRecord, from movespec.HostID, req PrepareRequest) bool {
	// A claim only comes from a source holding that move ABORTED, which it never reaches once it
	// fenced, so an IMPORTED record may be superseded; ACTIVATING and ACTIVE never.
	if stale.Role != movespec.RoleTarget || stale.PeerHostID != from || stale.ID == req.MoveID ||
		!leaseExpirable(stale.TargetPhase()) && stale.TargetPhase() != movespec.TargetImported || req.EpochNext < stale.Epoch {
		return false
	}
	for _, c := range req.Supersedes {
		if c.MoveID == stale.ID && c.Epoch == stale.Epoch {
			return true
		}
	}
	return false
}

// inProgressError names the blocking move and its lease expiry, but only to the host that owns it.
func (s *Service) inProgressError(stale movespec.MoveRecord, from movespec.HostID) error {
	if stale.Role != movespec.RoleTarget || stale.PeerHostID != from {
		return newErr(http.StatusConflict, CodeWrongPhase, "another move of this session is in progress")
	}
	expiry := "no lease recorded yet; the reconciler assigns one on its next pass"
	if stale.DeadlineAt != nil {
		expiry = "lease expires " + stale.DeadlineAt.UTC().Format(time.RFC3339)
	}
	return newErr(http.StatusConflict, CodeWrongPhase,
		"another move of this session is in progress: move %s is %s on this host (%s); retry after it expires or cancel it with cancel-session-move",
		stale.ID, stale.Phase, expiry)
}

// expireTargetMove aborts and cleans a target record whose lease lapsed without progress. It
// re-reads the record, then aborts only if the deadline still reads as lapsed in the same
// compare-and-set, so a renewal landing at any point in between wins.
func (s *Service) expireTargetMove(ctx context.Context, listed movespec.MoveRecord) (bool, error) {
	rec, err := s.Store.GetMove(ctx, listed.ID)
	if err != nil {
		return false, err
	}
	now := s.now()
	if rec.Terminal || !leaseExpirable(rec.TargetPhase()) || rec.DeadlineAt == nil || !now.After(*rec.DeadlineAt) {
		return false, nil
	}
	if s.beforeExpireAbort != nil {
		s.beforeExpireAbort()
	}
	if _, err := s.abortTarget(ctx, rec.PeerHostID, rec.ID, &now); err != nil {
		if isCode(err, CodeWrongPhase) {
			return false, nil // the record moved or was renewed under us
		}
		return false, err
	}
	return true, nil
}
