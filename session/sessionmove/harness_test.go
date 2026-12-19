package sessionmove

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
	"github.com/tstapler/stapler-squad/session/movestore"
)

const (
	testUUID   = "7f3c2a10-1111-4222-8333-944455556666"
	testBranch = "claudesquad/fix-login"
	testTip    = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
)

type fakeFlags struct{ on bool }

func (f *fakeFlags) SessionMoveEnabled() bool      { return f.on }
func (f *fakeFlags) PeerWriteChannelEnabled() bool { return f.on }

// allowGate trusts every enrolled sender; trust itself is covered by session/peertrust tests.
type allowGate struct{ allow bool }

func (g allowGate) AllowAcceptFrom(hostclaim.HostID) (bool, string) {
	if g.allow {
		return true, ""
	}
	return false, "untrusted"
}

// callLog is a goroutine-safe ordered record of port calls.
type callLog struct {
	mu    sync.Mutex
	calls []string
}

func (c *callLog) add(format string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, fmt.Sprintf(format, a...))
}

func (c *callLog) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func (c *callLog) count(prefix string) int {
	n := 0
	for _, s := range c.all() {
		if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}

// fakeSession implements SessionPort for one host.
type fakeSession struct {
	log *callLog

	mu         sync.Mutex
	info       SessionInfo
	quiesce    QuiesceResult
	quiesceErr error
	paneAlive  bool
	checks     []Check
	imported   map[movespec.SessionUUID]ImportedSession
	importedTx map[movespec.SessionUUID]string // transcript content captured at import
	activateFn func(*movespec.ActivationToken) (string, error)
	fenceErr   error
	onQuiesce  func() // runs inside Quiesce, e.g. to cancel the caller's context
	createErr  error  // CreateImported fails with it, after the code was fetched
}

func newFakeSession(log *callLog) *fakeSession {
	return &fakeSession{log: log, imported: map[movespec.SessionUUID]ImportedSession{}, importedTx: map[movespec.SessionUUID]string{}}
}

func (f *fakeSession) Snapshot(context.Context, movespec.SessionUUID) (SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.info, nil
}

func (f *fakeSession) Quiesce(_ context.Context, uuid movespec.SessionUUID, interrupt bool) (QuiesceResult, error) {
	f.log.add("quiesce %s interrupt=%v", uuid, interrupt)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onQuiesce != nil {
		f.onQuiesce()
	}
	return f.quiesce, f.quiesceErr
}

func (f *fakeSession) ResumeAfterAbort(_ context.Context, uuid movespec.SessionUUID) error {
	f.log.add("resume-after-abort %s", uuid)
	return nil
}

func (f *fakeSession) PaneAlive(_ context.Context, uuid movespec.SessionUUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log.add("pane-alive %s -> %v", uuid, f.paneAlive)
	return f.paneAlive, nil
}

func (f *fakeSession) FenceLocal(_ context.Context, uuid movespec.SessionUUID, _ time.Time) error {
	f.log.add("fence-local %s", uuid)
	return f.fenceErr
}

func (f *fakeSession) UnfenceLocal(_ context.Context, uuid movespec.SessionUUID) error {
	f.log.add("unfence-local %s", uuid)
	return nil
}

func (f *fakeSession) RestoreOwned(_ context.Context, uuid movespec.SessionUUID) error {
	f.log.add("restore-owned %s", uuid)
	return nil
}

func (f *fakeSession) PreflightTarget(context.Context, PrepareRequest) []Check {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Check{{ID: "claude_present", Status: CheckPass}}, f.checks...)
}

func (f *fakeSession) CreateImported(_ context.Context, in ImportedSession) (movespec.TranscriptMode, error) {
	f.log.add("create-imported %s worktree=%s", in.Projection.SessionUUID, in.WorktreePath)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return "", f.createErr
	}
	f.imported[in.Projection.SessionUUID] = in
	if in.TranscriptPath != "" {
		raw, err := os.ReadFile(in.TranscriptPath)
		if err != nil {
			return "", err
		}
		f.importedTx[in.Projection.SessionUUID] = string(raw)
		return movespec.TranscriptResumed, nil
	}
	return movespec.TranscriptSummaryFallback, nil
}

