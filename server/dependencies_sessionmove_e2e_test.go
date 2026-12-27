package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/sessionmoverpc"
	"github.com/tstapler/stapler-squad/server/tlscert"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/git/backend/cli"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/peertrust"
	"github.com/tstapler/stapler-squad/session/sessionmove"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// The end-to-end move test wires two in-process "hosts" through the production adapters:
// RegisterSessionMove (real route handlers, signed requests, peer-trust gate, pinned TLS and the
// real endpoint resolver), liveMoveSource/liveMoveTarget/liveMoveQuiescer/liveMoveCode, and
// movegit over real git repositories sharing one local bare remote. Only the process side is
// faked: the pane, the live instance record and the target's session store.

const (
	e2eUUID   = "7f3c2a10-1111-4222-8333-944455556666"
	e2eBranch = "claudesquad/fix-login"
	e2eConv   = "c0ffee00-1111-4222-8333-944455556666"
)

func e2eGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:norawexec,norawgitcli // test fixture, short-lived
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// e2eLiveInstance is the source's live-instance record.
type e2eLiveInstance struct {
	mu       sync.Mutex
	snap     domain.InstanceSnapshot
	archived *time.Time
	convID   string
}

func (i *e2eLiveInstance) Snapshot() *domain.InstanceSnapshot {
	i.mu.Lock()
	defer i.mu.Unlock()
	s := i.snap
	s.ArchivedAt = i.archived
	return &s
}

func (i *e2eLiveInstance) ArchiveWithStop(t time.Time) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.archived = &t
	return nil
}

func (i *e2eLiveInstance) SetArchivedAt(t *time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.archived = t
}

func (i *e2eLiveInstance) GetClaudeSession() *domain.ClaudeSessionData {
	return &domain.ClaudeSessionData{ConversationUUID: i.convID}
}

// idlePane is the shared fake pane reporting an idle session.
type idlePane struct{ fakePane }

func (*idlePane) Busy(movespec.SessionUUID) (bool, []string) { return false, nil }

// e2eTargetHost is the target's session store: it records what the move asks of it.
type e2eTargetHost struct {
	mu      sync.Mutex
	created []sessionmove.ImportedSession
	started []movespec.SessionUUID
}

func (h *e2eTargetHost) Exists(u movespec.SessionUUID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.created {
		if c.Projection.SessionUUID == u {
			return true
		}
	}
	return false
}

func (h *e2eTargetHost) Create(_ context.Context, in sessionmove.ImportedSession) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.created = append(h.created, in)
	return nil
}

func (h *e2eTargetHost) Delete(context.Context, movespec.SessionUUID) error { return nil }

func (h *e2eTargetHost) StartMoved(_ context.Context, u movespec.SessionUUID, _ sessionmove.StartContext) (movespec.TranscriptMode, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started = append(h.started, u)
	return movespec.TranscriptResumed, nil
}

func (h *e2eTargetHost) ProgramInstalled(movespec.ProgramKind) bool { return true }

func (h *e2eTargetHost) RepoKnown(req sessionmove.PrepareRequest) bool {
	return req.RepoOwner == "acme" && req.RepoName == "widgets"
}

func firstTombstone(p []sessionmove.TombstonePort) sessionmove.TombstonePort {
	if len(p) == 0 {
		return nil
	}
	return p[0]
}

// processStartedAnHourAgo reports the first reading (the route's process start) an hour back and
// real time afterwards, so signed requests do not predate the in-process "boot" by sub-second skew.
func processStartedAnHourAgo() func() time.Time {
	var first sync.Once
	return func() time.Time {
		t := time.Now()
		first.Do(func() { t = t.Add(-time.Hour) })
		return t
	}
}

type e2eHost struct {
	id       movespec.HostID
	identity hostclaim.HostIdentity
	registry *hostclaim.HostRegistry
	dir      string
	moves    *movestore.Moves
	svc      *sessionmove.Service
	srv      *httptest.Server
	pin      string
	trust    *peertrust.Store
	peerAddr string // the other in-process host's TLS listener; set by e2ePair before any dial
	archived []string
	mu       sync.Mutex
}

