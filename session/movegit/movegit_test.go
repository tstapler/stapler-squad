package movegit

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/git/backend/cli"
	"github.com/tstapler/stapler-squad/session/tmux"
)

const (
	testMoveID = movespec.MoveID("01J5ZZZZZZZZZZZZZZZZZZZZZZ")
	secretText = "FAKE-SECRET-TOKEN-0000"
)

// markerScanner flags any file containing secretText and reports paths only.
type markerScanner struct{ calls int }

func (m *markerScanner) ScanFiles(_ context.Context, root string, rel []string) ([]string, error) {
	m.calls++
	var flagged []string
	for _, p := range rel {
		raw, err := os.ReadFile(filepath.Join(root, p))
		if err == nil && strings.Contains(string(raw), secretText) {
			flagged = append(flagged, p)
		}
	}
	return flagged, nil
}

type rig struct {
	base, origin, work string
	tipA, tipB         backend.CommitSHA
	scanner            *markerScanner
	g                  *Git
}

func rawGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return string(out)
}

func newRig(t *testing.T, branch string) *rig {
	t.Helper()
	base := t.TempDir()
	origin := filepath.Join(base, "origin.git")
	work := filepath.Join(base, "work")
	require.NoError(t, os.MkdirAll(work, 0o700))
	rawGit(t, base, "init", "--bare", "-q", origin)
	rawGit(t, work, "init", "-q", "-b", branch)
	rawGit(t, work, "config", "user.email", "t@example.com")
	rawGit(t, work, "config", "user.name", "t")
	rawGit(t, work, "remote", "add", "origin", origin)
	commit := func(name string) backend.CommitSHA {
		require.NoError(t, os.WriteFile(filepath.Join(work, name), []byte(name), 0o600))
		rawGit(t, work, "add", name)
		rawGit(t, work, "commit", "-q", "-m", name)
		return backend.CommitSHA(strings.TrimSpace(rawGit(t, work, "rev-parse", "HEAD")))
	}
	r := &rig{base: base, origin: origin, work: work, scanner: &markerScanner{}}
	r.tipA, r.tipB = commit("a"), commit("b")
	r.g = &Git{Backend: cli.New(tmux.LocalRunner{}), Scanner: r.scanner}
	return r
}

func (r *rig) write(t *testing.T, name, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(r.work, name), []byte(body), 0o600))
}

func (r *rig) remoteRefs(t *testing.T) string {
	t.Helper()
	out, err := safeexec.CommandContext(context.Background(), "git", "-C", r.origin, "for-each-ref", "refs/ssq/").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func check(t *testing.T, rep PreflightReport, name string) Check {
	t.Helper()
	c, ok := rep.Find(name)
	require.True(t, ok, "check %s missing", name)
	return c
}

func TestPreflight_should_RefuseDefaultBranch_When_BranchIsMain(t *testing.T) {
	t.Parallel()
	r := newRig(t, "main")
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "main", ProbeID: "p1"})
	require.NoError(t, err)
	c := check(t, rep, CheckDefaultBranch)
	require.Equal(t, ResultFail, c.Result)
	require.True(t, rep.Blocked())
}

func TestPreflight_should_PassAndLeaveNoProbeRef_When_RemoteAcceptsMoveRefs(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p1"})
	require.NoError(t, err)
	require.False(t, rep.Blocked(), "%+v", rep)
	require.Equal(t, ResultPass, check(t, rep, CheckCreateMoveRef).Result)
	require.Empty(t, r.remoteRefs(t), "probe ref must be deleted")
}

func TestPreflight_should_BlockWithNamedFix_When_OriginRejectsMoveRefs(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	hook := filepath.Join(r.origin, "hooks", "pre-receive")
	script := "#!/bin/sh\nwhile read old new ref; do case \"$ref\" in refs/ssq/*) echo denied >&2; exit 1;; esac; done\n"
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o700))
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p2"})
	require.NoError(t, err)
	c := check(t, rep, CheckCreateMoveRef)
	require.Equal(t, ResultFail, c.Result)
	require.True(t, c.Blocking)
	require.Equal(t, "Allow this host to create refs under refs/ssq/moves/ on origin, then Re-run", c.FixHint)
	require.True(t, rep.Blocked())
}

func TestPreflight_should_Block_When_UntrackedFileHoldsSecret(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	r.write(t, "scratch-creds.txt", secretText)
	r.write(t, "a", "tracked change, clean")
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p3"})
	require.NoError(t, err)
	c := check(t, rep, CheckSecretInCommit)
	require.Equal(t, ResultFail, c.Result)
	require.Equal(t, []string{"scratch-creds.txt"}, c.Names, "path only, never content")
	require.NotContains(t, strings.Join(c.Names, ","), secretText)
}

func TestPreflight_should_WarnAndRecordOverride_When_AllowSecretsSet(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	r.write(t, "scratch-creds.txt", secretText)
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p4", AllowSecrets: true})
	require.NoError(t, err)
	require.Equal(t, ResultWarn, check(t, rep, CheckSecretInCommit).Result)
	require.True(t, rep.AllowSecretsOverride)
	require.False(t, rep.Blocked())
}