func (f *fakeSession) DeleteImported(_ context.Context, uuid movespec.SessionUUID) error {
	f.log.add("delete-imported %s", uuid)
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.imported, uuid)
	return nil
}

func (f *fakeSession) Activate(_ context.Context, token *movespec.ActivationToken, sc StartContext) (string, error) {
	if err := token.Require(); err != nil {
		return "", err
	}
	f.log.add("activate %s epoch=%d", sc.MoveID, sc.Epoch)
	f.mu.Lock()
	fn := f.activateFn
	f.mu.Unlock()
	if fn != nil {
		return fn(token)
	}
	return "resumed", nil
}

// sharedRemote stands in for the git remote both hosts can reach.
type sharedRemote struct {
	mu   sync.Mutex
	refs map[movespec.MoveID]string
}

// fakeCode implements CodePort over a sharedRemote.
type fakeCode struct {
	log       *callLog
	remote    *sharedRemote
	root      string
	fetchErr  error
	fetchHook func() // runs inside FetchIntoWorktree, e.g. to make it slow
	pubErr    error

	cleanMu    sync.Mutex
	cleanupErr error
}

func (c *fakeCode) setCleanupErr(err error) {
	c.cleanMu.Lock()
	defer c.cleanMu.Unlock()
	c.cleanupErr = err
}

func (c *fakeCode) PublishRef(_ context.Context, id movespec.MoveID, _ movespec.SessionUUID, tip string) error {
	c.log.add("publish-ref %s", id)
	if c.pubErr != nil {
		return c.pubErr
	}
	c.remote.mu.Lock()
	defer c.remote.mu.Unlock()
	if _, exists := c.remote.refs[id]; exists {
		return errors.New("ref exists")
	}
	c.remote.refs[id] = tip
	return nil
}

func (c *fakeCode) FetchIntoWorktree(_ context.Context, req FetchRequest) (string, error) {
	c.log.add("fetch %s", req.MoveID)
	if c.fetchHook != nil {
		c.fetchHook()
	}
	if c.fetchErr != nil {
		return "", c.fetchErr
	}
	if req.PackPath != "" {
		raw, err := os.ReadFile(req.PackPath)
		if err != nil || string(raw) != "PACK:"+req.Tip {
			return "", fmt.Errorf("staged pack %q does not carry tip %q (%v)", raw, req.Tip, err)
		}
		c.log.add("fetch-pack %s", req.MoveID)
		dir := filepath.Join(c.root, "wt-"+string(req.SessionUUID))
		return dir, os.MkdirAll(dir, 0o700)
	}
	c.remote.mu.Lock()
	tip, ok := c.remote.refs[req.MoveID]
	c.remote.mu.Unlock()
	if !ok || tip != req.Tip {
		return "", fmt.Errorf("remote tip %q is not %q", tip, req.Tip)
	}
	dir := filepath.Join(c.root, "wt-"+string(req.SessionUUID))
	return dir, os.MkdirAll(dir, 0o700)
}

func (c *fakeCode) DiscardFetched(_ context.Context, uuid movespec.SessionUUID, _ movespec.MoveID) error {
	c.log.add("discard-fetched %s", uuid)
	return nil
}

func (c *fakeCode) CleanupRef(_ context.Context, id movespec.MoveID) error {
	c.log.add("cleanup-ref %s", id)
	c.cleanMu.Lock()
	err := c.cleanupErr
	c.cleanMu.Unlock()
	if err != nil {
		return err
	}
	c.remote.mu.Lock()
	defer c.remote.mu.Unlock()
	delete(c.remote.refs, id)
	return nil
}

// host is one in-process instance.
type host struct {
	name     string
	id       movespec.HostID
	identity hostclaim.HostIdentity
	registry *hostclaim.HostRegistry
	store    *movestore.Moves
	fp       *movestore.Failpoints
	archived *callLog
	session  *fakeSession
	code     *fakeCode
	log      *callLog
	svc      *Service
	flags    *fakeFlags
}

