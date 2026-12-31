// Package movestore persists the session-move state machine, the per-session
// ownership fence and the step ledger (ADR-003). session.EntRepository embeds
// *Moves so existing callers keep their method set.
package movestore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/sessionmove"
	"github.com/tstapler/stapler-squad/session/ent/sessionownership"
)

// Moves owns the session_move, session_ownership and session_move_step tables.
type Moves struct {
	client *ent.Client
	ports  Ports
	fp     *Failpoints
}

// New returns Moves over client, which must already hold the migrated schema.
// CommitFence needs Ports.ArchiveSessionTx; other callers may pass Ports{}.
func New(client *ent.Client, ports Ports) *Moves {
	return &Moves{client: client, ports: ports}
}

// SetFailpoints arms a failpoint registry; tests only.
func (m *Moves) SetFailpoints(fp *Failpoints) { m.fp = fp }

// CreateMove inserts a move row, refusing when the session already has a
// non-terminal move. The check and the insert share one transaction.
func (m *Moves) CreateMove(ctx context.Context, rec movespec.MoveRecord) error {
	return m.withTx(ctx, func(tx *ent.Tx) error {
		busy, err := tx.SessionMove.Query().
			Where(sessionmove.SessionUUID(string(rec.SessionUUID)), sessionmove.Terminal(false)).
			Exist(ctx)
		if err != nil {
			return fmt.Errorf("check in-progress move: %w", err)
		}
		if busy {
			return fmt.Errorf("%w: %s", movespec.ErrMoveInProgress, rec.SessionUUID)
		}
		create := tx.SessionMove.Create().
			SetID(string(rec.ID)).
			SetSessionUUID(string(rec.SessionUUID)).
			SetRole(string(rec.Role)).
			SetPeerHostID(string(rec.PeerHostID)).
			SetPhase(rec.Phase).
			SetSubState(string(rec.SubState)).
			SetTerminal(movespec.IsTerminalPhase(rec.Role, rec.Phase)).
			SetEpoch(uint64(rec.Epoch)).
			SetBundleSha256(rec.BundleSHA256).
			SetBundleBytes(rec.BundleBytes).
			SetIntentAt(rec.IntentAt).
			SetCreatedAt(rec.IntentAt).
			SetUpdatedAt(rec.IntentAt)
		if rec.DeadlineAt != nil {
			create.SetDeadlineAt(*rec.DeadlineAt)
		}
		if err := create.Exec(ctx); err != nil {
			return fmt.Errorf("insert move %s: %w", rec.ID, err)
		}
		return nil
	})
}

// GetMove returns the move or an error wrapping domain.ErrNotFound.
func (m *Moves) GetMove(ctx context.Context, id movespec.MoveID) (movespec.MoveRecord, error) {
	row, err := m.client.SessionMove.Get(ctx, string(id))
	if err != nil {
		return movespec.MoveRecord{}, notFound(err, "move "+string(id))
	}
	return moveToRecord(row), nil
}

// maxLastErrorBytes bounds the stored failure text; it is for the operator, not a log sink.
const maxLastErrorBytes = 512

// RecordMoveError stores why the move last failed (a stable class, the failing step and bounded
// message text) without touching its phase, so GetSessionMove can say what went wrong.
func (m *Moves) RecordMoveError(ctx context.Context, id movespec.MoveID, class, step, message string) error {
	if len(message) > maxLastErrorBytes {
		message = strings.ToValidUTF8(message[:maxLastErrorBytes], "")
	}
	n, err := m.client.SessionMove.Update().
		Where(sessionmove.ID(string(id))).
		SetLastErrorClass(class).SetLastErrorStep(step).SetLastError(message).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("record move error %s: %w", id, err)
	}
	if n == 0 {
		return notFound(&ent.NotFoundError{}, "move "+string(id))
	}
	return nil
}

// AdvanceMove is a compare-and-set of the phase: it moves id from `from` to `to`
// only if the row is still in `from`, else it returns movespec.ErrStalePhase. It does
// not judge whether the transition is legal; callers derive `to` with movespec.Apply.
func (m *Moves) AdvanceMove(ctx context.Context, id movespec.MoveID, from, to string) (movespec.MoveRecord, error) {
	var out movespec.MoveRecord
	err := m.withTx(ctx, func(tx *ent.Tx) error {
		rec, err := advanceTx(ctx, tx, id, from, to)
		out = rec
		return err
	})
	return out, err
}