func TestPreflight_should_ScanOnlyTheCommitSet_When_IgnoredEnvHoldsSecret(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	r.write(t, ".gitignore", ".env\n")
	rawGit(t, r.work, "add", ".gitignore")
	rawGit(t, r.work, "commit", "-q", "-m", "ignore")
	r.write(t, ".env", secretText)
	r.write(t, "a", "tracked modification")
	r.g.Ignored = func(context.Context, string) ([]string, error) { return []string{".env"}, nil }
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p5"})
	require.NoError(t, err)
	require.Equal(t, ResultPass, check(t, rep, CheckSecretInCommit).Result, "ignored files are outside the commit set")
	ig := check(t, rep, CheckIgnoredFiles)
	require.Equal(t, ResultWarn, ig.Result)
	require.Equal(t, []string{".env"}, ig.Names)
}

func TestPreflight_should_CapIgnoredNamesAtTwenty_And_BlockOnUnpushedSubmodule(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	many := make([]string, 30)
	for i := range many {
		many[i] = "ignored-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	r.g.Ignored = func(context.Context, string) ([]string, error) { return many, nil }
	r.g.Submodules = func(context.Context, string) (bool, bool, error) { return true, true, nil }
	rep, err := r.g.Preflight(context.Background(), PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p6"})
	require.NoError(t, err)
	require.Len(t, check(t, rep, CheckIgnoredFiles).Names, 20)
	require.Equal(t, ResultFail, check(t, rep, CheckSubmodule).Result)
	require.True(t, rep.Blocked())
}

func TestCommitDirty_should_AbortBeforeStaging_When_SecretAppearsAfterPreflight(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()
	rep, err := r.g.Preflight(ctx, PreflightInput{Dir: r.work, Branch: "claudesquad/fix", ProbeID: "p7"})
	require.NoError(t, err)
	require.False(t, rep.Blocked())

	r.write(t, "late-secret.txt", secretText)
	head := strings.TrimSpace(rawGit(t, r.work, "rev-parse", "HEAD"))
	_, err = r.g.CommitDirty(ctx, CommitInput{Dir: r.work, Message: "ssq move"})
	require.ErrorIs(t, err, ErrSecretInCommitSet)
	require.Equal(t, head, strings.TrimSpace(rawGit(t, r.work, "rev-parse", "HEAD")), "nothing committed")
	require.Empty(t, strings.TrimSpace(rawGit(t, r.work, "diff", "--cached", "--name-only")), "nothing staged")
	require.Empty(t, r.remoteRefs(t))
}

func TestCommitDirty_should_CommitUntrackedAndTracked_When_SetIsClean(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()
	clean, err := r.g.CommitDirty(ctx, CommitInput{Dir: r.work, Message: "noop"})
	require.NoError(t, err)
	require.False(t, clean.Committed)
	require.Equal(t, r.tipB, clean.Tip)

	r.write(t, "new.txt", "hello")
	r.write(t, "a", "changed")
	res, err := r.g.CommitDirty(ctx, CommitInput{Dir: r.work, Message: "ssq move"})
	require.NoError(t, err)
	require.True(t, res.Committed)
	require.NotEqual(t, r.tipB, res.Tip)
	require.Empty(t, strings.TrimSpace(rawGit(t, r.work, "status", "--porcelain")))
}

// targetClone returns a fresh clone of origin with no local session branch.
func targetClone(t *testing.T, r *rig) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "clone")
	rawGit(t, filepath.Dir(target), "clone", "-q", r.origin, target)
	rawGit(t, target, "config", "user.email", "t@example.com")
	rawGit(t, target, "config", "user.name", "t")
	return target
}

func TestPublishAndFetch_should_CheckOutTipInNewWorktree_When_TargetHasNoBranch(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()
	ref, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	require.Equal(t, backend.RefName("refs/ssq/moves/"+string(testMoveID)), ref)
	_, err = r.g.PublishRef(ctx, r.work, testMoveID, r.tipA)
	require.ErrorContains(t, err, "already exists", "a different tip under the same move id is refused")

	target := targetClone(t, r)
	wt := filepath.Join(t.TempDir(), "wt")
	in := FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB}
	require.NoError(t, r.g.FetchIntoWorktree(ctx, in))
	require.Equal(t, string(r.tipB), strings.TrimSpace(rawGit(t, wt, "rev-parse", "HEAD")))
	require.Empty(t, strings.TrimSpace(rawGit(t, wt, "status", "--porcelain")), "clean after checkout")

	require.NoError(t, r.g.CleanupRef(ctx, r.work, testMoveID))
	require.Empty(t, r.remoteRefs(t))
	require.NoError(t, r.g.CleanupRef(ctx, r.work, testMoveID), "idempotent")
}

func TestFetchIntoWorktree_should_RemoveWorktreeAndFail_When_ManifestTipDiffers(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	target := targetClone(t, r)
	wt := filepath.Join(t.TempDir(), "wt")
	err = r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipA})
	require.ErrorIs(t, err, ErrTipMismatch)
	require.NoDirExists(t, wt)
}

