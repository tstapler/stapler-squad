// Package workspacedb serves the workspace database switcher RPCs: list, switch and merge.
package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/internal/sqlitedsn"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/session/dbpool"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite" // Pure Go SQLite driver, used for session counting
)

// DatabaseService implements the database/workspace switcher RPC methods.
// It is stateless: each call reads the filesystem directly.
type DatabaseService struct {
	// restart replaces the server process after a workspace switch; tests swap it out.
	restart func()
}

// NewDatabaseService creates a DatabaseService.
func NewDatabaseService() *DatabaseService {
	return &DatabaseService{restart: execRestart}
}

// ListDatabases returns all discovered workspace databases with metadata.
func (ds *DatabaseService) ListDatabases(
	ctx context.Context,
	req *connect.Request[sessionv1.ListDatabasesRequest],
) (*connect.Response[sessionv1.ListDatabasesResponse], error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get home directory: %w", err))
	}
	baseDir := filepath.Join(homeDir, ".stapler-squad")

	workspaces, err := config.ListAvailableWorkspaces(baseDir)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list workspaces: %w", err))
	}

	currentDir, err := config.GetConfigDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get current config dir: %w", err))
	}

	databases := make([]*sessionv1.DatabaseInfo, 0, len(workspaces))
	currentWorkspaceID := ""

	for _, ws := range workspaces {
		sessionCount := countSessionsInDB(ws.ConfigDir)
		isCurrent := sameDir(ws.ConfigDir, currentDir)
		if isCurrent {
			currentWorkspaceID = ws.WorkspaceID
		}

		var lastUsedProto *timestamppb.Timestamp
		if !ws.LastUsed.IsZero() {
			lastUsedProto = timestamppb.New(ws.LastUsed)
		}

		databases = append(databases, &sessionv1.DatabaseInfo{
			WorkspaceId: ws.WorkspaceID,
			Type:        ws.Type,
			Cwd:         ws.CWD,
			Name:        ws.Name,
			ConfigDir:   ws.ConfigDir,
			// #nosec G115 -- sessionCount is a SQLite `SELECT COUNT(*) FROM sessions`
			// result for one local workspace database, far below int32 range.
			SessionCount: int32(sessionCount),
			IsCurrent:    isCurrent,
			LastUsed:     lastUsedProto,
		})
	}

	return connect.NewResponse(&sessionv1.ListDatabasesResponse{
		Databases:          databases,
		CurrentWorkspaceId: currentWorkspaceID,
	}), nil
}

// GetCurrentDatabase returns metadata for the currently active workspace database.
func (ds *DatabaseService) GetCurrentDatabase(
	ctx context.Context,
	req *connect.Request[sessionv1.GetCurrentDatabaseRequest],
) (*connect.Response[sessionv1.GetCurrentDatabaseResponse], error) {
	currentDir, err := config.GetConfigDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get current config dir: %w", err))
	}

	meta, err := config.ReadWorkspaceMeta(currentDir)
	if err != nil {
		// Workspace meta may not exist for legacy workspaces; build a minimal response.
		meta = config.WorkspaceMeta{
			WorkspaceID: filepath.Base(currentDir),
			Type:        "workspace",
			ConfigDir:   currentDir,
			Name:        filepath.Base(currentDir),
		}
	}

	sessionCount := countSessionsInDB(currentDir)

	var lastUsedProto *timestamppb.Timestamp
	if !meta.LastUsed.IsZero() {
		lastUsedProto = timestamppb.New(meta.LastUsed)
	}

	return connect.NewResponse(&sessionv1.GetCurrentDatabaseResponse{
		Database: &sessionv1.DatabaseInfo{
			WorkspaceId: meta.WorkspaceID,
			Type:        meta.Type,
			Cwd:         meta.CWD,
			Name:        meta.Name,
			ConfigDir:   meta.ConfigDir,
			// #nosec G115 -- sessionCount is a SQLite `SELECT COUNT(*) FROM sessions`
			// result for one local workspace database, far below int32 range.
			SessionCount: int32(sessionCount),
			IsCurrent:    true,
			LastUsed:     lastUsedProto,
		},
	}), nil
}