// AdvanceMoveIfLapsed is AdvanceMove that also requires the move's deadline to have passed at
// now, so a renewal that lands first wins. It returns movespec.ErrStalePhase when either
// condition no longer holds.
func (m *Moves) AdvanceMoveIfLapsed(ctx context.Context, id movespec.MoveID, from, to string, now time.Time) (movespec.MoveRecord, error) {
	var out movespec.MoveRecord
	err := m.withTx(ctx, func(tx *ent.Tx) error {
		row, err := tx.SessionMove.Get(ctx, string(id))
		if err != nil {
			return notFound(err, "move "+string(id))
		}
		n, err := tx.SessionMove.Update().
			Where(sessionmove.ID(string(id)), sessionmove.Phase(from), sessionmove.DeadlineAtLTE(now.UTC())).
			SetPhase(to).
			SetTerminal(movespec.IsTerminalPhase(movespec.MoveRole(row.Role), to)).
			SetUpdatedAt(time.Now().UTC()).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("advance move %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("%w: %s is %s with an unlapsed deadline or another phase, want %s lapsed", movespec.ErrStalePhase, id, row.Phase, from)
		}
		updated, err := tx.SessionMove.Get(ctx, string(id))
		if err != nil {
			return notFound(err, "move "+string(id))
		}
		out = moveToRecord(updated)
		return nil
	})
	return out, err
}

func advanceTx(ctx context.Context, tx *ent.Tx, id movespec.MoveID, from, to string) (movespec.MoveRecord, error) {
	row, err := tx.SessionMove.Get(ctx, string(id))
	if err != nil {
		return movespec.MoveRecord{}, notFound(err, "move "+string(id))
	}
	role := movespec.MoveRole(row.Role)
	n, err := tx.SessionMove.Update().
		Where(sessionmove.ID(string(id)), sessionmove.Phase(from)).
		SetPhase(to).
		SetTerminal(movespec.IsTerminalPhase(role, to)).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return movespec.MoveRecord{}, fmt.Errorf("advance move %s: %w", id, err)
	}
	if n == 0 {
		return movespec.MoveRecord{}, fmt.Errorf("%w: %s is %s, want %s", movespec.ErrStalePhase, id, row.Phase, from)
	}
	updated, err := tx.SessionMove.Get(ctx, string(id))
	if err != nil {
		return movespec.MoveRecord{}, notFound(err, "move "+string(id))
	}
	return moveToRecord(updated), nil
}

// ExtendDeadline sets the deadline of a non-terminal move, so a lease renews on progress. A
// terminal or unknown move is left alone and reports no error: a late renewal races its end.
func (m *Moves) ExtendDeadline(ctx context.Context, id movespec.MoveID, deadline time.Time) error {
	_, err := m.client.SessionMove.Update().
		Where(sessionmove.ID(string(id)), sessionmove.Terminal(false)).
		SetDeadlineAt(deadline.UTC()).SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("extend deadline of move %s: %w", id, err)
	}
	return nil
}

// RecordMoveFallback stores why the move's session will restart from the summary. It is idempotent.
func (m *Moves) RecordMoveFallback(ctx context.Context, id movespec.MoveID, reason movespec.FallbackReason) error {
	n, err := m.client.SessionMove.Update().Where(sessionmove.ID(string(id))).
		SetFallbackReason(string(reason)).SetUpdatedAt(time.Now().UTC()).Save(ctx)
	if err != nil {
		return fmt.Errorf("record fallback for move %s: %w", id, err)
	}
	if n == 0 {
		return notFound(&ent.NotFoundError{}, "move "+string(id))
	}
	return nil
}

// ListNonTerminalMoves returns every move still in flight, for boot recovery.
func (m *Moves) ListNonTerminalMoves(ctx context.Context) ([]movespec.MoveRecord, error) {
	rows, err := m.client.SessionMove.Query().Where(sessionmove.Terminal(false)).Order(ent.Asc(sessionmove.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list non-terminal moves: %w", err)
	}
	out := make([]movespec.MoveRecord, len(rows))
	for i, r := range rows {
		out[i] = moveToRecord(r)
	}
	return out, nil
}

// HasInFlightMove reports whether a non-terminal move, in either role, names the session. Automated
// start, revive and retry paths use it to leave a session alone while a move quiesces or finalizes it.
func (m *Moves) HasInFlightMove(ctx context.Context, sessionUUID string) (bool, error) {
	ok, err := m.client.SessionMove.Query().Where(sessionmove.SessionUUID(sessionUUID), sessionmove.Terminal(false)).Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("read in-flight move %s: %w", sessionUUID, err)
	}
	return ok, nil
}