func TestFetchIntoWorktree_should_ReuseOrFastForward_When_LocalBranchIsAncestorAndRefuseDiverged(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)

	// Stale local branch at tipA (an ancestor): fast-forwarded.
	target := targetClone(t, r)
	rawGit(t, target, "branch", "claudesquad/fix", string(r.tipA))
	wt := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB}))
	require.Equal(t, string(r.tipB), strings.TrimSpace(rawGit(t, wt, "rev-parse", "HEAD")))

	// Local branch already at the tip: reused, no fetch needed.
	target2 := targetClone(t, r)
	rawGit(t, target2, "branch", "claudesquad/fix", string(r.tipB))
	wt2 := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: target2, WorktreePath: wt2, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB}))

	// Diverged local branch: refused, no worktree.
	target3 := targetClone(t, r)
	rawGit(t, target3, "checkout", "-q", "-b", "claudesquad/fix", string(r.tipA))
	require.NoError(t, os.WriteFile(filepath.Join(target3, "z"), []byte("z"), 0o600))
	rawGit(t, target3, "add", "z")
	rawGit(t, target3, "commit", "-q", "-m", "diverge")
	rawGit(t, target3, "checkout", "-q", "--detach", string(r.tipB))
	wt3 := filepath.Join(t.TempDir(), "wt")
	err = r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: target3, WorktreePath: wt3, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB})
	require.ErrorIs(t, err, ErrStaleTipDiverged)
	require.NoDirExists(t, wt3)
}

func TestFetchIntoWorktree_should_RejectUnsafeBranch(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	err := r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: r.work, WorktreePath: t.TempDir(), Branch: "-x", MoveID: testMoveID, Tip: r.tipA})
	require.ErrorIs(t, err, movespec.ErrInvalidBranch)
}

// hangingRemoteURL serves a remote that accepts the connection and never answers, standing in
// for a credential helper that waits for a browser login.
func hangingRemoteURL(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	go func() {
		for {
			c, err := lis.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
		}
	}()
	return "http://" + lis.Addr().String() + "/x.git"
}

// within runs f and fails the test, instead of hanging it, when f outlives d.
func within(t *testing.T, d time.Duration, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("call did not return within %s", d)
		return nil
	}
}

func TestPublishRef_should_FailWithinRemoteTimeout_When_RemoteNeverAnswers(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	rawGit(t, r.work, "remote", "set-url", "origin", hangingRemoteURL(t))
	r.g.RemoteTimeout = 500 * time.Millisecond

	err := within(t, 15*time.Second, func() error {
		_, err := r.g.PublishRef(context.Background(), r.work, testMoveID, r.tipB)
		return err
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestFetchIntoWorktree_should_ReportTimeoutNotDivergence_When_RemoteNeverAnswers(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	_, err := r.g.PublishRef(context.Background(), r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	target := targetClone(t, r)
	rawGit(t, target, "branch", "claudesquad/fix", string(r.tipA))
	rawGit(t, target, "remote", "set-url", "origin", hangingRemoteURL(t))
	r.g.RemoteTimeout = 500 * time.Millisecond

	err = within(t, 15*time.Second, func() error {
		return r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: filepath.Join(t.TempDir(), "wt"), Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB})
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, ErrStaleTipDiverged)
}

// spendBudgetAfterCreate lets a create-only push land, then blocks until the caller's budget is
// spent; a delete is forwarded and its context state recorded.
type spendBudgetAfterCreate struct {
	backend.Backend
	creates, deletes int
	deleteCtxErr     error
}

func (h *spendBudgetAfterCreate) Push(ctx context.Context, loc backend.RepoLocation, req backend.PushRequest) error {
	if req.Delete {
		h.deletes++
		h.deleteCtxErr = ctx.Err()
		return h.Backend.Push(ctx, loc, req)
	}
	h.creates++
	// Unbounded so the push always lands before the budget lapses (a killed local git can leave
	// its receive-pack child to land the ref later, which would race the assertion).
	if err := h.Backend.Push(context.WithoutCancel(ctx), loc, req); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

// The probe's budget can be spent by the time it is deleted; the delete must still run.
func TestPreflightCreateMoveRef_should_DeleteProbe_When_ProbeBudgetIsSpent(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	r.g.RemoteTimeout = 10 * time.Second // the pre-push git calls took over 2s on a loaded CI runner, so the create was never reached; the hook waits out this budget
	hook := &spendBudgetAfterCreate{Backend: r.g.Backend}
	r.g.Backend = hook

	_ = r.g.checkCreateMoveRef(context.Background(), PreflightInput{Dir: r.work, ProbeID: "p1"})

	require.Equal(t, 1, hook.creates, "the create push must have been reached")
	require.Equal(t, 1, hook.deletes, "the probe delete push must have run")
	require.NoError(t, hook.deleteCtxErr)
	require.Empty(t, strings.TrimSpace(rawGit(t, r.origin, "for-each-ref", "refs/ssq/moves/")), "probe ref leaked")
}