func newE2EHost(t *testing.T, claudeProjects string, live *e2eLiveInstance, pane *idlePane, target moveTargetHost, srcDir func(movespec.SessionUUID) (string, bool), worktreeFor func(sessionmove.FetchRequest) (string, string, error), tomb ...sessionmove.TombstonePort) *e2eHost {
	t.Helper()
	h := &e2eHost{dir: t.TempDir()}
	var err error
	h.identity, err = hostclaim.LoadOrCreateHostIdentity(h.dir)
	require.NoError(t, err)
	h.id = movespec.HostID(h.identity.ID.String())
	h.registry, err = hostclaim.NewHostRegistry(h.dir, time.Hour)
	require.NoError(t, err)
	repo := session.NewTestEntRepository(t)
	h.moves = movestore.New(repo.Client, movestore.Ports{ArchiveSessionTx: func(_ context.Context, _ *ent.Tx, uuid string, _ time.Time) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.archived = append(h.archived, uuid)
		return nil
	}})
	git := &movegit.Git{Backend: cli.New(tmux.LocalRunner{}), Scanner: secretFileScanner{}}
	quiescer := liveMoveQuiescer{
		Pane: pane, Committer: git,
		Dir: srcDir,
		Transcript: func(movespec.SessionUUID) string {
			return filepath.Join(h.dir, "conversation.jsonl")
		},
	}
	source := liveMoveSource{
		Lookup: func(uuid string) (moveLiveInstance, bool) { return live, uuid == e2eUUID },
		Q:      quiescer,
		Revive: func(context.Context, movespec.SessionUUID) error { return nil },
	}
	tgt := liveMoveTarget{Host: target, Transcripts: claudeTranscriptPlacer{ProjectsDir: claudeProjects}}
	code := liveMoveCode{
		Ops: git, SourceDir: srcDir,
		MoveDir:     func(_ context.Context, _ movespec.MoveID) (string, bool) { return srcDir(e2eUUID) },
		TargetPaths: worktreeFor,
	}
	mux := http.NewServeMux()
	h.svc, err = RegisterSessionMove(mux, SessionMoveConfig{
		ConfigDir: h.dir, Identity: h.identity, Registry: h.registry, Moves: h.moves,
		Session: newMoveSessionPort(source, tgt), Code: code, Flags: moveFlagsFake{on: true},
		Transports: []sessionmove.CodeTransport{peerBundleTransport{packSides{Ops: git, SourceDir: srcDir, TargetPaths: worktreeFor}}},
		Tomb:       firstTombstone(tomb),
		Now:        processStartedAnHourAgo(),
		// Every advertised address lands on the other in-process host's TLS listener.
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, h.peerAddr)
		},
	})
	require.NoError(t, err)
	h.srv = httptest.NewUnstartedServer(mux)
	h.srv.StartTLS()
	t.Cleanup(h.srv.Close)
	cert := h.srv.TLS.Certificates[0]
	h.pin, err = tlscert.LeafSPKIPin(cert)
	require.NoError(t, err)
	h.trust, err = peertrust.NewStore(h.dir)
	require.NoError(t, err)
	return h
}

// e2ePair enrols each host in the other's registry and approves it in the other's trust store
// with the pin it actually serves, as a successful pairing does.
func e2ePair(t *testing.T, a, b *e2eHost) {
	t.Helper()
	a.peerAddr, b.peerAddr = b.srv.Listener.Addr().String(), a.srv.Listener.Addr().String()
	now := time.Now()
	for _, p := range []struct{ from, to *e2eHost }{{a, b}, {b, a}} {
		_, ok, err := p.to.registry.Advertise(hostclaim.BuildAdvertisement(p.from.identity, []string{"203.0.113.9:8444"}, now))
		require.NoError(t, err)
		require.True(t, ok)
		_, err = p.to.trust.ApprovePaired(peertrust.ObserveInput{HostID: string(p.from.id), PublicKey: p.from.identity.PublicKey, TLSPin: p.from.pin}, now)
		require.NoError(t, err)
	}
}

type e2eRig struct {
	origin, claudeProjects string
	a, b                   *e2eHost
	live                   *e2eLiveInstance
	pane                   *idlePane
	target                 *e2eTargetHost
	worktreeA, worktreeB   string
}

