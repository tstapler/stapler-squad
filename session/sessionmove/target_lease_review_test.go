package sessionmove

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// oldTargetPeer behaves like a target from before Supersedes existed: it rejects the unknown
// field, and its first Prepare fails so the move aborts at PREPARING.
type oldTargetPeer struct {
	PeerClient
	mu       sync.Mutex
	failNext bool
	sawClaim bool
}

func (p *oldTargetPeer) Prepare(ctx context.Context, to movespec.HostID, req PrepareRequest) (PrepareResponse, error) {
	p.mu.Lock()
	fail := p.failNext
	p.failNext = false
	if len(req.Supersedes) > 0 {
		p.sawClaim = true
	}
	p.mu.Unlock()
	if len(req.Supersedes) > 0 {
		return PrepareResponse{}, newErr(400, CodeBadRequest, "malformed request: unknown field \"supersedes\"")
	}
	if fail {
		return PrepareResponse{}, errors.New("tunnel down")
	}
	return p.PeerClient.Prepare(ctx, to, req)
}

func TestStartMove_should_NotSendClaims_When_NothingBlocksThePrepare(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	op := &oldTargetPeer{PeerClient: a.svc.Peers, failNext: true}
	a.svc.Peers = op
	first, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	require.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, first).Phase)

	second, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err, "an older target must still accept a move after an earlier abort")
	assert.False(t, op.sawClaim)
	assert.Equal(t, string(movespec.TargetActive), mustMove(t, b, second).Phase)
}

// countingStore counts lease renewals.
type countingStore struct {
	Store
	n atomic.Int64
}

func (c *countingStore) ExtendDeadline(ctx context.Context, id movespec.MoveID, d time.Time) error {
	c.n.Add(1)
	return c.Store.ExtendDeadline(ctx, id, d)
}

func TestKeepLeaseAlive_should_StopRenewingWhenStopReturns_AndSurviveATinyLease(t *testing.T) {
	t.Parallel()
	_, b, _ := leaseHost(t)
	cs := &countingStore{Store: b.svc.Store}
	b.svc.Store = cs
	b.svc.TargetLease = time.Nanosecond // the heartbeat interval would be zero
	stop := b.svc.keepLeaseAlive(context.Background(), "m")
	require.Eventually(t, func() bool { return cs.n.Load() >= 3 }, 5*time.Second, time.Millisecond)

	stop()
	stop() // idempotent
	after := cs.n.Load()

	assert.Never(t, func() bool { return cs.n.Load() != after }, 50*time.Millisecond, 5*time.Millisecond, "no renewal after stop returned")
}

func TestImport_should_StopTheHeartbeat_When_TheImportPanics(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	cs := &countingStore{Store: b.svc.Store}
	b.svc.Store = cs
	b.svc.TargetLease = 6 * time.Millisecond
	var panicked atomic.Bool
	b.code.fetchHook = func() {
		panicked.Store(true)
		panic("boom") // net/http recovers it per request
	}
	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	require.True(t, panicked.Load())
	after := cs.n.Load()

	assert.Never(t, func() bool { return cs.n.Load() != after }, 60*time.Millisecond, 5*time.Millisecond, "a panicking import must not leave a heartbeat behind")
}

func TestPrepare_should_RefuseAReplay_When_TheTargetMoveAlreadyEnded(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	id := mintID(t, a)
	req := prepareRequestFor(id, a.session.info, 1, false)
	_, err := b.svc.Prepare(context.Background(), a.id, req)
	require.NoError(t, err)
	_, err = b.svc.Abort(context.Background(), a.id, AbortRequest{MoveID: id})
	require.NoError(t, err)

	_, err = b.svc.Prepare(context.Background(), a.id, req)

	require.Error(t, err)
	assert.True(t, isCode(err, CodeAborted), "the source must not quiesce for a move the target already ended")
}

func TestReconcile_should_ReportAStalledImportOnce_AndNeverCallItOverdue(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	clock := newFakeClock()
	b.svc.Now = clock.now
	id := fencedMove(t, a, b)
	clock.advance(DefaultTargetLease + time.Hour)

	first := runReconciler(t, b)
	second := runReconciler(t, b)

	assert.Equal(t, []string{FindingImportedStalled}, kinds(first))
	assert.Equal(t, id, first[0].MoveID)
	assert.Empty(t, kinds(second), "reported once per process, not on every pass")
	assert.Equal(t, string(movespec.TargetImported), mustMove(t, b, id).Phase)
}

func TestExpireTargetMove_should_LetARenewalBetweenTheReReadAndTheAbortWin(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	clock.advance(initialLease + time.Second)
	b.svc.beforeExpireAbort = func() { b.svc.renewLease(context.Background(), id) }

	expired, err := b.svc.expireTargetMove(context.Background(), mustMove(t, b, id))

	require.NoError(t, err)
	assert.False(t, expired)
	assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, id).Phase)
}

