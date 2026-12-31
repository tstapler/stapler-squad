// Command redact_analytics removes secrets from approval-analytics records stored before
// redaction on write was added. It only reports counts, never stored values.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/analyticsstore"
	"github.com/tstapler/stapler-squad/session/dbpool"
	"github.com/tstapler/stapler-squad/session/ent"
)

const usage = `Usage: go run ./cmd/redact_analytics [--apply [--vacuum]] [--db PATH]

Redacts secrets in stored approval-analytics records (command preview, program,
subcommand, reason and alternative) with the same rules used when new records are
written. Without --apply only counts are printed: the database is opened read-only
(SQLite may still create empty -wal and -shm files beside it).

The database is <config dir>/sessions.db, resolved as the server resolves it
(STAPLER_SQUAD_TEST_DIR, STAPLER_SQUAD_INSTANCE, workspace preference). Each state
directory has its own database: run once for each, or name one with --db.

--apply can run while the server is running. Records written by a server that does
not yet redact on write stay as written, so upgrade the server first.

Parsed program and subcommand: the old writer cut the preview to 200 bytes but
parsed these from the whole command, so either can be a secret whose context was
cut off. When the preview was cut, a subcommand not found in it is blanked, and so
is a program that is neither found in it nor a well-known tool name. This also
drops some harmless values, which lowers subcommand statistics for long commands.
The same happens to a value that redaction removed from the preview. A cut preview
that ends in an open quote after a secret name, or in a URL user and password, is
redacted to its end.

--vacuum rebuilds the database afterwards, which removes old text left in free
pages by earlier deletes and updates. It needs the server stopped (it refuses
while the server's instance.lock is held) and free disk space of about twice the
database size.

Limitations:
  - A secret that was already truncated mid-value when stored may not be
    recognized, and so may be missed.
  - Only secrets the redaction rules recognize are removed. Unrecognised forms
    remain, such as a password given to a program the rules do not know.
  - Without --vacuum, old text can remain in free pages of the database file.
  - Backups, copies and filesystem snapshots of the database are not touched.

Flags:
`

const (
	// The old server write path cut the preview to this many bytes.
	oldPreviewLimit = 200
	// secretscan.RedactCommand looks no further than this.
	redactScanLimit = 8 * 1024
	lockTimeout     = time.Second
)

// redactText applies the write path's redaction to a stored record. It repeats until
// nothing changes, so a second run finds nothing to do. It also reports whether a
// parsed value was dropped because a cut preview could not vouch for it.
func redactText(t analyticsstore.Text) (analyticsstore.Text, bool) {
	unverifiable := false
	for range 5 {
		next, dropped := redactOnce(t)
		unverifiable = unverifiable || dropped
		if next == t {
			break
		}
		t = next
	}
	return t, unverifiable
}

func redactOnce(t analyticsstore.Text) (analyticsstore.Text, bool) {
	cut := len(t.Preview) == oldPreviewLimit || len(t.Preview) > redactScanLimit
	visible := t.Preview
	if len(visible) > redactScanLimit {
		visible = visible[:redactScanLimit]
	}
	// Only a cut preview can end inside a secret.
	stored := visible
	if cut {
		stored = secretscan.RedactCutTail(stored)
	}
	command := secretscan.RedactCommand(stored)
	unverifiable := false
	part := func(value string, knownSafe bool) string {
		switch {
		case value == "" || secretscan.RedactForModel(value) != value:
			return ""
		case knownSafe:
			return value
		case cut && !hasWords(visible, value):
			unverifiable = true
			return ""
		case command.Text != visible && !hasWords(command.Text, value):
			return "" // redaction removed it
		}
		return value
	}
	return analyticsstore.Text{
		Preview:     command.Text,
		Program:     part(t.Program, isKnownProgram(t.Program)),
		Subcommand:  part(t.Subcommand, false),
		Reason:      secretscan.RedactForModel(t.Reason),
		Alternative: secretscan.RedactForModel(t.Alternative),
	}, unverifiable
}

// hasWords reports whether every word of value is a whole word of text. A two-word
// subcommand need not be contiguous: flags can sit between its words.
func hasWords(text, value string) bool {
	words := make(map[string]bool)
	for _, w := range strings.FieldsFunc(text, isSeparator) {
		words[w] = true
	}
	for _, w := range strings.FieldsFunc(value, isSeparator) {
		if !words[w] {
			return false
		}
	}
	return true
}

func isSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
}

// isKnownProgram reports whether name is a public tool name the classifier knows.
func isKnownProgram(name string) bool {
	info := classifier.ParseBashCommand(name)
	return info.Program == name && info.Category != "other"
}

func defaultDBPath() (string, error) {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve state directory: %w", err)
	}
	return filepath.Join(configDir, "sessions.db"), nil
}

type options struct {
	apply, vacuum bool
}

