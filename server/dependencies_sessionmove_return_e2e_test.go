package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/sessionmoverpc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend/cli"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/movetranscript"
	"github.com/tstapler/stapler-squad/session/sessionmove"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// These tests move a session out to B and back to A, where A still holds the archived copy the
// first move left (ADR-003, plan Story 8.13). Both hosts are real routes, real git and real
// transcript files; only the process side is faked, as in the one-way end-to-end test. Nothing
// here sleeps or reads the clock, so the runs are deterministic.

const (
	returnTranscriptA = `{"type":"user"}` + "\n"
	returnTranscriptB = returnTranscriptA + `{"type":"assistant"}` + "\n"
)

// e2eRevivalHost is host A as the target of the return move: the archived instance it kept.
type e2eRevivalHost struct {
	*e2eTargetHost
	held      *e2eLiveInstance
	worktree  string
	mu        sync.Mutex
	revivedAs []movespec.TranscriptMode
	deleted   int
}

// Delete records the call: a refused revival must never delete the held copy.
func (h *e2eRevivalHost) Delete(context.Context, movespec.SessionUUID) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.deleted++
	return nil
}

func (h *e2eRevivalHost) Exists(u movespec.SessionUUID) bool {
	return u == e2eUUID || h.e2eTargetHost.Exists(u)
}

func (h *e2eRevivalHost) Holds(movespec.SessionUUID) (string, bool, bool) {
	snap := h.held.Snapshot()
	return snap.Title, snap.ArchivedAt != nil, true
}

func (h *e2eRevivalHost) Dir(movespec.SessionUUID) (string, bool) { return h.worktree, true }

func (h *e2eRevivalHost) ConversationID(movespec.SessionUUID) string { return h.held.convID }

func (h *e2eRevivalHost) TargetPaths(sessionmove.FetchRequest) (string, string, error) {
	return h.worktree, "", nil
}

func (h *e2eRevivalHost) NoteRevived(_ movespec.SessionUUID, mode movespec.TranscriptMode) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.revivedAs = append(h.revivedAs, mode)
}

func (h *e2eRevivalHost) ForgetRevived(movespec.SessionUUID) {}

type returnRig struct {
	origin, projectsA, projectsB string
	worktreeA, worktreeB, bClone string
	a, b                         *e2eHost
	liveA, liveB                 *e2eLiveInstance
	tA                           *e2eRevivalHost
	tB                           *e2eTargetHost
	revival                      *liveMoveRevival
	revivalDir                   string
}

func (r *returnRig) transcriptA() string {
	return filepath.Join(r.projectsA, movetranscript.ProjectDirName(r.worktreeA), e2eConv+".jsonl")
}