func TestUploadChunk_should_LeaveNoStagingDir_When_AnAbortLandsDuringTheChunk(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	abort := func() {
		_, err := b.svc.Abort(context.Background(), a.id, AbortRequest{MoveID: id})
		require.NoError(t, err)
	}
	staged := func(offset int64, data string) error {
		sum := sha256sum(data)
		_, err := b.svc.UploadChunk(context.Background(), a.id, id, offset, sum, stringsReader(data))
		return err
	}

	b.svc.beforeStageDir = abort // first chunk: the abort lands just before the dir is made
	require.Error(t, staged(0, "abc"))
	_, err := os.Stat(b.svc.stagingFor(id))
	assert.True(t, os.IsNotExist(err), "write path leaves no directory")

	// the early-return path ("offset past staged size") must clean up as well
	id2 := prepareOnNew(t, a, b)
	b.svc.beforeStageDir = nil
	sendChunk(t, b, a.id, id2, 0, "abc")
	b.svc.beforeStageDir = func() {
		_, err := b.svc.Abort(context.Background(), a.id, AbortRequest{MoveID: id2})
		require.NoError(t, err)
	}
	sum := sha256sum("zzz")
	_, err = b.svc.UploadChunk(context.Background(), a.id, id2, 99, sum, stringsReader("zzz"))
	require.Error(t, err)
	_, err = os.Stat(b.svc.stagingFor(id2))
	assert.True(t, os.IsNotExist(err), "early-return path leaves no directory")
}

func TestPrepare_should_SayNoLeaseRecordedYet_When_ABlockingRowPredatesLeases(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	old := mintID(t, a)
	require.NoError(t, b.store.CreateMove(context.Background(), movespec.MoveRecord{
		ID: old, SessionUUID: testUUID, Role: movespec.RoleTarget, PeerHostID: a.id,
		Phase: string(movespec.TargetPrepared), Epoch: 1, IntentAt: time.Now(),
	}))

	_, err := b.svc.Prepare(context.Background(), a.id, prepareRequestFor(mintID(t, a), a.session.info, 1, false))

	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Contains(t, pe.Msg, "no lease recorded yet")
	assert.Contains(t, pe.Msg, string(old))
}

func TestSupersedeClaims_should_ListOnlyThisPeersAbortedMovesNewestFirstAndCapped(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	mk := func(session movespec.SessionUUID, peer movespec.HostID, end movespec.MovePhase) movespec.MoveID {
		id := mintID(t, a)
		require.NoError(t, a.store.CreateMove(ctx, movespec.MoveRecord{
			ID: id, SessionUUID: session, Role: movespec.RoleSource, PeerHostID: peer,
			Phase: string(movespec.PhasePreparing), Epoch: 1, IntentAt: time.Now(),
		}))
		if end == movespec.PhaseAborted {
			_, err := a.store.AdvanceMove(ctx, id, string(movespec.PhasePreparing), string(end))
			require.NoError(t, err)
		} else {
			_, err := a.store.AdvanceMove(ctx, id, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
			require.NoError(t, err)
		}
		return id
	}
	want := make([]movespec.MoveID, 0, maxSupersedeClaims+2)
	for range maxSupersedeClaims + 2 {
		want = append(want, mk(testUUID, b.id, movespec.PhaseAborted))
	}
	mk(testUUID, "other-peer", movespec.PhaseAborted)
	mk("8a3c2a10-1111-4222-8333-944455556666", b.id, movespec.PhaseAborted)

	claims := a.svc.supersedeClaims(ctx, movespec.MoveRecord{ID: "cur", SessionUUID: testUUID, PeerHostID: b.id})

	require.Len(t, claims, maxSupersedeClaims)
	for i, c := range claims {
		assert.Equal(t, want[len(want)-1-i], c.MoveID, "newest first")
	}
}

func TestAbortPreCommit_should_StillNoticeTheTarget_When_TheCallersContextIsCancelled(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	id := prepareOn(t, a, b, 1)
	rec := movespec.MoveRecord{
		ID: id, SessionUUID: testUUID, Role: movespec.RoleSource, PeerHostID: b.id,
		Phase: string(movespec.PhaseTransferring), Epoch: 1, IntentAt: time.Now(),
	}
	require.NoError(t, a.store.CreateMove(context.Background(), rec))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	a.svc.abortPreCommit(ctx, rec)

	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase, "the notice must not ride the cancelled context")
}

