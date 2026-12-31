package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

// Made-up values shaped like the secrets the scanner knows.
const (
	fakeKey      = "AKIAABCDEFGHIJKLMNOP"
	fakePassword = "hunter2hunter2"
)

func newDB(t *testing.T, rows ...domain.AnalyticsData) (string, *session.EntRepository) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sessions.db")
	repo, err := session.NewEntRepository(session.WithDatabasePath(path))
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo.Close() })
	require.NoError(t, repo.RecordAnalyticsBatch(context.Background(), rows))
	return path, repo
}

func record(id, preview, program, sub, reason string) domain.AnalyticsData {
	return domain.AnalyticsData{
		ID: id, ToolName: "Bash", CommandPreview: preview, CommandProgram: program, CommandSubcategory: sub,
		Reason: reason, Alternative: reason, Decision: "allow", RiskLevel: "low", CreatedAt: time.Now(),
	}
}

func stored(t *testing.T, repo *session.EntRepository) map[string]domain.AnalyticsData {
	t.Helper()
	rows, err := repo.ListAnalytics(context.Background(), 0)
	require.NoError(t, err)
	byID := make(map[string]domain.AnalyticsData, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	return byID
}

func fixtures() []domain.AnalyticsData {
	return []domain.AnalyticsData{
		record("flag", "deploy --password "+fakePassword, "deploy", fakePassword, "ran deploy --password "+fakePassword),
		record("key", "tool "+fakeKey, "tool", fakeKey, ""),
		record("env", "PGPASSWORD="+fakePassword+" psql -h db", "psql", "", ""),
		record("cut", "echo "+strings.Repeat("x", 200), "echo", fakeKey, ""),
		record("clean", "git status", "git", "status", "read only"),
	}
}

func TestRun_should_ChangeNothingAndPrintOnlyCounts_When_ApplyIsNotSet(t *testing.T) {
	t.Parallel()
	path, repo := newDB(t, fixtures()...)
	before := stored(t, repo)
	var out bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path}, &out, io.Discard))

	assert.Equal(t, before, stored(t, repo))
	assert.Contains(t, out.String(), "Records scanned: 5")
	assert.Contains(t, out.String(), "Records needing redaction: 4")
	assert.NotContains(t, out.String(), fakePassword)
	assert.NotContains(t, out.String(), fakeKey)
}

func TestRun_should_RedactEveryFieldOnce_When_ApplyIsSet(t *testing.T) {
	t.Parallel()
	path, repo := newDB(t, fixtures()...)
	before := stored(t, repo)
	var first, second bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, &first, io.Discard))
	after := stored(t, repo)
	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, &second, io.Discard))

	for id, r := range after {
		text := strings.Join([]string{r.CommandPreview, r.CommandProgram, r.CommandSubcategory, r.Reason, r.Alternative}, "\n")
		assert.NotContains(t, text, fakePassword[:7], id)
		assert.NotContains(t, text, fakeKey[:8], id)
	}
	assert.Equal(t, "psql", after["env"].CommandProgram)
	assert.Contains(t, after["env"].CommandPreview, "psql -h db")
	assert.Equal(t, before["clean"], after["clean"])
	assert.Equal(t, before["cut"].CommandPreview, after["cut"].CommandPreview)
	assert.Contains(t, first.String(), "Records redacted: 4")
	assert.Contains(t, second.String(), "Records redacted: 0")
	assert.Equal(t, after, stored(t, repo))
}

// The first connection stays open, as a server's would, so closing the tool's does not drop the WAL.
func TestRun_should_LeaveNoSecretInTheFiles_When_Applied(t *testing.T) {
	t.Parallel()
	// Long enough to spill into overflow pages, which are freed when the text shrinks.
	long := strings.Repeat("x ", 4000) + strings.Repeat(" "+fakeKey, 400)
	path, _ := newDB(t, append(fixtures(), record("long", long, "tool", "", ""))...)

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))

	files, err := filepath.Glob(path + "*")
	require.NoError(t, err)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), fakePassword, filepath.Base(f))
		assert.NotContains(t, string(raw), fakeKey, filepath.Base(f))
	}
}

