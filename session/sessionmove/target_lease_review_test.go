package sessionmove

import (
	"context"
	"errors"
	"os"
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
		wantKind string // reconciler finding on its first pass; the abort's own inline notice already settled the others
		wantStep string // ledger step, "" when none
	}{
		{"refused outright", newErr(403, CodeUnauthenticated, "revoked"), "", stepAbortAbandoned},
		{"flag off is not delivery", newErr(404, CodeNotFound, "not found"), "", ""},
		{"server error is retried", newErr(503, CodeInternal, "busy"), "", ""},
		{"unknown move is delivery", newErr(404, CodeNotFound, msgUnknownMove), "", stepAbortNotified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := movePair(t, []byte("conversation"))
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