// redactDatabase works on an existing database without running schema creation or
// startup migrations, which belong to the server.
func redactDatabase(ctx context.Context, path string, opts options, out io.Writer) (err error) {
	// The server's lock and the -wal file sit beside the real file, not beside a link to it.
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("database: %s is a directory", path)
	}
	if !opts.apply {
		return dryRun(ctx, path, out)
	}
	if opts.vacuum {
		// Held for the whole run, so a server cannot start under the rebuild.
		lock, lockErr := config.AcquireInstanceLock(filepath.Dir(path), lockTimeout)
		if lockErr != nil {
			return fmt.Errorf("--vacuum: the server appears to be using this database; stop it or omit --vacuum (nothing was changed): %w", lockErr)
		}
		defer func() { err = errors.Join(err, lock.Unlock()) }()
	}
	core, err := dbpool.OpenCore(path, 0)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { err = errors.Join(err, core.Close()) }()

	// Overwrite replaced text instead of leaving it in free pages.
	if _, err := core.Writer().ExecContext(ctx, "PRAGMA secure_delete=ON"); err != nil {
		return fmt.Errorf("enable secure_delete: %w", err)
	}
	report, err := analyticsstore.RewriteText(ctx, ent.NewClient(ent.Driver(core.Driver())), true, redactText)
	printReport(out, report, true)
	if err != nil {
		_, _ = fmt.Fprintln(out, "Stopped early: the counts cover stored batches only.")
		return err
	}
	if opts.vacuum {
		if _, err := core.Writer().ExecContext(ctx, "VACUUM"); err != nil {
			return fmt.Errorf("vacuum: records are redacted, but the database file may still hold old text; run again with --apply --vacuum: %w", err)
		}
		_, _ = fmt.Fprintln(out, "Database vacuumed.")
	}
	busy, err := truncateWAL(ctx, core)
	switch {
	case err != nil:
		return err
	case busy && opts.vacuum:
		return errors.New("the database was busy: the database file and its -wal file may still hold old text; run again with --apply --vacuum")
	case busy:
		_, _ = fmt.Fprintln(out, "Warning: the database was busy, so the database file and its -wal file may still hold old text. Run again with --apply.")
	}
	return nil
}

// dryRun reads through a read-only connection, which cannot change the journal mode or checkpoint.
func dryRun(ctx context.Context, path string, out io.Writer) (err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	dsn := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", dsn.String()) //nolint:norawdb dbpool always opens for writing
	if err != nil {
		return fmt.Errorf("open database read-only: %w", err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	defer func() { err = errors.Join(err, client.Close()) }()
	report, err := analyticsstore.RewriteText(ctx, client, false, redactText)
	if err != nil {
		// Partial counts would read as a clean result.
		return fmt.Errorf("dry run failed, no counts: %w", err)
	}
	printReport(out, report, false)
	return nil
}

// truncateWAL moves the write-ahead log into the database and empties it. Until that
// happens both can hold earlier page images; busy reports that another connection stopped it.
func truncateWAL(ctx context.Context, core dbpool.CoreDB) (busy bool, err error) {
	var blocked, logFrames, moved int
	if err := core.Writer().QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&blocked, &logFrames, &moved); err != nil {
		return false, fmt.Errorf("checkpoint: %w", err)
	}
	return blocked != 0, nil
}

func printReport(out io.Writer, r analyticsstore.RewriteReport, apply bool) {
	verb := "needing redaction"
	if apply {
		verb = "redacted"
	}
	_, _ = fmt.Fprintf(out, "Records scanned: %d\nRecords %s: %d\n", r.Scanned, verb, r.Changed)
	_, _ = fmt.Fprintf(out, "  command_preview: %d\n  command_program: %d\n  command_subcategory: %d\n  reason: %d\n  alternative: %d\n",
		r.ChangedPreview, r.ChangedProgram, r.ChangedSubcommand, r.ChangedReason, r.ChangedAlternative)
	_, _ = fmt.Fprintf(out, "  of those, with a value dropped that a cut preview could not vouch for: %d\n", r.Unverifiable)
	if !apply {
		_, _ = fmt.Fprintln(out, "Dry run: nothing was changed. Pass --apply to redact.")
	}
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("redact_analytics", flag.ContinueOnError)
	flags.SetOutput(errOut)
	apply := flags.Bool("apply", false, "store the redacted text (default: dry run)")
	vacuum := flags.Bool("vacuum", false, "with --apply, rebuild the database afterwards (server must be stopped)")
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
	if *vacuum && !*apply {
		return errors.New("--vacuum needs --apply")
	}
	if *dbPath == "" {
		resolved, err := defaultDBPath()
		if err != nil {
			return err
		}
		*dbPath = resolved
	}
	_, _ = fmt.Fprintf(out, "Database: %s\n", *dbPath)
	return redactDatabase(ctx, *dbPath, options{apply: *apply, vacuum: *vacuum}, out)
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