func newE2ERig(t *testing.T) *e2eRig {
	t.Helper()
	r := &e2eRig{claudeProjects: t.TempDir(), target: &e2eTargetHost{}, pane: &idlePane{}}
	base := t.TempDir()
	r.origin = filepath.Join(base, "origin.git")
	e2eGit(t, base, "init", "--bare", "-q", r.origin)

	// Host A's clone, pushed to the shared remote, with the session branch checked out and a
	// dirty file the quiesce commit must carry.
	r.worktreeA = filepath.Join(base, "a-clone")
	require.NoError(t, os.MkdirAll(r.worktreeA, 0o700))
	e2eGit(t, r.worktreeA, "init", "-q", "-b", "main")
	e2eGit(t, r.worktreeA, "config", "user.email", "t@example.com")
	e2eGit(t, r.worktreeA, "config", "user.name", "t")
	e2eGit(t, r.worktreeA, "remote", "add", "origin", "file://"+r.origin)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "README"), []byte("base\n"), 0o600))
	e2eGit(t, r.worktreeA, "add", "README")
	e2eGit(t, r.worktreeA, "commit", "-q", "-m", "base")
	e2eGit(t, r.worktreeA, "push", "-q", "origin", "main")
	e2eGit(t, r.worktreeA, "checkout", "-q", "-b", e2eBranch)
	require.NoError(t, os.WriteFile(filepath.Join(r.worktreeA, "work.txt"), []byte("unsaved agent work\n"), 0o600))

	// Host B's clone of the same remote; the moved branch lands in a worktree beside it.
	bClone := filepath.Join(base, "b-clone")
	e2eGit(t, base, "clone", "-q", "file://"+r.origin, bClone)
	r.worktreeB = filepath.Join(base, "b-worktree")

	r.live = &e2eLiveInstance{convID: e2eConv, snap: domain.InstanceSnapshot{
		UUID: e2eUUID, Title: "fix-login", Branch: e2eBranch, Path: r.worktreeA, Program: "claude",
		SessionType: domain.SessionTypeNewWorktree, CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		GitHub: domain.GitHubIntegration{GitHubOwner: "acme", GitHubRepo: "widgets"},
	}}

	srcDir := func(movespec.SessionUUID) (string, bool) { return r.worktreeA, true }
	toB := func(sessionmove.FetchRequest) (string, string, error) { return bClone, r.worktreeB, nil }
	r.a = newE2EHost(t, t.TempDir(), r.live, r.pane, &e2eTargetHost{}, srcDir, toB)
	r.b = newE2EHost(t, r.claudeProjects, r.live, &idlePane{}, r.target, srcDir, toB)
	require.NoError(t, os.WriteFile(filepath.Join(r.a.dir, "conversation.jsonl"), []byte(`{"type":"user"}`+"\n"), 0o600))
	e2ePair(t, r.a, r.b)
	return r
}

func TestSessionMove_should_MoveEndToEnd_When_BothHostsShareALocalBareRemote(t *testing.T) {
	t.Parallel()
	r := newE2ERig(t)
	rpc := sessionmoverpc.New()
	rpc.Bind(r.a.svc, r.a.moves)
	ctx := context.Background()

	check, err := rpc.CheckSessionMove(ctx, connect.NewRequest(&sessionv1.CheckSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.b.id)}))
	require.NoError(t, err)
	require.True(t, check.Msg.Ok, "preflight must pass over the real routes, trust gate and pinned TLS: %+v", check.Msg.Checks)

	started, err := rpc.StartSessionMove(ctx, connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.b.id)}))
	require.NoError(t, err)
	assert.Empty(t, started.Msg.Status.LastError, "a clean move reports no error")

	rec, err := r.a.moves.GetMove(ctx, movespec.MoveID(started.Msg.Status.MoveId))
	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), rec.Phase)
	assert.True(t, rec.Terminal)

	// The quiesce commit carried the dirty file through the shared remote into B's worktree.
	tip := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")
	assert.Equal(t, tip, e2eGit(t, r.worktreeB, "rev-parse", "HEAD"))
	body, err := os.ReadFile(filepath.Join(r.worktreeB, "work.txt"))
	require.NoError(t, err)
	assert.Equal(t, "unsaved agent work\n", string(body))
	assert.Equal(t, e2eBranch, e2eGit(t, r.worktreeB, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.Empty(t, e2eGit(t, r.origin, "for-each-ref", "refs/ssq/"), "the move ref is cleaned from the shared remote")

	// The target imported an inert record, placed the transcript and started the session once.
	require.Len(t, r.target.created, 1)
	assert.Equal(t, r.worktreeB, r.target.created[0].WorktreePath)
	assert.Equal(t, []movespec.SessionUUID{e2eUUID}, r.target.started)
	placed, err := filepath.Glob(filepath.Join(r.claudeProjects, "*", e2eConv+".jsonl"))
	require.NoError(t, err)
	assert.Len(t, placed, 1, "the Claude transcript is placed where the target resumes it from")

	// The source fenced: stopped, archived, and no longer the owner.
	assert.Contains(t, r.pane.calls, "stop")
	assert.NotNil(t, r.live.Snapshot().ArchivedAt)
	own, err := r.a.moves.GetOwnership(ctx, e2eUUID)
	require.NoError(t, err)
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, own.State)
	assert.Equal(t, r.b.id, own.OwnerHostID)
	dstOwn, err := r.b.moves.GetOwnership(ctx, e2eUUID)
	require.NoError(t, err)
	assert.Equal(t, movespec.OwnershipOwned, dstOwn.State)
	assert.Equal(t, r.b.id, dstOwn.OwnerHostID)
}