func TestRetryAbortNotices_should_BeBoundedPerPass_NewestFirst(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	rec := &orderPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = rec
	ids := make([]movespec.MoveID, 0, maxNoticesPerPass+3)
	for range maxNoticesPerPass + 3 {
		id := mintID(t, a)
		require.NoError(t, a.store.CreateMove(ctx, movespec.MoveRecord{
			ID: id, SessionUUID: testUUID, Role: movespec.RoleSource, PeerHostID: b.id,
			Phase: string(movespec.PhasePreparing), Epoch: 1, IntentAt: time.Now(),
		}))
		_, err := a.store.AdvanceMove(ctx, id, string(movespec.PhasePreparing), string(movespec.PhaseAborted))
		require.NoError(t, err)
		ids = append(ids, id)
	}

	fs := runReconciler(t, a)

	noticed := 0
	for _, f := range fs {
		if f.Kind == FindingAbortNoticed {
			noticed++
		}
	}
	assert.Equal(t, maxNoticesPerPass, noticed, "the burst is capped")
	require.Len(t, rec.ids, maxNoticesPerPass)
	assert.Equal(t, ids[len(ids)-1], rec.ids[0], "newest first")
}

type orderPeer struct {
	PeerClient
	ids []movespec.MoveID
}

func (p *orderPeer) Abort(ctx context.Context, to movespec.HostID, req AbortRequest) (AbortResponse, error) {
	p.ids = append(p.ids, req.MoveID)
	return p.PeerClient.Abort(ctx, to, req)
}

func TestReconcile_should_ClassifyAbortNoticeAnswers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		err      error
		signed   bool   // the answer carried a verified peer signature
		wantKind string // reconciler finding on its first pass; the abort's own inline notice already settled the others
		wantStep string // ledger step, "" when none
	}{
		{"signed refusal abandons", newErr(403, CodeUnauthenticated, "revoked"), true, "", stepAbortAbandoned},
		{"unsigned 403 (proxy) stays queued", newErr(403, CodeUnauthenticated, "waf"), false, "", ""},
		{"flag off is not delivery", newErr(404, CodeNotFound, "not found"), true, "", ""},
		{"server error is retried", newErr(503, CodeInternal, "busy"), true, "", ""},
		{"signed unknown move is delivery", newErr(404, CodeNotFound, msgUnknownMove), true, "", stepAbortNotified},
		{"unsigned unknown-move text is not delivery", newErr(404, CodeNotFound, msgUnknownMove), false, "", ""},
		{"unsigned proxy echo is not delivery", newErr(404, CodeNotFound, "peer rejected the request before the move handler: proxy says: unknown move"), false, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := movePair(t, []byte("conversation"))
			tc.err.(*Error).Signed = tc.signed
			tp := &tunnelPeer{PeerClient: a.svc.Peers, abortErr: tc.err}
			a.svc.Peers = tp
			tp.down.Store(true)
			id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
			require.Error(t, err)

			fs := runReconciler(t, a)

			if tc.wantKind == "" {
				assert.Empty(t, kinds(fs))
			} else {
				assert.Equal(t, []string{tc.wantKind}, kinds(fs))
			}
			for _, step := range []string{stepAbortNotified, stepAbortAbandoned} {
				_, found, err := a.store.GetStep(context.Background(), id, step)
				require.NoError(t, err)
				assert.Equal(t, step == tc.wantStep, found, step)
			}
		})
	}
}

func TestReconcile_should_AbandonAnAbortNotice_AfterRepeatedFailures(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	tp := &tunnelPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = tp
	clock := newFakeClock()
	a.svc.Now = clock.now
	tp.down.Store(true)
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)

	all := make([]string, 0, 1)
	for range maxNoticeAttempts + 2 {
		all = append(all, kinds(runReconciler(t, a))...)
		clock.advance(noticeBackoffCap + time.Minute)
	}

	assert.Equal(t, []string{FindingAbortAbandoned}, all, "one finding, then silence")
	_, found, err := a.store.GetStep(context.Background(), id, stepAbortAbandoned)
	require.NoError(t, err)
	assert.True(t, found)
}

func TestPrepare_should_RefuseAReplay_When_TheReaperAbortedItBetweenReadAndRenew(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := mintID(t, a)
	req := prepareRequestFor(id, a.session.info, 1, false)
	_, err := b.svc.Prepare(context.Background(), a.id, req)
	require.NoError(t, err)
	clock.advance(initialLease + time.Second)
	// the reaper ends the record after the replay read it as live
	b.svc.beforeReplayRenew = func() { _ = runReconciler(t, b) }

	_, err = b.svc.Prepare(context.Background(), a.id, req)

	require.Error(t, err)
	assert.True(t, isCode(err, CodeAborted))
}