// SwitchDatabase writes a preference file and triggers an exec-based server self-restart.
// The client should poll until the server is back up, then reload the page.
func (ds *DatabaseService) SwitchDatabase(
	ctx context.Context,
	req *connect.Request[sessionv1.SwitchDatabaseRequest],
) (*connect.Response[sessionv1.SwitchDatabaseResponse], error) {
	targetDir := strings.TrimSpace(req.Msg.ConfigDir)
	if targetDir == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("config_dir is required"))
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get home directory: %w", err))
	}
	baseDir := filepath.Join(homeDir, ".stapler-squad")

	// Security: target must be under baseDir
	targetDir = filepath.Clean(targetDir)
	resolved, ok := resolveUnder(baseDir, targetDir)
	if !ok || !isWorkspaceDir(baseDir, resolved) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("target config_dir must be a workspace under %s", baseDir))
	}
	targetDir = resolved // what is stored is where the workspace is now, not a name that can be re-pointed

	// Verify target directory exists
	if _, err := os.Stat(targetDir); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("target workspace directory not found: %s", targetDir))
	}

	// Write preference file
	if err := config.SetPreferredWorkspace(baseDir, targetDir); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to write workspace preference: %w", err))
	}

	// Schedule exec-restart after a short delay so the response can be sent first
	go func() {
		time.Sleep(150 * time.Millisecond)
		ds.restart()
	}()

	return connect.NewResponse(&sessionv1.SwitchDatabaseResponse{
		Success: true,
		Message: "Switching workspace, server restarting...",
	}), nil
}

// MergeDatabase copies sessions from a source workspace into the current one.
// Uses INSERT OR IGNORE so existing sessions (matched by title) are never overwritten.
func (ds *DatabaseService) MergeDatabase(
	ctx context.Context,
	req *connect.Request[sessionv1.MergeDatabaseRequest],
) (*connect.Response[sessionv1.MergeDatabaseResponse], error) {
	sourceDir := strings.TrimSpace(req.Msg.ConfigDir)
	if sourceDir == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("config_dir is required"))
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get home directory: %w", err))
	}
	baseDir := filepath.Join(homeDir, ".stapler-squad")

	// Security: source must be under baseDir
	sourceDir = filepath.Clean(sourceDir)
	if resolvedDir, ok := resolveUnder(baseDir, sourceDir); !ok || !isWorkspaceDir(baseDir, resolvedDir) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("source config_dir must be a workspace under %s", baseDir))
	}
	// The database file is judged too, and its resolved path is what gets attached.
	sourceDB, ok := resolveUnder(baseDir, filepath.Join(sourceDir, "sessions.db"))
	if !ok || !isWorkspaceDir(baseDir, filepath.Dir(sourceDB)) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("source database must be in a workspace under %s", baseDir))
	}
	// Held open so that, once attached, the file can be checked to still be this one.
	held, err := openRegularFile(sourceDB)
	if errors.Is(err, errNotRegular) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("source database is not a regular file"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("source database not found: %s", sourceDB))
	}
	defer held.Close()
	if !fileMatchesPath(held, sourceDB) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("source database changed while it was opened"))
	}

	currentDir, err := config.GetConfigDir()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get current config dir: %w", err))
	}

	if sameDir(sourceDir, currentDir) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("source and current workspace are the same"))
	}

	destDB := filepath.Join(currentDir, "sessions.db")

	imported, skipped, err := mergeSessionsChecked(ctx, destDB, sourceDB, func() bool { return fileMatchesPath(held, sourceDB) })
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("merge failed: %w", err))
	}

	msg := fmt.Sprintf("Merged %d sessions (%d skipped — title already exists)", imported, skipped)
	log.Info("MergeDatabase", "message", msg, "source", sourceDir)

	return connect.NewResponse(&sessionv1.MergeDatabaseResponse{
		Success: true,
		Message: msg,
		// #nosec G115 -- imported/skipped are row counts accumulated while
		// merging one local sessions.db into another, bounded by the source
		// table's row count, far below int32 range.
		SessionsImported: int32(imported),
		// #nosec G115 -- see above; skipped is the same bounded row count.
		SessionsSkipped: int32(skipped),
	}), nil
}