func newHost(t *testing.T, name string, remote *sharedRemote) *host {
	t.Helper()
	dir := t.TempDir()
	identity, err := hostclaim.LoadOrCreateHostIdentity(dir)
	require.NoError(t, err)
	reg, err := hostclaim.NewHostRegistry(dir, time.Hour)
	require.NoError(t, err)
	log := &callLog{}
	arch := &callLog{}
	fp := &movestore.Failpoints{}
	store := movestore.New(entdbtest.NewClient(t), movestore.Ports{
		ArchiveSessionTx: func(_ context.Context, _ *ent.Tx, uuid string, _ time.Time) error {
			arch.add("archive %s", uuid)
			return nil
		},
	})
	store.SetFailpoints(fp)
	staging := filepath.Join(dir, "staging")
	require.NoError(t, os.MkdirAll(staging, 0o700))
	h := &host{
		name: name, id: movespec.HostID(identity.ID.String()), identity: identity, registry: reg, store: store,
		fp: fp, archived: arch, session: newFakeSession(log), log: log, flags: &fakeFlags{on: true},
		code: &fakeCode{log: log, remote: remote, root: dir},
	}
	h.svc = &Service{
		Self: h.id, Identity: identity, Store: store, Session: h.session, Code: h.code,
		Keys: RegistryKeys{Registry: reg}, Flags: h.flags, StagingDir: staging,
	}
	return h
}

func (h *host) seedSession(t *testing.T, transcript []byte) {
	t.Helper()
	h.session.info = SessionInfo{
		Projection: movespec.InstanceProjection{
			SessionUUID: testUUID, Title: "fix-login", Branch: testBranch, ProgramKind: movespec.ProgramClaude,
			CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		},
		RepoOwner: "acme", RepoName: "widgets",
	}
	q := QuiesceResult{TipSHA: testTip, PaneDeadVerified: true}
	if transcript != nil {
		p := filepath.Join(t.TempDir(), "conv.jsonl")
		require.NoError(t, os.WriteFile(p, transcript, 0o600))
		q.TranscriptPath = p
	}
	h.session.quiesce = q
}

// pair enrolls each host in the other's registry, as pairing would.
func pair(t *testing.T, a, b *host) {
	t.Helper()
	at := time.Now()
	for _, p := range []struct{ from, to *host }{{a, b}, {b, a}} {
		_, accepted, err := p.to.registry.Advertise(hostclaim.BuildAdvertisement(p.from.identity, []string{"203.0.113.9:8444"}, at))
		require.NoError(t, err)
		require.True(t, accepted)
	}
}

// serve exposes target's move endpoints over TLS and points source's client at them.
func serve(t *testing.T, source, target *host, gate hostclaim.TrustGate) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	RegisterRoutes(mux, HandlerDeps{
		Svc: target.svc, Identity: target.identity, Registry: target.registry, Gate: gate,
		ProcessStart: time.Now().Add(-time.Hour),
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	source.svc.Peers = &HTTPClient{
		Identity: source.identity,
		Resolve: func(context.Context, movespec.HostID) (PeerEndpoint, error) {
			return PeerEndpoint{BaseURL: srv.URL, HTTP: srv.Client(), PublicKey: target.identity.PublicKey}, nil
		},
	}
	return srv
}

// movePair builds source A and target B wired over HTTP with a trusted gate.
func movePair(t *testing.T, transcript []byte) (a, b *host) {
	t.Helper()
	remote := &sharedRemote{refs: map[movespec.MoveID]string{}}
	a, b = newHost(t, "A", remote), newHost(t, "B", remote)
	pair(t, a, b)
	serve(t, a, b, allowGate{allow: true})
	a.seedSession(t, transcript)
	return a, b
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func mustMove(t *testing.T, h *host, id movespec.MoveID) movespec.MoveRecord {
	t.Helper()
	rec, err := h.store.GetMove(context.Background(), id)
	require.NoError(t, err)
	return rec
}

func mustOwnership(t *testing.T, h *host) movespec.OwnershipRecord {
	t.Helper()
	own, err := h.store.GetOwnership(context.Background(), testUUID)
	require.NoError(t, err)
	return own
}

func (r *sharedRemote) has(id movespec.MoveID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.refs[id]
	return ok
}
