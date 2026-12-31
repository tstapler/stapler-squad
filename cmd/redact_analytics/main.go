// Command redact_analytics removes secrets from approval-analytics records stored before
// redaction on write was added. It only reports counts, never stored values.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/analyticsstore"
	"github.com/tstapler/stapler-squad/session/dbpool"
	"github.com/tstapler/stapler-squad/session/ent"
)

const usage = `Usage: go run ./cmd/redact_analytics [--apply] [--db PATH]

Redacts secrets in stored approval-analytics records (command preview, program,
subcommand, reason and alternative) with the same rules used when new records are
written. Without --apply nothing is changed and only counts are printed.

The database is <config dir>/sessions.db, resolved as the server resolves it
(STAPLER_SQUAD_TEST_DIR, STAPLER_SQUAD_INSTANCE, workspace preference). Each state
directory has its own database: run once for each, or name one with --db.

It can run while the server is running. Records written by a server that does not
yet redact on write stay as written, so upgrade the server first.

Limitations:
  - A secret that was already truncated mid-value when stored may not be
    recognized, and so may be missed.
  - Only secrets the redaction rules recognize are removed.
  - Backups and copies of the database are not touched.

Flags:
`

// redactText applies the write path's redaction to a stored record. It repeats until
// nothing changes, so a second run finds nothing to do.
func redactText(t analyticsstore.Text) analyticsstore.Text {
	for range 5 {
		next := redactOnce(t)
		if next == t {
			break
		}
		t = next
	}
	return t
}

func redactOnce(t analyticsstore.Text) analyticsstore.Text {
	command := secretscan.RedactCommand(t.Preview)
	// A parsed part goes if redacting the command removed it, or if it is a secret by itself.
	part := func(value string) string {
		if secretscan.RedactForModel(value) != value {
			return ""
		}
		return command.Part(value)
	}
	return analyticsstore.Text{
		Preview:     command.Text,
		Program:     part(t.Program),
		Subcommand:  part(t.Subcommand),
		Reason:      secretscan.RedactForModel(t.Reason),
		Alternative: secretscan.RedactForModel(t.Alternative),
	}
}

func defaultDBPath() (string, error) {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve state directory: %w", err)
	}
	return filepath.Join(configDir, "sessions.db"), nil
}

// redactDatabase opens an existing database without running schema creation or startup
// migrations, which belong to the server.
func redactDatabase(ctx context.Context, path string, apply bool, out io.Writer) (err error) {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("database: %s is a directory", path)
	}
	core, err := dbpool.OpenCore(path, 0)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { err = errors.Join(err, core.Close()) }()

	if apply {
		// Overwrite replaced text instead of leaving it in free pages.
		if _, err := core.Writer().ExecContext(ctx, "PRAGMA secure_delete=ON"); err != nil {
			return fmt.Errorf("enable secure_delete: %w", err)
		}
	}
	report, err := analyticsstore.RewriteText(ctx, ent.NewClient(ent.Driver(core.Driver())), apply, redactText)
	printReport(out, report, apply)
	if err != nil {
		return err
	}
	if apply {
		return truncateWAL(ctx, core, out)
	}
	return nil
}

// truncateWAL empties the write-ahead log, which still holds the earlier page images.
func truncateWAL(ctx context.Context, core dbpool.CoreDB, out io.Writer) error {
	var busy, logFrames, moved int
	if err := core.Writer().QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &moved); err != nil {
		return fmt.Errorf("checkpoint: %w", err)
	}
	if busy != 0 {
		_, _ = fmt.Fprintln(out, "Warning: the database was busy, so its -wal file may still hold old text. Run again with --apply later.")
	}
	return nil
}

func printReport(out io.Writer, r analyticsstore.RewriteReport, apply bool) {
	verb := "needing redaction"
	if apply {
		verb = "redacted"
	}
	_, _ = fmt.Fprintf(out, "Records scanned: %d\nRecords %s: %d\n", r.Scanned, verb, r.Changed)
	_, _ = fmt.Fprintf(out, "  command_preview: %d\n  command_program: %d\n  command_subcategory: %d\n  reason: %d\n  alternative: %d\n",
		r.ChangedPreview, r.ChangedProgram, r.ChangedSubcommand, r.ChangedReason, r.ChangedAlternative)
	if !apply {
		_, _ = fmt.Fprintln(out, "Dry run: nothing was changed. Pass --apply to redact.")
	}
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("redact_analytics", flag.ContinueOnError)
	flags.SetOutput(errOut)
	apply := flags.Bool("apply", false, "store the redacted text (default: dry run)")
	dbPath := flags.String("db", "", "database file (default: <config dir>/sessions.db)")
	flags.Usage = func() {
		_, _ = fmt.Fprint(errOut, usage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *dbPath == "" {
		resolved, err := defaultDBPath()
		if err != nil {
			return err
		}
		*dbPath = resolved
	}
	_, _ = fmt.Fprintf(out, "Database: %s\n", *dbPath)
	return redactDatabase(ctx, *dbPath, *apply, out)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(os.Stderr, "redact_analytics:", err)
		stop()
		os.Exit(1)
	}
}
