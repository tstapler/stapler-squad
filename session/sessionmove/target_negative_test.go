package sessionmove

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

func TestPrepare_should_Return409StaleEpoch_When_RecordedEpochIsNotBelowTheMove(t *testing.T) {
	t.Parallel()
	_, b := movePair(t, nil)
	ctx := context.Background()
	require.NoError(t, b.store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: b.id, Epoch: 5, State: movespec.OwnershipOwned, UpdatedAt: b.svc.now(),
	}))
	a, _ := movePair(t, nil)
	req := prepareRequestFor(mintID(t, b), a.session.info, 5, false)

	_, err := b.svc.Prepare(ctx, a.id, req)
	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, CodeStaleEpoch, pe.Code)
	assert.Equal(t, 409, pe.Status)
	_, gerr := b.store.GetMove(ctx, req.MoveID)
	assert.Error(t, gerr, "a stale prepare leaves no row")

	req.EpochNext = 6
	resp, err := b.svc.Prepare(ctx, a.id, req)
	require.NoError(t, err)
	assert.Equal(t, movespec.Epoch(6), resp.ExpectedEpoch, "the target records the epoch it expects")
}

func mintID(t *testing.T, h *host) movespec.MoveID {
	t.Helper()
	id, err := movespec.MintMoveID(h.svc.now(), h.svc.entropy())
	require.NoError(t, err)
	return id
}

func TestMove_should_Return403AndCreateNothing_When_PeerIsNotTrusted(t *testing.T) {
	t.Parallel()
	remote := &sharedRemote{refs: map[movespec.MoveID]string{}}
	a, b := newHost(t, "A", remote), newHost(t, "B", remote)
	pair(t, a, b)
	serve(t, a, b, allowGate{allow: false})
	a.seedSession(t, nil)

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	var pe *Error
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, 403, pe.Status)
	assert.Empty(t, b.log.all(), "no port on the target was touched")
	assert.Equal(t, 0, a.log.count("quiesce "))
}

func TestActivate_should_RejectGrant_When_SignerEpochOrExpiryIsWrong(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	id := fencedMove(t, a, b)
	ctx := context.Background()
	now := b.svc.now()
	base := movespec.ActivationGrant{
		MoveID: id, SessionUUID: testUUID, From: a.id, To: b.id, Epoch: 1, NotBefore: now.Add(-time.Minute), Expires: now.Add(time.Hour),
	}
	_, strangerKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	cases := []struct {
		name  string
		grant movespec.SignedGrant
		code  string
	}{
		{"unknown signer key", movespec.SignGrant(base, strangerKey), CodeGrantRejected},
		{"expired", movespec.SignGrant(withExpiry(base, now.Add(-time.Hour)), a.identity.PrivateKey), CodeGrantRejected},
		{"wrong audience", movespec.SignGrant(withTo(base, a.id), a.identity.PrivateKey), CodeGrantRejected},
		{"epoch differs from the one prepare recorded", movespec.SignGrant(withEpoch(base, 2), a.identity.PrivateKey), CodeEpochMismatch},
	}
	for _, tc := range cases {
		_, err := b.svc.Activate(ctx, a.id, ActivateRequest{MoveID: id, Grant: tc.grant})
		var pe *Error
		require.ErrorAs(t, err, &pe, tc.name)
		assert.Equal(t, tc.code, pe.Code, tc.name)
	}
	assert.Equal(t, 0, b.log.count("activate "), "no rejected grant starts the session")
	assert.Equal(t, string(movespec.TargetImported), mustMove(t, b, id).Phase)
}

func withExpiry(g movespec.ActivationGrant, at time.Time) movespec.ActivationGrant {
	g.Expires = at
	return g
}

func withTo(g movespec.ActivationGrant, to movespec.HostID) movespec.ActivationGrant {
	g.To = to
	return g
}

func withEpoch(g movespec.ActivationGrant, e movespec.Epoch) movespec.ActivationGrant {
	g.Epoch = e
	return g
}

func TestActivate_should_StartOnce_When_TheSameGrantIsDeliveredTwice(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)
	now := b.svc.now()
	grant := movespec.SignGrant(movespec.ActivationGrant{
		MoveID: id, SessionUUID: testUUID, From: a.id, To: b.id, Epoch: 1, NotBefore: now, Expires: now.Add(time.Hour),
	}, a.identity.PrivateKey)

	resp, err := b.svc.Activate(context.Background(), a.id, ActivateRequest{MoveID: id, Grant: grant})

	require.NoError(t, err)
	assert.Equal(t, movespec.TargetActive, resp.Phase)
	assert.Equal(t, "resumed", resp.Mode, "the stored first answer is returned")
	assert.Equal(t, 1, b.log.count("activate "))
}

