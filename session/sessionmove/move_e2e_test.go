package sessionmove

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

func TestStartMove_should_MoveSessionBetweenInstances_When_BothFlagsOnAndPeerTrusted(t *testing.T) {
	t.Parallel()
	transcript := randomBytes(t, 9<<20) // three signed chunks
	a, b := movePair(t, transcript)

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	src, dst := mustMove(t, a, id), mustMove(t, b, id)
	assert.Equal(t, string(movespec.PhaseFinalized), src.Phase)
	assert.True(t, src.Terminal)
	assert.Equal(t, string(movespec.TargetActive), dst.Phase)

	// Ownership: source fenced at epoch 1 toward B, target owns at epoch 1.
	srcOwn, dstOwn := mustOwnership(t, a), mustOwnership(t, b)
	assert.Equal(t, movespec.OwnershipFencedAwaitingActivation, srcOwn.State)
	assert.Equal(t, b.id, srcOwn.OwnerHostID)
	assert.Equal(t, movespec.Epoch(1), srcOwn.Epoch)
	assert.Equal(t, movespec.OwnershipOwned, dstOwn.State)
	assert.Equal(t, b.id, dstOwn.OwnerHostID)
	assert.Equal(t, movespec.Epoch(1), dstOwn.Epoch)

	// The transcript crossed byte for byte and the session started exactly once on B.
	assert.Equal(t, string(transcript), b.session.importedTx[testUUID])
	assert.Equal(t, 1, b.log.count("activate "))
	assert.Equal(t, 0, a.log.count("activate "), "the source never starts anything")
	assert.Equal(t, 1, a.archived.count("archive "), "the commit-point transaction archived the source session")

	// Ordering on the source: the ref is published before the fence, the fence before cleanup.
	calls := a.log.all()
	assertOrder(t, calls, "quiesce ", "publish-ref ", "pane-alive ", "fence-local ", "cleanup-ref ")

	// Nothing is left staged.
	left, _ := filepath.Glob(filepath.Join(a.svc.StagingDir, "*"))
	assert.Empty(t, left, "source staging is cleaned")
	left, _ = filepath.Glob(filepath.Join(b.svc.StagingDir, "*"))
	assert.Empty(t, left, "target staging is cleaned")
}

func assertOrder(t *testing.T, calls []string, prefixes ...string) {
	t.Helper()
	pos := -1
	for _, p := range prefixes {
		found := -1
		for i := pos + 1; i < len(calls); i++ {
			if len(calls[i]) >= len(p) && calls[i][:len(p)] == p {
				found = i
				break
			}
		}
		require.GreaterOrEqual(t, found, 0, "call %q missing or out of order in %v", p, calls)
		pos = found
	}
}

func TestStartMove_should_RefuseAndTouchNothing_When_FlagsOff(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.flags.on = false

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrMovesDisabled)
	assert.Empty(t, a.log.all())
	assert.Empty(t, b.log.all())
}

func TestStartMove_should_Answer404ToPeers_When_TargetFlagsOff(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	b.flags.on = false

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, 404, pe.Status)
	assert.Equal(t, 0, a.log.count("quiesce "), "a refused preflight never quiesces the source")
}

func TestStartMove_should_AbortBeforeQuiesce_When_TargetPreflightBlocks(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	b.session.checks = []Check{{ID: "claude_authenticated", Status: CheckFail, Blocking: true, FixHint: "run claude login"}}

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrPreflightFailed)
	assert.Contains(t, err.Error(), "claude_authenticated")
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.Equal(t, 0, a.log.count("quiesce "))
	assert.Equal(t, 0, a.log.count("resume-after-abort"), "nothing was quiesced, so nothing needs resuming")
	_, gerr := b.store.GetMove(context.Background(), id)
	assert.Error(t, gerr, "a blocking preflight creates no target row")
}

func TestStartMove_should_ResumeSourceAndAbortTarget_When_ImportFailsBeforeCommit(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	b.code.fetchErr = errors.New("branch not fetchable")

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
	assert.Equal(t, 1, a.log.count("resume-after-abort"))
	assert.Equal(t, 0, a.log.count("fence-local"), "the commit point was never reached")
	assert.Equal(t, 1, a.log.count("cleanup-ref"))
	own := mustOwnership(t, a)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
	assert.Equal(t, a.id, own.OwnerHostID)
	assert.Equal(t, movespec.Epoch(0), own.Epoch)
}