// resolveUnder requires the cleaned path to be baseDir or below it, both as written
// and with symlinks resolved, and returns the resolved form. A path that does not
// exist is returned as is, for the caller's NotFound; a dangling link is refused.
func resolveUnder(baseDir, path string) (string, bool) {
	if !within(baseDir, path) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		_, lerr := os.Lstat(path)
		return path, errors.Is(lerr, os.ErrNotExist)
	}
	if err != nil {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil || !within(realBase, resolved) {
		return "", false
	}
	return resolved, true
}

// isWorkspaceDir reports whether dir (resolved) is one of the places a workspace's
// state lives: baseDir itself, or a directory directly in its workspaces or instances
// folders. Other directories below baseDir (session worktrees among them) are not.
func isWorkspaceDir(baseDir, dir string) bool {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		realBase = filepath.Clean(baseDir) // not made yet: nothing to resolve
	}
	if dir == realBase {
		return true
	}
	for _, group := range []string{"workspaces", "instances"} {
		if filepath.Dir(dir) == filepath.Join(realBase, group) {
			return true
		}
	}
	return false
}

func within(dir, path string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

func sameDir(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return a == b || (aerr == nil && berr == nil && os.SameFile(ai, bi))
}

// fileMatchesPath reports whether f is still the file at path.
func fileMatchesPath(f *os.File, path string) bool {
	held, err := f.Stat()
	if err != nil {
		return false
	}
	named, err := os.Stat(path)
	return err == nil && os.SameFile(held, named)
}

// mergeSessions copies sessions from sourceDB into destDB.
// Returns (imported, skipped, error).
func mergeSessions(ctx context.Context, destDB, sourceDB string) (int, int, error) {
	return mergeSessionsChecked(ctx, destDB, sourceDB, nil)
}

// mergeSessionsChecked is mergeSessions that calls stillSource, when set, right after the
// ATTACH and merges only if it says the attached file is the one that was checked.
func mergeSessionsChecked(ctx context.Context, destDB, sourceDB string, stillSource func() bool) (int, int, error) {
	db, err := sql.Open("sqlite", sqlitedsn.New(destDB).WithBusyTimeout(5000*time.Millisecond).Build()) //nolint:norawdb merge/restore destination is a user-supplied file
	if err != nil {
		return 0, 0, fmt.Errorf("failed to open destination database: %w", err)
	}
	defer db.Close()

	// Count sessions before merge
	var before int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&before); err != nil {
		return 0, 0, fmt.Errorf("failed to count sessions: %w", err)
	}

	// Count sessions in source
	var sourceTotal int
	{
		src, err := dbpool.OpenForeignReadOnly(sourceDB, 5*time.Second)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to open source database: %w", err)
		}
		_ = src.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&sourceTotal)
		_ = src.Close()
	}

	// ATTACH is scoped to a single physical connection in SQLite, and this *sql.DB has no
	// SetMaxOpenConns(1) — separate ExecContext calls on db are not guaranteed to reuse the
	// same pooled connection, so ATTACH here and the merge exec below must share one pinned
	// *sql.Conn or the merge could silently run against a connection where src was never
	// attached ("no such table: src.sessions").
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to acquire database connection: %w", err)
	}
	defer conn.Close()

	// ATTACH takes sourceDB (a client-controlled path from MergeDatabaseRequest.ConfigDir,
	// checked by resolveUnder above) as a bound parameter in its own statement,
	// never interpolated into SQL text — sqlite's ATTACH DATABASE fully supports parameter
	// binding for the filename argument, so this isn't a functionality trade-off, just the
	// injection-safe way to pass it.
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS src", sourceDB); err != nil {
		return 0, 0, fmt.Errorf("failed to attach source database: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "DETACH src") }()
	if stillSource != nil && !stillSource() {
		return 0, 0, fmt.Errorf("source database changed while it was attached")
	}

	// Run migration. No interpolated values remain in this script.
	mergeSQL := `
PRAGMA foreign_keys = OFF;

BEGIN;

INSERT OR IGNORE INTO main.sessions
  (title, path, working_dir, branch, status, height, width,
   created_at, updated_at, auto_yes, prompt, program,
   existing_worktree, category, is_expanded, session_type, tmux_prefix,
   last_terminal_update, last_meaningful_output, last_output_signature,
   last_added_to_queue, last_viewed, last_acknowledged)
SELECT
  title, path, working_dir, branch, status, height, width,
  created_at, updated_at, auto_yes, prompt, program,
  existing_worktree, category, is_expanded, session_type, tmux_prefix,
  last_terminal_update, last_meaningful_output, last_output_signature,
  last_added_to_queue, last_viewed, last_acknowledged
FROM src.sessions;

INSERT OR IGNORE INTO main.worktrees
  (repo_path, worktree_path, session_name, branch_name, base_commit_sha, session_worktree)
SELECT lw.repo_path, lw.worktree_path, lw.session_name, lw.branch_name, lw.base_commit_sha, ms.id
FROM src.worktrees lw
JOIN src.sessions ls ON lw.session_worktree = ls.id
JOIN main.sessions ms ON ms.title = ls.title;

INSERT OR IGNORE INTO main.diff_stats
  (added, removed, content, session_diff_stats)
SELECT ld.added, ld.removed, ld.content, ms.id
FROM src.diff_stats ld
JOIN src.sessions ls ON ld.session_diff_stats = ls.id
JOIN main.sessions ms ON ms.title = ls.title;

INSERT OR IGNORE INTO main.tags (name)
SELECT name FROM src.tags;

INSERT OR IGNORE INTO main.claude_sessions
  (claude_session_id, conversation_id, project_name, last_attached,
   auto_reattach, preferred_session_name, create_new_on_missing,
   show_session_selector, session_timeout_minutes, session_claude_session)
SELECT lcs.claude_session_id, lcs.conversation_id, lcs.project_name, lcs.last_attached,
  lcs.auto_reattach, lcs.preferred_session_name, lcs.create_new_on_missing,
  lcs.show_session_selector, lcs.session_timeout_minutes, ms.id
FROM src.claude_sessions lcs
JOIN src.sessions ls ON lcs.session_claude_session = ls.id
JOIN main.sessions ms ON ms.title = ls.title;

INSERT OR IGNORE INTO main.session_tags (session_id, tag_id)
SELECT ms.id, mt.id
FROM src.session_tags lst
JOIN src.sessions ls ON lst.session_id = ls.id
JOIN src.tags lt ON lst.tag_id = lt.id
JOIN main.sessions ms ON ms.title = ls.title
JOIN main.tags mt ON mt.name = lt.name;

COMMIT;
PRAGMA foreign_keys = ON;
`

	if _, err := conn.ExecContext(ctx, mergeSQL); err != nil {
		return 0, 0, fmt.Errorf("merge SQL failed: %w", err)
	}

	var after int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&after); err != nil {
		return 0, 0, fmt.Errorf("failed to count sessions after merge: %w", err)
	}

	imported := after - before
	skipped := sourceTotal - imported
	return imported, skipped, nil
}

// countSessionsInDB opens the sessions.db in configDir and returns the session count.
// Returns 0 on any error (the count is informational only).
func countSessionsInDB(configDir string) int {
	dbPath := filepath.Join(configDir, "sessions.db")
	if _, err := os.Stat(dbPath); err != nil {
		return 0
	}

	db, err := dbpool.OpenForeignReadOnly(dbPath, 5*time.Second)
	if err != nil {
		return 0
	}
	defer db.Close()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&count); err != nil {
		return 0
	}
	return count
}

// execRestart replaces the current process image with a fresh server instance.
// Uses syscall.Exec on Unix so the new process inherits the same PID.
func execRestart() {
	executable, err := os.Executable()
	if err != nil {
		log.Error("exec restart: failed to get executable path", "err", err)
		return
	}

	log.Info("exec restart: replacing process", "executable", executable)
	if err := fsops.ExecSyscall(executable, os.Args, os.Environ()); err != nil {
		log.Error("exec restart: exec failed", "err", err)
	}
}
