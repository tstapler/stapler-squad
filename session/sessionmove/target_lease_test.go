package sessionmove

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// fakeClock is a settable Service.Now.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Now().UTC().Truncate(time.Second)} }

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// tunnelPeer is a PeerClient whose upload and abort calls fail while the "tunnel" is down.
type tunnelPeer struct {
	PeerClient
	down   atomic.Bool
	aborts atomic.Int32
	// abortErr, when set, is what Abort returns while the tunnel is down.
	abortErr error
}

func (p *tunnelPeer) Upload(ctx context.Context, to movespec.HostID, id movespec.MoveID, b io.ReaderAt, size int64) error {
	if p.down.Load() {
		return errors.New("tunnel down")
	}
	return p.PeerClient.Upload(ctx, to, id, b, size)
}

func (p *tunnelPeer) Abort(ctx context.Context, to movespec.HostID, req AbortRequest) (AbortResponse, error) {
	if p.down.Load() {
		if p.abortErr != nil {
			return AbortResponse{}, p.abortErr
		}
		return AbortResponse{}, errors.New("tunnel down")
	}
	p.aborts.Add(1)
	return p.PeerClient.Abort(ctx, to, req)
}

// initialLease is the deadline a fresh Prepare gets: it covers the source's pre-upload work.
const initialLease = 2 * DefaultTargetLease

func leaseHost(t *testing.T) (a, b *host, clock *fakeClock) {
	t.Helper()
	a, b = movePair(t, nil)
	clock = newFakeClock()
	b.svc.Now = clock.now
	return a, b, clock
}

func prepareOn(t *testing.T, a, b *host, epoch movespec.Epoch) movespec.MoveID {
	t.Helper()
	id := mintID(t, a)
	_, err := b.svc.Prepare(context.Background(), a.id, prepareRequestFor(id, a.session.info, epoch, false))
	require.NoError(t, err)
	return id
}

func sendChunk(t *testing.T, b *host, from movespec.HostID, id movespec.MoveID, offset int64, data string) {
	t.Helper()
	sum := sha256.Sum256([]byte(data))
	_, err := b.svc.UploadChunk(context.Background(), from, id, offset, hex.EncodeToString(sum[:]), strings.NewReader(data))
	require.NoError(t, err)
}

func runReconciler(t *testing.T, h *host) []Finding {
	t.Helper()
	fs, err := Reconciler{Svc: h.svc, Inv: fakeInventory{}}.Run(context.Background())
	require.NoError(t, err)
	return fs
}

func TestPrepare_should_GiveTheTargetRecordALease(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	rec := mustMove(t, b, id)
	require.NotNil(t, rec.DeadlineAt)
	assert.Equal(t, clock.now().Add(initialLease), *rec.DeadlineAt)
}

func TestReconcile_should_AbortAndCleanTargetMove_When_LeaseLapsedWithoutProgress(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	require.NoError(t, os.MkdirAll(b.svc.stagingFor(id), 0o700))

	assert.Empty(t, runReconciler(t, b), "a live lease is left alone")
	clock.advance(initialLease + time.Second)
	fs := runReconciler(t, b)

	require.Equal(t, []string{FindingTargetExpired}, kinds(fs))
	assert.Equal(t, id, fs[0].MoveID)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
	assert.Equal(t, 1, b.log.count("discard-fetched"), "the fetched code is discarded")
	_, err := os.Stat(b.svc.stagingFor(id))
	assert.True(t, os.IsNotExist(err), "staged bytes are removed")
	_, err = b.svc.Prepare(context.Background(), a.id, prepareRequestFor(mintID(t, a), a.session.info, 1, false))
	assert.NoError(t, err, "the session can be prepared again")
}

func TestUploadChunk_should_RenewTheLease(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := prepareOn(t, a, b, 1)

	clock.advance(DefaultTargetLease - time.Minute)
	sendChunk(t, b, a.id, id, 0, "abc")
	clock.advance(DefaultTargetLease - time.Minute) // past the original deadline
	assert.Empty(t, runReconciler(t, b), "progress renewed the lease")
	assert.Equal(t, string(movespec.TargetReceiving), mustMove(t, b, id).Phase)

	sendChunk(t, b, a.id, id, 0, "abc") // a replayed chunk is still a sign of life
	clock.advance(DefaultTargetLease - time.Minute)
	assert.Empty(t, runReconciler(t, b))

	clock.advance(2 * time.Minute)
	assert.Equal(t, []string{FindingTargetExpired}, kinds(runReconciler(t, b)))
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
}