func newReturnRig(t *testing.T) *returnRig {
	t.Helper()
	base := t.TempDir()
	r := &returnRig{
		projectsA: filepath.Join(t.TempDir(), "projects"), projectsB: filepath.Join(t.TempDir(), "projects"),
		revivalDir: t.TempDir(), tB: &e2eTargetHost{},
	}
	r.origin = filepath.Join(base, "origin.git")
	e2eGit(t, base, "init", "--bare", "-q", r.origin)

	r.worktreeA = filepath.Join(base, "a-clone")
	require.NoError(t, os.MkdirAll(r.worktreeA, 0o700))
	e2eGit(t, r.worktreeA, "init", "-q", "-b", "main")
	for _, kv := range [][2]string{{"user.email", "t@example.com"}, {"user.name", "t"}} {
		e2eGit(t, r.worktreeA, "config", kv[0], kv[1])
	}
	e2eGit(t, r.worktreeA, "remote", "add", "origin", "file://"+r.origin)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "README"), []byte("base\n"), 0o600))
	e2eGit(t, r.worktreeA, "add", "README")
	e2eGit(t, r.worktreeA, "commit", "-q", "-m", "base")
	e2eGit(t, r.worktreeA, "push", "-q", "origin", "main")
	e2eGit(t, r.worktreeA, "checkout", "-q", "-b", e2eBranch)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "work.txt"), []byte("unsaved agent work\n"), 0o600))

	bClone := filepath.Join(base, "b-clone")
	r.bClone = bClone
	e2eGit(t, base, "clone", "-q", "file://"+r.origin, bClone)
	for _, kv := range [][2]string{{"user.email", "t@example.com"}, {"user.name", "t"}} {
		e2eGit(t, bClone, "config", kv[0], kv[1])
	}
	r.worktreeB = filepath.Join(base, "b-worktree")

	snap := func(path string) domain.InstanceSnapshot {
		return domain.InstanceSnapshot{
			UUID: e2eUUID, Title: "fix-login", Branch: e2eBranch, Path: path, Program: "claude",
			SessionType: domain.SessionTypeNewWorktree, CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
			GitHub: domain.GitHubIntegration{GitHubOwner: "acme", GitHubRepo: "widgets"},
		}
	}
	r.liveA = &e2eLiveInstance{convID: e2eConv, snap: snap(r.worktreeA)}
	r.liveB = &e2eLiveInstance{convID: e2eConv, snap: snap(r.worktreeB)}
	r.tA = &e2eRevivalHost{e2eTargetHost: &e2eTargetHost{}, held: r.liveA, worktree: r.worktreeA}

	// A's transcript for the session, as the first run left it, where Claude resumes it from.
	require.NoError(t, os.MkdirAll(filepath.Dir(r.transcriptA()), 0o700))
	require.NoError(t, os.WriteFile(r.transcriptA(), []byte(returnTranscriptA), 0o600))

	git := &movegit.Git{Backend: cli.New(tmux.LocalRunner{}), Scanner: secretFileScanner{}}
	r.revival = &liveMoveRevival{Host: r.tA, Git: git, Transcripts: claudeTranscriptPlacer{ProjectsDir: r.projectsA}, StateDir: r.revivalDir}
	srcA := func(movespec.SessionUUID) (string, bool) { return r.worktreeA, true }
	srcB := func(movespec.SessionUUID) (string, bool) { return r.worktreeB, true }
	toB := func(sessionmove.FetchRequest) (string, string, error) { return bClone, r.worktreeB, nil }
	toA := func(sessionmove.FetchRequest) (string, string, error) { return r.worktreeA, r.worktreeA, nil }
	r.a = newE2EHost(t, r.projectsA, r.liveA, &idlePane{}, r.tA, srcA, toA, r.revival)
	r.b = newE2EHost(t, r.projectsB, r.liveB, &idlePane{}, r.tB, srcB, toB)
	require.NoError(t, os.WriteFile(filepath.Join(r.a.dir, "conversation.jsonl"), []byte(returnTranscriptA), 0o600))
	e2ePair(t, r.a, r.b)
	return r
}

func (r *returnRig) rpc(h *e2eHost) *sessionmoverpc.Service {
	svc := sessionmoverpc.New()
	svc.Bind(h.svc, h.moves)
	return svc
}

// moveOut runs the first move, A to B, and returns after it finalized.
func (r *returnRig) moveOut(t *testing.T) {
	t.Helper()
	resp, err := r.rpc(r.a).StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.b.id)}))
	require.NoError(t, err)
	require.Empty(t, resp.Msg.Status.LastError)
	require.True(t, resp.Msg.Status.Terminal)
}

// workOnB is what happens on B before the session returns: a commit, a dirty file the quiesce
// commit carries, and two more transcript lines.
func (r *returnRig) workOnB(t *testing.T) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeB, "b-commit.txt"), []byte("committed on B\n"), 0o600))
	e2eGit(t, r.worktreeB, "add", "b-commit.txt")
	e2eGit(t, r.worktreeB, "commit", "-q", "-m", "work on B")
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeB, "b-dirty.txt"), []byte("dirty on B\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(r.b.dir, "conversation.jsonl"), []byte(returnTranscriptB), 0o600))
}

func (r *returnRig) check(t *testing.T) *sessionv1.CheckSessionMoveResponse {
	t.Helper()
	resp, err := r.rpc(r.b).CheckSessionMove(context.Background(), connect.NewRequest(&sessionv1.CheckSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.a.id)}))
	require.NoError(t, err)
	return resp.Msg
}

func (r *returnRig) moveBack(t *testing.T) *sessionv1.SessionMoveStatus {
	t.Helper()
	resp, err := r.rpc(r.b).StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.a.id)}))
	require.NoError(t, err)
	return resp.Msg.Status
}