func TestStartMove_should_CompensateAndAbort_When_CommitFenceFails(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.fp.Set("fence_after_ownership", errors.New("disk full"))

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorContains(t, err, "disk full")
	assert.Equal(t, 1, a.log.count("fence-local"))
	assert.Equal(t, 1, a.log.count("unfence-local"), "the in-memory archive is compensated")
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.Equal(t, 0, b.log.count("activate "))
	assert.Equal(t, movespec.OwnershipOwned, mustOwnership(t, a).State, "the durable fence rolled back with the transaction")
}

func TestStartMove_should_RefuseBeforeCommit_When_PaneStillAlive(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.paneAlive = true

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrPaneAlive)
	assert.Equal(t, 0, a.log.count("fence-local"))
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.Equal(t, 1, a.log.count("resume-after-abort"))
}

func TestStartMove_should_RefuseBusySession_When_NotInterrupting(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Busy = true
	a.session.info.PendingApprovals = []string{"ap-17"}

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.ErrorIs(t, err, ErrSessionBusy)
	assert.Contains(t, err.Error(), "ap-17")

	_, err = a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{Interrupt: true})
	require.NoError(t, err)
	assert.Equal(t, 1, a.log.count("quiesce "+testUUID+" interrupt=true"))
}

func TestDrive_should_ResendActivation_When_TargetFailedAfterCommitPoint(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	b.session.activateFn = func(*movespec.ActivationToken) (string, error) { return "", errors.New("claude failed to start") }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.Error(t, err)
	assert.Equal(t, string(movespec.PhaseFenced), mustMove(t, a, id).Phase, "after the commit point the move stays put, never aborts")
	assert.Equal(t, 0, a.log.count("resume-after-abort"))
	assert.Equal(t, 0, a.log.count("unfence-local"))

	b.session.activateFn = nil
	require.NoError(t, a.svc.Recover(context.Background()))

	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	assert.Equal(t, string(movespec.TargetActive), mustMove(t, b, id).Phase)
}

func TestRollbackMove_should_RestoreSource_When_TargetAttestsNeverStarted(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	b.session.activateFn = func(*movespec.ActivationToken) (string, error) { return "", errors.New("claude failed to start") }
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	// The failed start left the target ACTIVATING with no pane; release it as the operator CLI would.
	releaseActivating(t, b, id)

	require.NoError(t, a.svc.RollbackMove(context.Background(), id, false))

	assert.Equal(t, string(movespec.PhaseRolledBack), mustMove(t, a, id).Phase)
	assert.Equal(t, string(movespec.TargetAborted), mustMove(t, b, id).Phase)
	own := mustOwnership(t, a)
	assert.Equal(t, a.id, own.OwnerHostID)
	assert.Equal(t, movespec.Epoch(2), own.Epoch, "rollback fences above the epoch the target saw")
	assert.Equal(t, movespec.OwnershipOwned, own.State)
	assert.Equal(t, 1, a.log.count("restore-owned"))

	// A late activation with the epoch-1 grant is refused, so two live copies cannot arise.
	grant := movespec.SignGrant(movespec.ActivationGrant{
		MoveID: id, SessionUUID: testUUID, From: a.id, To: b.id, Epoch: 1, NotBefore: b.svc.now(), Expires: b.svc.now().Add(movespec.DefaultGrantTTL),
	}, a.identity.PrivateKey)
	_, err = b.svc.Activate(context.Background(), a.id, ActivateRequest{MoveID: id, Grant: grant})
	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, CodeAborted, pe.Code)
}

// releaseActivating moves a target row from ACTIVATING back to IMPORTED (the operator-only release).
func releaseActivating(t *testing.T, h *host, id movespec.MoveID) {
	t.Helper()
	rec := mustMove(t, h, id)
	next, err := movespec.ApplyTarget(rec.TargetPhase(), movespec.TargetEventReleaseActivating)
	require.NoError(t, err)
	_, err = h.store.AdvanceMove(context.Background(), id, rec.Phase, string(next))
	require.NoError(t, err)
}

func TestRollbackMove_should_Refuse_When_TargetAlreadyActive(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	pre := &failActivatePeer{PeerClient: a.svc.Peers}
	a.svc.Peers = pre
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err) // the ack was lost, but the target did start
	require.Equal(t, string(movespec.TargetActive), mustMove(t, b, id).Phase)

	err = a.svc.RollbackMove(context.Background(), id, false)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "finish the move")
	assert.Equal(t, string(movespec.PhaseFenced), mustMove(t, a, id).Phase)
	assert.Equal(t, 0, a.log.count("restore-owned"))
}

// failActivatePeer delivers Activate to the target but reports a transport failure to the source.
type failActivatePeer struct{ PeerClient }

