package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tstapler/stapler-squad/internal/sqlitedsn"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/tests/demo/scenario"
)

// writeRecords persists scenario session records into dir/sessions.db, the
// same file tests/demo's SeedMockSessions writes.
func writeRecords(dir string, recs []scenario.SessionRecord) error {
	repo, err := session.NewEntRepository(session.WithDatabasePath(filepath.Join(dir, "sessions.db")))
	if err != nil {
		return fmt.Errorf("open repository: %w", err)
	}
	defer repo.Close()
	ctx := context.Background()
	for _, r := range recs {
		if err := repo.Create(ctx, toInstanceData(r)); err != nil {
			return fmt.Errorf("create session %q: %w", r.Title, err)
		}
	}
	return nil
}

// backdater rewrites backlog timestamps in dataDir/sessions.db: each item's
// status events are spread evenly from its CreatedAt to its UpdatedAt.
func backdater(dataDir string) scenario.BacklogBackdater {
	return func(ctx context.Context, items []scenario.BacklogHistory) error {
		path := filepath.Join(dataDir, "sessions.db")
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("backdating the backlog needs %s: %w", path, err)
		}
		dsn := sqlitedsn.New(path).WithBusyTimeout(5 * time.Second).WithEntTimeCompat().Build()
		db, err := sql.Open("sqlite", dsn) //nolint:norawdb seeding tool; the running server owns the pools
		if err != nil {
			return fmt.Errorf("open %s: %w", path, err)
		}
		defer db.Close()
		for _, it := range items {
			if err := backdateItem(ctx, db, it); err != nil {
				return fmt.Errorf("backdate item %s: %w", it.ID, err)
			}
		}
		return nil
	}
}

func backdateItem(ctx context.Context, db *sql.DB, it scenario.BacklogHistory) error {
	events, err := statusEventRows(ctx, db, it.ID)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE backlog_items SET created_at = ?, updated_at = ? WHERE id = ?`, it.CreatedAt, it.UpdatedAt, it.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("updated %d item rows (err %v)", n, err)
	}
	step := it.UpdatedAt.Sub(it.CreatedAt) / time.Duration(max(len(events)-1, 1))
	for i, row := range events {
		at := it.CreatedAt.Add(time.Duration(i) * step)
		if _, err := db.ExecContext(ctx, `UPDATE backlog_status_events SET created_at = ? WHERE rowid = ?`, at, row); err != nil {
			return err
		}
	}
	return nil
}

// statusEventRows lists the rowids of an item's status events, oldest first.
func statusEventRows(ctx context.Context, db *sql.DB, itemID string) ([]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT rowid FROM backlog_status_events WHERE item_id = ? ORDER BY rowid`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func toInstanceData(r scenario.SessionRecord) domain.InstanceData {
	status := domain.Paused
	if r.Status == "active" {
		status = domain.Active
	}
	return domain.InstanceData{
		Title: r.Title, Path: r.Path, Branch: r.Branch, Status: status, Program: r.Program,
		Category: r.Category, Tags: r.Tags, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		LastTerminalUpdate: r.UpdatedAt, LastMeaningfulOutput: r.UpdatedAt,
		DiffStats:     domain.DiffStatsData{Added: r.Added, Removed: r.Removed},
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: r.ConversationID},
	}
}