func blockingFailures(c *sessionv1.CheckSessionMoveResponse) []string {
	var ids []string
	for _, ch := range c.Checks {
		if ch.Blocking && ch.Status == sessionmove.CheckFail {
			ids = append(ids, ch.Id)
		}
	}
	return ids
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

func TestSessionMove_should_ReviveTheArchivedCopyInPlace_When_TheSessionMovesOutAndBack(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	ctx := context.Background()
	r.moveOut(t)
	tipAfterOut := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")
	require.NotNil(t, r.liveA.Snapshot().ArchivedAt, "A keeps the archived copy")
	r.workOnB(t)

	check := r.check(t)
	require.True(t, check.Ok, "the return move passes preflight: %+v", check.Checks)

	status := r.moveBack(t)

	assert.Empty(t, status.LastError)
	assert.Equal(t, string(movespec.PhaseFinalized), status.Phase)
	// The worktree A kept moved forward to B's tip in place and still carries B's quiesce commit.
	tipB := e2eGit(t, r.worktreeB, "rev-parse", "HEAD")
	assert.NotEqual(t, tipAfterOut, tipB, "work happened on B")
	assert.Equal(t, tipB, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"))
	assert.Equal(t, e2eBranch, e2eGit(t, r.worktreeA, "rev-parse", "--abbrev-ref", "HEAD"), "re-attached to the session branch")
	assert.Equal(t, "committed on B\n", readFile(t, filepath.Join(r.worktreeA, "b-commit.txt")))
	assert.Equal(t, "dirty on B\n", readFile(t, filepath.Join(r.worktreeA, "b-dirty.txt")))
	// The transcript was replaced, and the kept-aside old one is gone after activation.
	assert.Equal(t, returnTranscriptB, readFile(t, r.transcriptA()))
	assert.NoFileExists(t, r.transcriptA()+".orig")
	assert.NoFileExists(t, filepath.Join(r.revivalDir, e2eUUID+".json"), "the revival marker is cleared")
	// One record, started once, never created again.
	assert.Empty(t, r.tA.created, "the archived record is updated in place, not duplicated")
	assert.Equal(t, []movespec.SessionUUID{e2eUUID}, r.tA.started)
	assert.Equal(t, []movespec.TranscriptMode{movespec.TranscriptResumed}, r.tA.revivedAs)
	// Ownership: the newer epoch wins on A, the fence moved to B, and the hold is gone.
	own, err := r.a.moves.GetOwnership(ctx, e2eUUID)
	require.NoError(t, err)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
	assert.Equal(t, r.a.id, own.OwnerHostID)
	assert.Equal(t, movespec.Epoch(2), own.Epoch)
	assert.Empty(t, own.RetentionHold)
	srcOwn, err := r.b.moves.GetOwnership(ctx, e2eUUID)
	require.NoError(t, err)
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, srcOwn.State)
	assert.Equal(t, r.a.id, srcOwn.OwnerHostID)
	assert.NotNil(t, r.liveB.Snapshot().ArchivedAt, "B fenced its own copy")
}

func TestSessionMove_should_RestoreTheOldCopy_When_TheReturnMoveAbortsAfterTheRevival(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	ctx := context.Background()
	r.moveOut(t)
	tipAfterOut := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")
	r.workOnB(t)
	fp := &movestore.Failpoints{}
	fp.Set(movestore.FPFenceBeforeArchive, errors.New("injected: commit point failed"))
	r.b.moves.SetFailpoints(fp)

	status := r.moveBack(t)

	assert.NotEmpty(t, status.LastError, "the move says it did not finish")
	assert.NotEqual(t, string(movespec.PhaseFinalized), status.Phase)
	// A's worktree, branch and transcript are exactly what they were before the move started.
	assert.Equal(t, tipAfterOut, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"))
	assert.Equal(t, tipAfterOut, e2eGit(t, r.worktreeA, "rev-parse", "refs/heads/"+e2eBranch), "the branch is back too")
	assert.Equal(t, e2eBranch, e2eGit(t, r.worktreeA, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.Empty(t, e2eGit(t, r.worktreeA, "status", "--porcelain"))
	assert.NoFileExists(t, filepath.Join(r.worktreeA, "b-commit.txt"))
	assert.Equal(t, returnTranscriptA, readFile(t, r.transcriptA()), "the old transcript is restored")
	assert.NoFileExists(t, r.transcriptA()+".orig")
	assert.NoFileExists(t, filepath.Join(r.revivalDir, e2eUUID+".json"))
	// A is still a tombstone: archived, never started, ownership and hold as the first move left them.
	assert.NotNil(t, r.liveA.Snapshot().ArchivedAt)
	assert.Empty(t, r.tA.started)
	own, err := r.a.moves.GetOwnership(ctx, e2eUUID)
	require.NoError(t, err)
	assert.Contains(t, []movespec.OwnershipState{movespec.OwnershipMoved, movespec.OwnershipFencedAwaitingActivation}, own.State)
	assert.Equal(t, r.b.id, own.MovedToHostID)
	assert.Equal(t, movespec.Epoch(1), own.Epoch)
	assert.Equal(t, movespec.RetentionHoldMovedTombstone, own.RetentionHold)
	// B was never fenced: the session is live there again.
	assert.Nil(t, r.liveB.Snapshot().ArchivedAt)
}

func TestSessionMove_should_RefuseBeforeTheFence_When_TheArchivedCopyHasLocalCommits(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	r.moveOut(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "local-only.txt"), []byte("x\n"), 0o600))
	e2eGit(t, r.worktreeA, "add", "local-only.txt")
	e2eGit(t, r.worktreeA, "commit", "-q", "-m", "local only")
	localTip := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")
	r.workOnB(t)

	status := r.moveBack(t)

	assert.Contains(t, status.LastError, "diverged")
	assert.Equal(t, localTip, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"), "the diverged copy is not touched")
	assert.Equal(t, returnTranscriptA, readFile(t, r.transcriptA()), "the transcript swap is undone with the rest")
	assert.NoFileExists(t, r.transcriptA()+".orig")
	assert.Nil(t, r.liveB.Snapshot().ArchivedAt, "B was never fenced")
	assert.Empty(t, r.tA.started)
	assert.Zero(t, r.tA.deleted, "a refused revival never deletes the held copy")
	assert.DirExists(t, r.worktreeA)
}

func TestSessionMove_should_RefuseBeforeTheFence_When_TheOldTranscriptIsNotAPrefix(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	r.moveOut(t)
	r.workOnB(t)
	require.NoError(t, os.WriteFile(r.transcriptA(), []byte(`{"type":"user","edited":"locally"}`+"\n"), 0o600))
	tipA := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")

	status := r.moveBack(t)

	assert.Contains(t, status.LastError, "not a prefix")
	assert.Equal(t, tipA, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"), "the worktree never moved")
	assert.Equal(t, `{"type":"user","edited":"locally"}`+"\n", readFile(t, r.transcriptA()))
	assert.Nil(t, r.liveB.Snapshot().ArchivedAt)
	assert.Zero(t, r.tA.deleted, "a refused revival never deletes the held copy")
	assert.DirExists(t, r.worktreeA)
}

func TestSessionMove_should_NotReviveTheCopy_When_ItWasFencedByAMoveToAnotherHost(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	r.moveOut(t)
	r.workOnB(t)
	// A's tombstone now says the session went to a third host, so B's move is not the chain's return.
	require.NoError(t, r.a.moves.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: e2eUUID, OwnerHostID: "host-z", Epoch: 1, State: movespec.OwnershipMoved, MovedToHostID: "host-z",
		RetentionHold: movespec.RetentionHoldMovedTombstone, UpdatedAt: time.Now(),
	}))
	tipA := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")

	check := r.check(t)

	assert.False(t, check.Ok)
	assert.Equal(t, []string{sessionmove.CheckSessionAbsent}, blockingFailures(check))
	assert.Equal(t, tipA, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"))
	assert.Empty(t, r.tA.started)
}

func TestSessionMove_should_NotReviveTheCopy_When_TheUserArchivedItWithNoMoveRecord(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	// No move ever happened: A's session was archived by hand, so A has no ownership row for it.
	require.NoError(t, r.liveA.ArchiveWithStop(time.Now()))
	e2eGit(t, r.bClone, "worktree", "add", "-q", "-b", e2eBranch, r.worktreeB, "origin/main")
	require.NoError(t, os.WriteFile(filepath.Join(r.b.dir, "conversation.jsonl"), []byte(returnTranscriptB), 0o600))
	tipA := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")

	check := r.check(t)

	assert.False(t, check.Ok)
	assert.Equal(t, []string{sessionmove.CheckSessionAbsent}, blockingFailures(check))
	assert.Equal(t, tipA, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"))
	assert.Equal(t, returnTranscriptA, readFile(t, r.transcriptA()))
	assert.Empty(t, r.tA.started)
}

func TestSessionMove_should_RefuseTheMoveWithAFix_When_TheArchivedWorktreeHasUncommittedChanges(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	r.moveOut(t)
	r.workOnB(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "wip.txt"), []byte("hand edit\n"), 0o600))

	check := r.check(t)

	assert.False(t, check.Ok)
	assert.Equal(t, []string{checkStaleWorktreeClean}, blockingFailures(check))
	assert.FileExists(t, filepath.Join(r.worktreeA, "wip.txt"), "preflight changes nothing")
}

func TestSessionMove_should_NotTouchTheCopy_When_ItIsLiveEvenWithTheSendersTombstoneOnRecord(t *testing.T) {
	t.Parallel()
	r := newReturnRig(t)
	r.moveOut(t)
	r.workOnB(t)
	r.liveA.SetArchivedAt(nil) // someone made the copy live again: it is a running session, not a tombstone
	tipA := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")

	check := r.check(t)

	assert.False(t, check.Ok)
	assert.Equal(t, []string{sessionmove.CheckSessionAbsent}, blockingFailures(check))
	assert.Equal(t, tipA, e2eGit(t, r.worktreeA, "rev-parse", "HEAD"))
}