func TestActivate_should_RefuseNilToken_When_SessionPortIsCalledDirectly(t *testing.T) {
	t.Parallel()
	_, b := movePair(t, nil)

	_, err := b.session.Activate(context.Background(), nil, StartContext{})

	require.ErrorIs(t, err, movespec.ErrNoToken)
}

func TestImport_should_RejectBundle_When_HashDiffersOrContentIsNotABundle(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	id := mintID(t, a)
	_, err := b.svc.Prepare(ctx, a.id, prepareRequestFor(id, a.session.info, 1, false))
	require.NoError(t, err)
	junk := []byte("not a bundle")
	_, err = b.svc.UploadChunk(ctx, a.id, id, 0, hashHex(junk), bytesReader(junk))
	require.NoError(t, err)

	_, err = b.svc.Import(ctx, a.id, ImportRequest{MoveID: id, BundleSHA256: hashHex([]byte("other")), TipSHA: testTip})
	assert.True(t, isCode(err, CodeHashMismatch), "declared hash differs from the staged bytes: %v", err)

	assert.NoDirExists(t, b.svc.stagingFor(id), "a failed import deletes the staged bytes")

	_, err = b.svc.UploadChunk(ctx, a.id, id, 0, hashHex(junk), bytesReader(junk))
	require.NoError(t, err)
	_, err = b.svc.Import(ctx, a.id, ImportRequest{MoveID: id, BundleSHA256: hashHex(junk), TipSHA: testTip})
	assert.True(t, isCode(err, CodeBadBundle), "a hash-correct non-bundle is refused by the extractor: %v", err)
	assert.Equal(t, 0, b.log.count("create-imported"), "nothing was imported")
	assert.Equal(t, 0, b.log.count("fetch "), "no branch was fetched for a bad bundle")
}

func TestTarget_should_TreatMoveAsUnknown_When_AnotherEnrolledHostNamesIt(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	ctx := context.Background()
	id := mintID(t, a)
	_, err := b.svc.Prepare(ctx, a.id, prepareRequestFor(id, a.session.info, 1, false))
	require.NoError(t, err)
	other := movespec.HostID("host_01M9NNVG8YRFYZ09EYAF3GQQKP")
	chunk := []byte("x")

	_, err = b.svc.UploadChunk(ctx, other, id, 0, hashHex(chunk), bytesReader(chunk))
	assert.True(t, isCode(err, CodeNotFound), "upload by a non-owner: %v", err)
	_, err = b.svc.Abort(ctx, other, AbortRequest{MoveID: id})
	assert.True(t, isCode(err, CodeNotFound), "abort by a non-owner: %v", err)
	st, err := b.svc.Status(ctx, other, id)
	require.NoError(t, err)
	assert.False(t, st.Known, "status leaks nothing about another host's move")
	assert.Equal(t, string(movespec.TargetPrepared), mustMove(t, b, id).Phase)
}

func TestStartMove_should_RefuseSession_When_ThisHostDoesNotOwnIt(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	require.NoError(t, a.store.PutOwnership(context.Background(), movespec.OwnershipRecord{
		SessionUUID: testUUID, OwnerHostID: b.id, Epoch: 3, State: movespec.OwnershipMoved, UpdatedAt: a.svc.now(),
	}))

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrNotOwner)
	assert.Equal(t, 0, a.log.count("quiesce "))
}

func TestMoveBack_should_UseHigherEpoch_When_SessionReturnsToTheSource(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})
	require.NoError(t, err)

	// B now owns the session at epoch 1; moving it back to A must fence at epoch 2 and A must accept it.
	serve(t, b, a, allowGate{allow: true})
	b.seedSession(t, []byte("conversation continued"))
	id2, err := b.svc.StartMove(context.Background(), testUUID, a.id, StartOptions{})

	require.NoError(t, err)
	assert.Equal(t, movespec.Epoch(2), mustMove(t, b, id2).Epoch)
	own := mustOwnership(t, a)
	assert.Equal(t, a.id, own.OwnerHostID)
	assert.Equal(t, movespec.Epoch(2), own.Epoch)
	assert.Equal(t, movespec.OwnershipOwned, own.State)
}