func TestReconcile_should_AdoptALease_When_ATargetRecordHasNone(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := mintID(t, a)
	require.NoError(t, b.store.CreateMove(context.Background(), movespec.MoveRecord{
		ID: id, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
		Phase: string(movespec.TargetPrepared), Epoch: 1, IntentAt: clock.now(),
	}))

	assert.Empty(t, runReconciler(t, b), "an unleased record is not aborted on first sight")
	require.NotNil(t, mustMove(t, b, id).DeadlineAt)
	clock.advance(DefaultTargetLease + time.Second)
	assert.Equal(t, []string{FindingTargetExpired}, kinds(runReconciler(t, b)))
}

func TestReconcile_should_NotExpireImportedTarget_When_LeaseLapsed(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	clock := newFakeClock()
	b.svc.Now = clock.now
	id := fencedMove(t, a, b)
	clock.advance(DefaultTargetLease + time.Hour)

	assert.NotContains(t, kinds(runReconciler(t, b)), FindingTargetExpired)
	assert.Equal(t, string(movespec.TargetImported), mustMove(t, b, id).Phase, "the source's rollback owns an imported target")
}

func TestPrepare_should_SupersedeAStaleMove_When_TheSourceClaimsItTerminal(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	stale := prepareOn(t, a, b, 1)
	req := prepareRequestFor(mintID(t, a), a.session.info, 1, false)
	req.Supersedes = []Supersede{{MoveID: stale, Epoch: 1}}

	resp, err := b.svc.Prepare(context.Background(), a.id, req)

	require.NoError(t, err)
	assert.True(t, resp.OK)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, stale).Phase)
	assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, req.MoveID).Phase)
}

func TestPrepare_should_RefuseToSupersede_When_TheClaimDoesNotMatchTheLiveMove(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	stale := prepareOn(t, a, b, 1)
	other := mintID(t, a)
	cases := map[string][]Supersede{
		"wrong epoch": {{MoveID: stale, Epoch: 9}},
		"stale epoch": {{MoveID: stale, Epoch: 1}},
		"other move":  {{MoveID: other, Epoch: 1}},
	}
	for name, claim := range cases {
		req := prepareRequestFor(mintID(t, a), a.session.info, 1, false)
		req.Supersedes = claim
		if name == "stale epoch" {
			req.EpochNext = 0 // the claim names the record exactly, but the new move fences below it
		}

		_, err := b.svc.Prepare(context.Background(), a.id, req)

		var pe *Error
		require.ErrorAs(t, err, &pe, name)
		assert.Equal(t, CodeWrongPhase, pe.Code, name)
		assert.Contains(t, pe.Msg, string(stale), name+": the error names the blocking move")
		assert.Contains(t, pe.Msg, clock.now().Add(initialLease).Format(time.RFC3339), name+": and when its lease expires")
		assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, stale).Phase, name+": the live move is untouched")
	}
}

func TestPrepare_should_RefuseToSupersede_When_TheCallerIsNotTheMovesSource(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	stale := prepareOn(t, a, b, 1)
	req := prepareRequestFor(mintID(t, a), a.session.info, 1, false)
	req.Supersedes = []Supersede{{MoveID: stale, Epoch: 1}}

	_, err := b.svc.Prepare(context.Background(), "some-other-host", req)

	require.Error(t, err)
	assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, stale).Phase, "another host cannot abort a move it does not own")
	assert.NotContains(t, err.Error(), string(stale), "the stale id is only revealed to its own source")
}

// A source only claims a move it holds ABORTED, which it can no longer fence, so the claim may
// retire an IMPORTED target copy whose abort notice never arrived.
func TestPrepare_should_SupersedeAnImportedMove_When_TheSourceClaimsItAborted(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	stale := fencedMove(t, a, b)
	req := prepareRequestFor(mintID(t, a), a.session.info, 1, false)
	req.Supersedes = []Supersede{{MoveID: stale, Epoch: 1}}

	_, err := b.svc.Prepare(context.Background(), a.id, req)

	require.NoError(t, err)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, stale).Phase)
}

func TestStartMove_should_RetryAtOnce_When_ADeadTunnelLeftAPreparedTargetRecord(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	tp := &tunnelPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = tp
	tp.down.Store(true)
	first, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	require.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, first).Phase)
	require.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, first).Phase, "the abort notice never arrived")
	tp.down.Store(false)

	second, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err, "the second move supersedes the stale target record")
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, first).Phase)
	assert.Equal(t, string(movespec.TargetActive), mustMove(t, b, second).Phase)
}