func TestUploadChunk_should_LeaveNoStagingDir_When_TheRequestContextIsCancelled(t *testing.T) {
	t.Parallel()
	a, b, _ := leaseHost(t)
	id := prepareOn(t, a, b, 1)
	ctx, cancel := context.WithCancel(context.Background())
	b.svc.beforeStageDir = func() {
		_, err := b.svc.Abort(context.Background(), a.id, AbortRequest{MoveID: id})
		require.NoError(t, err)
		cancel()
	}

	_, err := b.svc.UploadChunk(ctx, a.id, id, 0, sha256sum("abc"), stringsReader("abc"))

	require.Error(t, err)
	_, statErr := os.Stat(b.svc.stagingFor(id))
	assert.True(t, os.IsNotExist(statErr), "cleanup must not ride the cancelled context")
}

func abortOnlyOpenMove(t *testing.T, b *host, from movespec.HostID) func() {
	return func() {
		moves, err := b.store.ListNonTerminalMoves(context.Background())
		require.NoError(t, err)
		require.Len(t, moves, 1)
		_, err = b.svc.Abort(context.Background(), from, AbortRequest{MoveID: moves[0].ID})
		require.NoError(t, err)
	}
}

func TestImport_should_RefuseAndLeaveNothing_When_AnAbortLandsAroundIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		install    func(b *host, abort func())
		wantImport bool // a copy was built, so it must be deleted again
	}{
		{"before the import starts", func(b *host, abort func()) { b.svc.afterImportLease = abort }, false},
		{"while the bundle lands", func(b *host, abort func()) { b.svc.afterImportBundle = abort }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := movePair(t, []byte("conversation"))
			tc.install(b, abortOnlyOpenMove(t, b, a.id))

			id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

			require.Error(t, err)
			assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
			assert.Empty(t, b.session.imported, "no imported copy may survive an aborted move")
			if tc.wantImport {
				assert.Equal(t, 1, b.log.count("delete-imported"))
			}
		})
	}
}

func TestPrepare_should_StopRenewingAReplay_When_NoChunkEverArrives(t *testing.T) {
	t.Parallel()
	a, b, clock := leaseHost(t)
	id := mintID(t, a)
	req := prepareRequestFor(id, a.session.info, 1, false)
	_, err := b.svc.Prepare(context.Background(), a.id, req)
	require.NoError(t, err)
	before := *mustMove(t, b, id).DeadlineAt
	clock.advance(time.Duration(maxPreparedLifetimeLeases)*DefaultTargetLease + time.Second)

	_, err = b.svc.Prepare(context.Background(), a.id, req)

	require.Error(t, err)
	assert.True(t, isCode(err, CodeAborted))
	assert.True(t, mustMove(t, b, id).DeadlineAt.Equal(before), "the refused replay did not extend the lease")
}

type panicStore struct{ Store }

func (panicStore) ExtendDeadline(context.Context, movespec.MoveID, time.Time) error {
	panic("store port exploded")
}

// warningLog keeps every warning and never blocks. The heartbeat reports from its own goroutine and stop waits
// for that goroutine, so a handler that blocks (a send on a full channel) deadlocks stop.
type warningLog struct {
	mu    sync.Mutex
	codes []string
}

func (l *warningLog) add(w MoveWarning) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.codes = append(l.codes, w.Code)
}

func (l *warningLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.codes)
}

func TestKeepLeaseAlive_should_SurviveAPanickingStore(t *testing.T) {
	t.Parallel()
	_, b, _ := leaseHost(t)
	var warned warningLog
	b.svc.OnWarning = warned.add
	b.svc.Store = panicStore{b.svc.Store}
	b.svc.TargetLease = 3 * time.Millisecond

	stop := b.svc.keepLeaseAlive(context.Background(), "m") // the initial renewal panics in the caller's goroutine
	require.Eventually(t, func() bool { return len(warned.all()) >= 2 }, 5*time.Second, time.Millisecond, "heartbeat ticks panic too")
	stop()
	for _, code := range warned.all() {
		assert.Equal(t, "lease_renew_panic", code)
	}
}

func TestReconcile_should_ForgetNoticeAndStallState_When_TheyAreSettled(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	clock := newFakeClock()
	b.svc.Now = clock.now
	id := fencedMove(t, a, b)
	clock.advance(DefaultTargetLease + time.Hour)
	require.Equal(t, []string{FindingImportedStalled}, kinds(runReconciler(t, b)))
	require.NoError(t, b.svc.CancelMove(context.Background(), id))

	_ = runReconciler(t, b)

	b.svc.notices.mu.Lock()
	defer b.svc.notices.mu.Unlock()
	assert.Empty(t, b.svc.notices.stalled, "an ended move is not remembered")
}