func TestRun_should_RedactAllRows_When_TheyExceedOneBatch(t *testing.T) {
	t.Parallel()
	rows := make([]domain.AnalyticsData, 0, 1200)
	for i := range 1200 {
		rows = append(rows, record(fmt.Sprintf("row-%d", i), "tool "+fakeKey, "tool", "", ""))
	}
	path, _ := newDB(t, rows...)
	var out bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, &out, io.Discard))

	assert.Contains(t, out.String(), "Records scanned: 1200")
	assert.Contains(t, out.String(), "Records redacted: 1200")
}

func TestRun_should_NotCreateADatabase_When_ThePathIsMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "absent.db")

	err := run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard)

	require.Error(t, err)
	assert.NoFileExists(t, path)
}

// Sets the environment, so it cannot be parallel.
func TestDefaultDBPath_should_FollowTheConfigDir_When_TheTestDirIsSet(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)

	path, err := defaultDBPath()

	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "sessions.db"), path)
}

func TestRun_should_NotFailEitherSide_When_TheDatabaseIsBeingWritten(t *testing.T) {
	t.Parallel()
	rows := make([]domain.AnalyticsData, 0, 1200)
	for i := range 1200 {
		rows = append(rows, record(fmt.Sprintf("old-%d", i), "tool "+fakeKey, "tool", "", ""))
	}
	path, server := newDB(t, rows...)
	written := make(chan error, 1)
	go func() {
		var err error
		for i := range 100 {
			err = errors.Join(err, server.RecordAnalytics(context.Background(), record(fmt.Sprintf("new-%d", i), "ls", "ls", "", "")))
		}
		written <- err
	}()

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))

	require.NoError(t, <-written)
	assert.Len(t, stored(t, server), 1300)
}

func TestRun_should_WarnAboutTheFiles_When_AReaderHoldsThem(t *testing.T) {
	t.Parallel()
	path, _ := newDB(t, fixtures()...)
	holdReadTx(t, path)
	var out bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, &out, io.Discard))

	assert.Contains(t, out.String(), "Records redacted: 4")
	assert.Contains(t, out.String(), "database file and its -wal file may still hold old text")
}

func TestRun_should_Fail_When_AReaderStopsTheVacuumFromReachingTheFile(t *testing.T) {
	t.Parallel()
	path, _ := newDB(t, fixtures()...)
	holdReadTx(t, path)

	err := run(context.Background(), []string{"--db", path, "--apply", "--vacuum"}, io.Discard, io.Discard)

	require.ErrorContains(t, err, "may still hold old text")
	require.ErrorContains(t, err, "run again")
}

// holdReadTx keeps a read transaction open, which blocks a WAL truncation.
func holdReadTx(t *testing.T, path string) {
	t.Helper()
	reader, err := sql.Open("sqlite", path) //nolint:norawdb a plain reader of the test's own database
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close() })
	tx, err := reader.Begin()
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	var n int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM classification_analytics").Scan(&n))
}

func TestRun_should_BlankAParsedSecret_When_ItsContextWasCutFromThePreview(t *testing.T) {
	t.Parallel()
	command := "deploy --tag=" + strings.Repeat("a", 200) + " --password " + fakePassword
	info := classifier.ParseBashCommand(command)
	require.Equal(t, fakePassword, info.Subcommand, "the parser must put the secret in the subcommand")
	path, repo := newDB(t,
		record("cut", command[:200], info.Program, info.Subcommand, ""),
		// A known tool name is safe even when the cut preview does not show it.
		record("known", "X="+strings.Repeat("a", 198), "git", "", ""))
	var out bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, &out, io.Discard))

	after := stored(t, repo)
	assert.Empty(t, after["cut"].CommandSubcategory)
	assert.Equal(t, "deploy", after["cut"].CommandProgram)
	assert.Equal(t, "git", after["known"].CommandProgram)
	assert.Contains(t, out.String(), "cut preview could not vouch for: 1")
}

