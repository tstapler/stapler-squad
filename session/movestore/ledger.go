package movestore

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/sessionmovestep"
)

// GetStep reads one recorded step without writing; found is false when it has not been recorded.
func (m *Moves) GetStep(ctx context.Context, moveID movespec.MoveID, step string) (rec movespec.StepRecord, found bool, err error) {
	row, qerr := m.client.SessionMoveStep.Query().
		Where(sessionmovestep.MoveID(string(moveID)), sessionmovestep.Step(step)).
		Only(ctx)
	switch {
	case qerr == nil:
		return stepToRecord(row), true, nil
	case ent.IsNotFound(qerr):
		return movespec.StepRecord{}, false, nil
	default:
		return movespec.StepRecord{}, false, fmt.Errorf("read step %s/%s: %w", moveID, step, qerr)
	}
}

// RecordStep stores rec unless (move id, step) is already recorded. A repeat with the
// same request hash returns the stored record and replayed=true without writing; a
// different hash returns movespec.ErrStepConflict.
func (m *Moves) RecordStep(ctx context.Context, rec movespec.StepRecord) (stored movespec.StepRecord, replayed bool, err error) {
	return m.RecordStepWith(ctx, rec, nil)
}

// RecordStepWith is RecordStep with effect run inside the same transaction as the ledger
// write, so the effect and its ledger row commit or roll back together. effect is
// skipped on a replay. A nil effect writes the ledger row alone.
func (m *Moves) RecordStepWith(ctx context.Context, rec movespec.StepRecord, effect func(context.Context, *ent.Tx) error) (stored movespec.StepRecord, replayed bool, err error) {
	err = m.withTx(ctx, func(tx *ent.Tx) error {
		existing, qerr := tx.SessionMoveStep.Query().
			Where(sessionmovestep.MoveID(string(rec.MoveID)), sessionmovestep.Step(rec.Step)).
			Only(ctx)
		switch {
		case qerr == nil:
			if existing.RequestSha256 != rec.RequestSHA256 {
				return fmt.Errorf("%w: %s/%s", movespec.ErrStepConflict, rec.MoveID, rec.Step)
			}
			stored, replayed = stepToRecord(existing), true
			return nil
		case !ent.IsNotFound(qerr):
			return fmt.Errorf("read step %s/%s: %w", rec.MoveID, rec.Step, qerr)
		}
		if effect != nil {
			if err := effect(ctx, tx); err != nil {
				return err
			}
		}
		if err := tx.SessionMoveStep.Create().
			SetMoveID(string(rec.MoveID)).
			SetStep(rec.Step).
			SetRequestSha256(rec.RequestSHA256).
			SetResponseStatus(rec.Status).
			SetResponseBody(rec.Body).
			SetCreatedAt(time.Now().UTC()).
			Exec(ctx); err != nil {
			return fmt.Errorf("write step %s/%s: %w", rec.MoveID, rec.Step, err)
		}
		stored = rec
		return nil
	})
	return stored, replayed, err
}