func TestSessionMove_should_RefuseCleanlyBeforeContactingTheTarget_When_TheSessionIsADirectorySession(t *testing.T) {
	t.Parallel()
	r := newE2ERig(t)
	r.live.snap.Branch = ""
	r.live.snap.SessionType = domain.SessionTypeDirectory
	rpc := sessionmoverpc.New()
	rpc.Bind(r.a.svc, r.a.moves)

	check, err := rpc.CheckSessionMove(context.Background(), connect.NewRequest(&sessionv1.CheckSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.b.id)}))

	require.NoError(t, err, "a refusal is an answer, not a transport error")
	assert.False(t, check.Msg.Ok)
	var ids []string
	for _, c := range check.Msg.Checks {
		if c.Blocking && c.Status == sessionmove.CheckFail {
			ids = append(ids, c.Id)
		}
	}
	assert.Equal(t, []string{sessionmove.CheckBranchPresent}, ids)
	assert.Zero(t, len(r.target.created))
}

func TestSessionMove_should_ReportTheFailingStep_When_ThePeerPinNoLongerMatches(t *testing.T) {
	t.Parallel()
	r := newE2ERig(t)
	// Re-pair B with a key that is not the one B serves: the pinned dial must fail closed.
	_, err := r.a.trust.ApprovePaired(peertrust.ObserveInput{HostID: string(r.b.id), PublicKey: r.b.identity.PublicKey, TLSPin: strings.Repeat("0", 64)}, time.Now())
	require.NoError(t, err)
	rpc := sessionmoverpc.New()
	rpc.Bind(r.a.svc, r.a.moves)

	resp, err := rpc.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: e2eUUID, TargetHostId: string(r.b.id)}))

	require.NoError(t, err, "the move id exists, so the status is returned")
	assert.NotEmpty(t, resp.Msg.Status.LastError, "a failed move must say why")
	assert.Equal(t, "PREPARING", resp.Msg.Status.LastErrorStep)
	assert.False(t, resp.Msg.Status.Terminal && resp.Msg.Status.Phase == string(movespec.PhaseFinalized))
}

// TestSessionMove_should_MoveWithoutAnyRemote_When_PeerBundleTransportIsChosen is the credential-less
// workspace case: the shared remote no longer exists, so only the peer channel can carry the code.
func TestSessionMove_should_MoveWithoutAnyRemote_When_PeerBundleTransportIsChosen(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{sessionmove.TransportPeerBundle, sessionmove.TransportAuto} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			r := newE2ERig(t)
			require.NoError(t, os.RemoveAll(r.origin), "the target and source can no longer reach any remote")
			rpc := sessionmoverpc.New()
			rpc.Bind(r.a.svc, r.a.moves)
			ctx := context.Background()

			started, err := rpc.StartSessionMove(ctx, connect.NewRequest(&sessionv1.StartSessionMoveRequest{
				SessionUuid: e2eUUID, TargetHostId: string(r.b.id), CodeTransport: transport,
			}))
			require.NoError(t, err)
			assert.Empty(t, started.Msg.Status.LastError)

			rec, err := r.a.moves.GetMove(ctx, movespec.MoveID(started.Msg.Status.MoveId))
			require.NoError(t, err)
			assert.Equal(t, string(movespec.PhaseFinalized), rec.Phase)
			tip := e2eGit(t, r.worktreeA, "rev-parse", "HEAD")
			assert.Equal(t, tip, e2eGit(t, r.worktreeB, "rev-parse", "HEAD"), "the signed-manifest tip is what the target checked out")
			body, err := os.ReadFile(filepath.Join(r.worktreeB, "work.txt"))
			require.NoError(t, err)
			assert.Equal(t, "unsaved agent work\n", string(body), "the quiesce commit travelled in the pack")
			assert.Empty(t, e2eGit(t, r.worktreeB, "status", "--porcelain"))
			assert.Equal(t, []movespec.SessionUUID{e2eUUID}, r.target.started)
		})
	}
}

func TestSessionMove_should_RefuseUnknownCodeTransportBeforeAnyStateChange(t *testing.T) {
	t.Parallel()
	r := newE2ERig(t)
	rpc := sessionmoverpc.New()
	rpc.Bind(r.a.svc, r.a.moves)

	_, err := rpc.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{
		SessionUuid: e2eUUID, TargetHostId: string(r.b.id), CodeTransport: "carrier-pigeon",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