// ListTerminalMoves returns the terminal moves of role last updated at or after since, oldest
// first; the reconciler retries ref cleanup for them.
func (m *Moves) ListTerminalMoves(ctx context.Context, role movespec.MoveRole, since time.Time) ([]movespec.MoveRecord, error) {
	rows, err := m.client.SessionMove.Query().
		Where(sessionmove.Terminal(true), sessionmove.Role(string(role)), sessionmove.UpdatedAtGTE(since.UTC())).
		Order(ent.Asc(sessionmove.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list terminal moves: %w", err)
	}
	out := make([]movespec.MoveRecord, len(rows))
	for i, r := range rows {
		out[i] = moveToRecord(r)
	}
	return out, nil
}

// GetOwnership returns the fence row or an error wrapping domain.ErrNotFound.
func (m *Moves) GetOwnership(ctx context.Context, sessionUUID string) (movespec.OwnershipRecord, error) {
	row, err := m.client.SessionOwnership.Get(ctx, sessionUUID)
	if err != nil {
		return movespec.OwnershipRecord{}, notFound(err, "ownership "+sessionUUID)
	}
	return ownershipToRecord(row), nil
}

// PutOwnership upserts the fence row. Use CommitFence for the commit point; this is
// for first-seen ownership and boot reconciliation.
func (m *Moves) PutOwnership(ctx context.Context, rec movespec.OwnershipRecord) error {
	create := m.client.SessionOwnership.Create().
		SetID(string(rec.SessionUUID)).
		SetOwnerHostID(string(rec.OwnerHostID)).
		SetEpoch(uint64(rec.Epoch)).
		SetState(string(rec.State)).
		SetMovedToHostID(string(rec.MovedToHostID)).
		SetRetentionHold(rec.RetentionHold).
		SetUpdatedAt(rec.UpdatedAt)
	if rec.TombstoneAt != nil {
		create.SetTombstoneAt(*rec.TombstoneAt)
	}
	if err := create.OnConflictColumns(sessionownership.FieldID).UpdateNewValues().Exec(ctx); err != nil {
		return fmt.Errorf("put ownership %s: %w", rec.SessionUUID, err)
	}
	return nil
}

// ListOwnershipByState returns the session UUIDs whose fence row is in state.
func (m *Moves) ListOwnershipByState(ctx context.Context, state movespec.OwnershipState) ([]movespec.SessionUUID, error) {
	ids, err := m.client.SessionOwnership.Query().Where(sessionownership.State(string(state))).IDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list ownership in state %s: %w", state, err)
	}
	out := make([]movespec.SessionUUID, len(ids))
	for i, id := range ids {
		out[i] = movespec.SessionUUID(id)
	}
	return out, nil
}

// MoveHold reports whether retention must keep the session and why.
func (m *Moves) MoveHold(ctx context.Context, sessionUUID string) (reason string, held bool, err error) {
	row, err := m.client.SessionOwnership.Get(ctx, sessionUUID)
	if err != nil {
		if ent.IsNotFound(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read move hold %s: %w", sessionUUID, err)
	}
	return row.RetentionHold, row.RetentionHold != "", nil
}

// MovedTo names the host a session was moved to, when its ownership says the session is
// fenced for a move or already moved. A session with no ownership row has not moved.
func (m *Moves) MovedTo(ctx context.Context, sessionUUID string) (movespec.HostID, bool, error) {
	row, err := m.client.SessionOwnership.Get(ctx, sessionUUID)
	if err != nil {
		if ent.IsNotFound(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read ownership %s: %w", sessionUUID, err)
	}
	switch movespec.OwnershipState(row.State) {
	case movespec.OwnershipFencedAwaitingActivation, movespec.OwnershipMoved:
		return movespec.HostID(row.MovedToHostID), true, nil
	case movespec.OwnershipOwned, movespec.OwnershipImportPending:
		return "", false, nil
	}
	return "", false, nil
}

func (m *Moves) withTx(ctx context.Context, fn func(tx *ent.Tx) error) (err error) {
	tx, err := m.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func notFound(err error, what string) error {
	if ent.IsNotFound(err) {
		return fmt.Errorf("%s: %w", what, domain.ErrNotFound)
	}
	return fmt.Errorf("read %s: %w", what, err)
}