func TestReconcile_should_ResendAnUndeliveredAbortNoticeOnce(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	tp := &tunnelPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = tp
	clock := newFakeClock()
	a.svc.Now = clock.now
	tp.down.Store(true)
	first, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	assert.Empty(t, kinds(runReconciler(t, a)), "no delivery while the tunnel is down")
	assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, first).Phase)

	tp.down.Store(false)
	assert.Empty(t, kinds(runReconciler(t, a)), "a failed notice backs off before the next attempt")
	clock.advance(noticeBackoffBase)
	assert.Contains(t, kinds(runReconciler(t, a)), FindingAbortNoticed)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, first).Phase)
	sent := tp.aborts.Load()

	assert.NotContains(t, kinds(runReconciler(t, a)), FindingAbortNoticed)
	assert.Equal(t, sent, tp.aborts.Load(), "a delivered notice is not sent again")
}

func TestAbort_should_BeIdempotent_When_TheNoticeIsRepeated(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	for range 3 {
		resp, err := b.svc.Abort(context.Background(), a.id, AbortRequest{MoveID: id})
		require.NoError(t, err)
		assert.True(t, resp.NeverStarted)
	}
	assert.Equal(t, 1, b.log.count("discard-fetched"), "cleanup runs once")
}

func TestPrepare_should_RenewTheLease_When_TheSourceResumesTheSameMove(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := mintID(t, a)
	req := prepareRequestFor(id, a.session.info, 1, false)
	_, err := b.svc.Prepare(context.Background(), a.id, req)
	require.NoError(t, err)

	clock.advance(DefaultTargetLease - time.Minute)
	_, err = b.svc.Prepare(context.Background(), a.id, req)
	require.NoError(t, err)

	assert.Equal(t, clock.now().Add(initialLease), *mustMove(t, b, id).DeadlineAt)
}

func TestExpireTargetMove_should_LeaveARecordAlone_When_ItWasRenewedAfterTheListing(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	listed := mustMove(t, b, id)
	clock.advance(DefaultTargetLease + time.Second)
	sendChunk(t, b, a.id, id, 0, "abc") // lands between the listing and the expiry

	expired, err := b.svc.expireTargetMove(context.Background(), listed)

	require.NoError(t, err)
	assert.False(t, expired)
	assert.Equal(t, string(movespec.TargetReceiving), mustMove(t, b, id).Phase)
}

func TestReconcile_should_NotSendAbortNotices_When_TheMoveFinished(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	tp := &tunnelPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = tp
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)
	require.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)

	assert.NotContains(t, kinds(runReconciler(t, a)), FindingAbortNoticed)
	assert.Zero(t, tp.aborts.Load(), "a finished move is never told it was aborted")
}

func TestImport_should_KeepTheLeaseAlive_While_TheBundleLands(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	b.svc.TargetLease = 30 * time.Millisecond
	var renewed atomic.Bool
	b.code.fetchHook = func() {
		moves, err := b.store.ListNonTerminalMoves(context.Background())
		if err != nil || len(moves) != 1 || moves[0].DeadlineAt == nil {
			return
		}
		first := *moves[0].DeadlineAt
		renewed.Store(assert.Eventually(t, func() bool { // the import is held open until a heartbeat lands
			cur, err := b.store.GetMove(context.Background(), moves[0].ID)
			return err == nil && cur.DeadlineAt != nil && cur.DeadlineAt.After(first)
		}, 5*time.Second, 5*time.Millisecond))
	}
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)
	assert.True(t, renewed.Load(), "the lease was renewed during the slow fetch")
	assert.Equal(t, string(movespec.TargetActive), mustMove(t, b, id).Phase)
}

func TestReconcile_should_KeepRetryingAbortNotice_When_TheTargetAnswersWithAServerError(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	tp := &tunnelPeer{PeerClient: a.svc.Peers, abortErr: newErr(503, CodeInternal, "busy")}
	a.svc.Peers = tp
	tp.down.Store(true)
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)

	assert.Empty(t, kinds(runReconciler(t, a)), "a 5xx answer is not a delivered notice")
	_, delivered, err := a.store.GetStep(context.Background(), id, stepAbortNotified)
	require.NoError(t, err)
	assert.False(t, delivered, "so it stays queued for the next pass")
}

func sha256sum(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func stringsReader(s string) io.Reader { return strings.NewReader(s) }

func prepareOnNew(t *testing.T, a, b *host) movespec.MoveID { return prepareOn(t, a, b, 1) }
