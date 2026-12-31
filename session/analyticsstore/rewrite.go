package analyticsstore

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/classificationanalytics"
)

const rewriteBatchSize = 500

// Text holds the free-text columns of one classification record.
type Text struct {
	Preview     string
	Program     string
	Subcommand  string
	Reason      string
	Alternative string
}

// RewriteReport counts what RewriteText found. Changed* count rows per column. When applying,
// only rows of stored batches are counted.
type RewriteReport struct {
	Scanned int
	Changed int
	// Unverifiable counts changed rows where a value was dropped only because it could not be checked.
	Unverifiable       int
	ChangedPreview     int
	ChangedProgram     int
	ChangedSubcommand  int
	ChangedReason      int
	ChangedAlternative int
}

// RewriteFunc returns the text to store, and whether it dropped a value it could not check.
type RewriteFunc func(Text) (Text, bool)

// RewriteText passes every record's free text through rewrite and, when apply is set, stores
// what differs. Each batch is one short transaction, so a server can keep writing meanwhile; an
// interrupted run is safe to repeat. A function, not a method, to stay off EntRepository.
func RewriteText(ctx context.Context, client *ent.Client, apply bool, rewrite RewriteFunc) (RewriteReport, error) {
	var report RewriteReport
	lastID := 0
	for {
		rows, err := client.ClassificationAnalytics.Query().
			Where(classificationanalytics.IDGT(lastID)).
			Order(ent.Asc(classificationanalytics.FieldID)).
			Limit(rewriteBatchSize).
			Select(
				classificationanalytics.FieldID,
				classificationanalytics.FieldCommandPreview,
				classificationanalytics.FieldCommandProgram,
				classificationanalytics.FieldCommandSubcategory,
				classificationanalytics.FieldReason,
				classificationanalytics.FieldAlternative,
			).
			All(ctx)
		if err != nil {
			return report, fmt.Errorf("read records after row %d: %w", lastID, err)
		}
		if len(rows) == 0 {
			return report, nil
		}
		lastID = rows[len(rows)-1].ID

		changes := make(map[int]Text, len(rows))
		// Added to report only once the batch is stored.
		batch := report
		for _, row := range rows {
			batch.Scanned++
			old := Text{
				Preview: row.CommandPreview, Program: row.CommandProgram, Subcommand: row.CommandSubcategory,
				Reason: row.Reason, Alternative: row.Alternative,
			}
			if next, unverifiable := rewrite(old); next != old {
				batch.count(old, next)
				if unverifiable {
					batch.Unverifiable++
				}
				changes[row.ID] = next
			}
		}
		if apply && len(changes) > 0 {
			if err := storeText(ctx, client, changes); err != nil {
				return report, fmt.Errorf("update records up to row %d: %w", lastID, err)
			}
		}
		report = batch
	}
}

func (r *RewriteReport) count(old, next Text) {
	r.Changed++
	for _, f := range []struct {
		differs bool
		counter *int
	}{
		{old.Preview != next.Preview, &r.ChangedPreview},
		{old.Program != next.Program, &r.ChangedProgram},
		{old.Subcommand != next.Subcommand, &r.ChangedSubcommand},
		{old.Reason != next.Reason, &r.ChangedReason},
		{old.Alternative != next.Alternative, &r.ChangedAlternative},
	} {
		if f.differs {
			*f.counter++
		}
	}
}

// storeText writes a batch. A row deleted since it was read matches nothing, which is fine.
func storeText(ctx context.Context, client *ent.Client, changes map[int]Text) error {
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	for id, t := range changes {
		err := tx.ClassificationAnalytics.Update().
			Where(classificationanalytics.ID(id)).
			SetCommandPreview(t.Preview).
			SetCommandProgram(t.Program).
			SetCommandSubcategory(t.Subcommand).
			SetReason(t.Reason).
			SetAlternative(t.Alternative).
			Exec(ctx)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