func TestRun_should_KeepASplitSubcommand_When_AnotherPartOfTheCommandIsRedacted(t *testing.T) {
	t.Parallel()
	command := "PGPASSWORD=" + fakePassword + " kubectl get -n prod pods " + strings.Repeat("x", 300)
	info := classifier.ParseBashCommand(command)
	require.Equal(t, "get prod", info.Subcommand)
	path, repo := newDB(t, record("split", command[:200], info.Program, info.Subcommand, ""))

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))

	after := stored(t, repo)["split"]
	assert.NotContains(t, after.CommandPreview, fakePassword)
	assert.Equal(t, "kubectl", after.CommandProgram)
	assert.Equal(t, "get prod", after.CommandSubcategory)
}

// One redaction pass over this text leaves something a second pass still changes.
func TestRun_should_FindNothingToDo_When_RunAgainOnTextNeedingTwoPasses(t *testing.T) {
	t.Parallel()
	const twoPass = "=&passwd:'&'."
	once := secretscan.RedactForModel(twoPass)
	require.NotEqual(t, once, secretscan.RedactForModel(once), "the input no longer needs two passes")
	path, _ := newDB(t, record("twice", "ls", "ls", "", twoPass))
	var out bytes.Buffer

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))
	require.NoError(t, run(context.Background(), []string{"--db", path}, &out, io.Discard))

	assert.Contains(t, out.String(), "Records needing redaction: 0")
}

func TestRun_should_CountOnlyStoredBatches_When_ALaterBatchFails(t *testing.T) {
	t.Parallel()
	rows := make([]domain.AnalyticsData, 0, 1200)
	for i := range 1200 {
		rows = append(rows, record(fmt.Sprintf("row-%d", i), "tool "+fakeKey, "tool", "", ""))
	}
	path, _ := newDB(t, rows...)
	execSQL(t, path, "CREATE TRIGGER boom BEFORE UPDATE ON classification_analytics "+
		"WHEN old.analytics_id = 'row-700' BEGIN SELECT RAISE(ABORT, 'boom'); END")
	var out bytes.Buffer

	err := run(context.Background(), []string{"--db", path, "--apply"}, &out, io.Discard)

	require.ErrorContains(t, err, "boom")
	assert.Contains(t, out.String(), "Records scanned: 500")
	assert.Contains(t, out.String(), "Records redacted: 500")
}

func execSQL(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path) //nolint:norawdb the test's own database
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	for _, s := range statements {
		_, err := db.Exec(s)
		require.NoError(t, err)
	}
}

func fileContains(t *testing.T, path, text string) bool {
	t.Helper()
	files, err := filepath.Glob(path + "*")
	require.NoError(t, err)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		if strings.Contains(string(raw), text) {
			return true
		}
	}
	return false
}

func TestRun_should_RemoveTextFromFreePages_When_VacuumIsSet(t *testing.T) {
	t.Parallel()
	path, repo := newDB(t, fixtures()...)
	require.NoError(t, repo.Close())
	// A copy freed before the tool ran, as retention deletes leave behind.
	execSQL(t, path, "PRAGMA secure_delete=OFF", "CREATE TABLE stale(v TEXT)",
		"INSERT INTO stale VALUES (hex(zeroblob(8000)) || 'stale-marker-value' || hex(zeroblob(8000)))", "DROP TABLE stale")
	require.True(t, fileContains(t, path, "stale-marker-value"))

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))
	require.True(t, fileContains(t, path, "stale-marker-value"), "the fixture must survive a plain apply")
	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply", "--vacuum"}, io.Discard, io.Discard))

	assert.False(t, fileContains(t, path, "stale-marker-value"))
}