func (p *failActivatePeer) Activate(ctx context.Context, to movespec.HostID, req ActivateRequest) (ActivateResponse, error) {
	if _, err := p.PeerClient.Activate(ctx, to, req); err != nil {
		return ActivateResponse{}, err
	}
	return ActivateResponse{}, errors.New("connection reset after the target started")
}

func TestRollbackMove_should_ForceTakeover_OnlyWhenTargetFailsStatusProbe(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	id := fencedMove(t, a, b)

	down := &downPeer{PeerClient: a.svc.Peers}
	a.svc.Peers = down
	err := a.svc.RollbackMove(context.Background(), id, false)
	require.Error(t, err, "no attestation and no force: nothing changes")
	assert.Equal(t, string(movespec.PhaseFenced), mustMove(t, a, id).Phase)

	down.statusKnown = movespec.TargetImported // target is down for abort but answers a probe
	err = a.svc.RollbackMove(context.Background(), id, true)
	require.ErrorIs(t, err, ErrTargetReachable)
	assert.Equal(t, string(movespec.PhaseFenced), mustMove(t, a, id).Phase)

	down.statusKnown = ""
	require.NoError(t, a.svc.RollbackMove(context.Background(), id, true))
	assert.Equal(t, string(movespec.PhaseForcedTakeover), mustMove(t, a, id).Phase)
	assert.Equal(t, movespec.Epoch(2), mustOwnership(t, a).Epoch)
	assert.Equal(t, 1, a.log.count("restore-owned"))
}

// fencedMove drives a move to FENCED by dropping the activation on the wire.
func fencedMove(t *testing.T, a, b *host) movespec.MoveID {
	t.Helper()
	real := a.svc.Peers
	a.svc.Peers = &dropActivatePeer{PeerClient: real}
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.Error(t, err)
	require.Equal(t, string(movespec.PhaseFenced), mustMove(t, a, id).Phase)
	a.svc.Peers = real
	return id
}

type dropActivatePeer struct{ PeerClient }

func (p *dropActivatePeer) Activate(context.Context, movespec.HostID, ActivateRequest) (ActivateResponse, error) {
	return ActivateResponse{}, errors.New("network unreachable")
}

// downPeer fails Abort at the transport level; Status answers statusKnown, or fails when empty.
type downPeer struct {
	PeerClient
	statusKnown movespec.TargetPhase
}

func (p *downPeer) Abort(context.Context, movespec.HostID, AbortRequest) (AbortResponse, error) {
	return AbortResponse{}, errors.New("dial tcp: i/o timeout")
}

func (p *downPeer) Status(_ context.Context, _ movespec.HostID, id movespec.MoveID) (StatusResponse, error) {
	if p.statusKnown == "" {
		return StatusResponse{}, errors.New("dial tcp: i/o timeout")
	}
	return StatusResponse{MoveID: id, Known: true, Phase: p.statusKnown}, nil
}

func TestCancelMove_should_RefuseAfterCommitPoint(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	id := fencedMove(t, a, b)

	err := a.svc.CancelMove(context.Background(), id)

	require.ErrorIs(t, err, movespec.ErrPostCommitAbort)
}

func TestUploadBundle_should_SurviveOffsetReplay_AndRefuseGapAndBadHash(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	moveID, err := movespec.MintMoveID(a.svc.now(), a.svc.entropy())
	require.NoError(t, err)
	preq := prepareRequestFor(moveID, a.session.info, 1, false)
	_, err = b.svc.Prepare(ctx, a.id, preq)
	require.NoError(t, err)
	chunk := []byte("0123456789")
	sum := hashHex(chunk)

	size, err := b.svc.UploadChunk(ctx, a.id, preq.MoveID, 0, sum, bytesReader(chunk))
	require.NoError(t, err)
	assert.EqualValues(t, 10, size)

	size, err = b.svc.UploadChunk(ctx, a.id, preq.MoveID, 0, sum, bytesReader(chunk))
	require.NoError(t, err, "a replayed offset is a no-op")
	assert.EqualValues(t, 10, size, "and reports the current size so the sender can jump ahead")

	_, err = b.svc.UploadChunk(ctx, a.id, preq.MoveID, 99, hashHex(chunk), bytesReader(chunk))
	assert.True(t, isCode(err, CodeWrongPhase), "a gap is refused: %v", err)

	_, err = b.svc.UploadChunk(ctx, a.id, preq.MoveID, 10, hashHex([]byte("other")), bytesReader(chunk))
	assert.True(t, isCode(err, CodeHashMismatch), "a chunk whose bytes differ from the signed hash never lands: %v", err)
	st, serr := os.Stat(filepath.Join(b.svc.stagingFor(preq.MoveID), "bundle"))
	require.NoError(t, serr)
	assert.EqualValues(t, 10, st.Size())
}