func TestRun_should_RefuseToVacuumAndChangeNothing_When_TheServerLockIsHeld(t *testing.T) {
	t.Parallel()
	path, repo := newDB(t, fixtures()...)
	before := stored(t, repo)
	lock, err := config.AcquireInstanceLock(filepath.Dir(path), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Unlock() })

	err = run(context.Background(), []string{"--db", path, "--apply", "--vacuum"}, io.Discard, io.Discard)

	require.ErrorContains(t, err, "server appears to be using")
	assert.Equal(t, before, stored(t, repo))
}

func TestRun_should_RejectVacuum_When_ApplyIsNotSet(t *testing.T) {
	t.Parallel()
	err := run(context.Background(), []string{"--vacuum", "--db", "unused"}, io.Discard, io.Discard)

	require.ErrorContains(t, err, "needs --apply")
}

func TestRun_should_LeaveTheFileByteForByte_When_DryRunning(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"wal", "delete"} {
		path, repo := newDB(t, fixtures()...)
		require.NoError(t, repo.Close())
		execSQL(t, path, "PRAGMA journal_mode="+mode)
		before, err := os.ReadFile(path)
		require.NoError(t, err)
		var out bytes.Buffer

		require.NoError(t, run(context.Background(), []string{"--db", path}, &out, io.Discard), mode)

		after, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(before, after), "%s: the dry run wrote to the database", mode)
		assert.Contains(t, out.String(), "Records needing redaction: 4", mode)
	}
}

func TestRun_should_RedactToTheEnd_When_ACutPreviewStopsInsideASecret(t *testing.T) {
	t.Parallel()
	const secret = "Zq7made9up"
	pad := func(head string) string {
		return head + secret + strings.Repeat(" z", (200-len(head)-len(secret))/2+1)
	}
	rows := make([]domain.AnalyticsData, 0, 4)
	for i, head := range []string{
		`login --password "`,
		`PASSWORD='`,
		`curl -d '{"password": "`,
	} {
		rows = append(rows, record(fmt.Sprintf("quote-%d", i), pad(head)[:200], "login", "", ""))
	}
	url := "psql --note " + strings.Repeat("a", 200-len("psql --note  postgres://u:")-len(secret)) + " postgres://u:" + secret
	require.Len(t, url, 200)
	rows = append(rows, record("url", url, "psql", "", ""))
	path, repo := newDB(t, rows...)

	require.NoError(t, run(context.Background(), []string{"--db", path, "--apply"}, io.Discard, io.Discard))

	for id, r := range stored(t, repo) {
		assert.NotContains(t, r.CommandPreview, secret, id)
		assert.Contains(t, r.CommandPreview, "[redacted]", id)
	}
}

func TestRun_should_UseTheRealDirectorysLock_When_TheDatabaseIsGivenAsASymlink(t *testing.T) {
	t.Parallel()
	path, repo := newDB(t, fixtures()...)
	before := stored(t, repo)
	link := filepath.Join(t.TempDir(), "linked.db")
	require.NoError(t, os.Symlink(path, link))
	lock, err := config.AcquireInstanceLock(filepath.Dir(path), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Unlock() })

	err = run(context.Background(), []string{"--db", link, "--apply", "--vacuum"}, io.Discard, io.Discard)

	require.ErrorContains(t, err, "server appears to be using")
	assert.Equal(t, before, stored(t, repo))
}

func TestRun_should_PrintNoCounts_When_TheDryRunFails(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "other.db")
	execSQL(t, path, "CREATE TABLE unrelated(v TEXT)")
	var out bytes.Buffer

	err := run(context.Background(), []string{"--db", path}, &out, io.Discard)

	require.ErrorContains(t, err, "dry run failed")
	assert.NotContains(t, out.String(), "Records")
	assert.NotContains(t, out.String(), "nothing was changed")
}
