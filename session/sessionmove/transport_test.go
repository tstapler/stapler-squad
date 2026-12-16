package sessionmove

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movebundle"
)

// fakeTransport carries "PACK:<tip>" the way a pack transport carries a packfile.
type fakeTransport struct {
	name      string
	log       *callLog
	offer     TransportOffer
	usableErr error
	stageErr  error
	skipPack  bool // stage without putting the pack in the bundle
	mkInbox   bool // Offer creates the inbox directory, as the rsync transport does

	mu         sync.Mutex
	stagedWith []TransportOffer
}

func (f *fakeTransport) Name() string { return f.name }

func (f *fakeTransport) Offer(_ context.Context, in OfferInput) TransportOffer {
	if f.mkInbox && in.InboxDir != "" {
		_ = os.MkdirAll(in.InboxDir, 0o700)
	}
	return f.offer
}

func (f *fakeTransport) Usable(context.Context, TransportOffer) error { return f.usableErr }

func (f *fakeTransport) Stage(_ context.Context, in StageInput) (StageResult, error) {
	f.log.add("stage-%s", f.name)
	f.mu.Lock()
	f.stagedWith = append(f.stagedWith, in.Offer)
	f.mu.Unlock()
	if f.stageErr != nil {
		return StageResult{}, f.stageErr
	}
	if f.skipPack {
		return StageResult{}, nil
	}
	return StageResult{PackInBundle: true}, os.WriteFile(in.PackOut, []byte("PACK:"+in.Tip), 0o600)
}

func (f *fakeTransport) Unstage(context.Context, movespec.MoveID) error {
	f.log.add("unstage-%s", f.name)
	return nil
}

func (f *fakeTransport) PackPath(in LandInput) (string, error) {
	p, ok := in.Extracted.Path(movebundle.KindGitPack)
	if !ok {
		return "", errors.New("no git_pack member")
	}
	return p, nil
}

func withPackTransport(a, b *host) (src, dst *fakeTransport) {
	src = &fakeTransport{name: TransportPeerBundle, log: a.log}
	dst = &fakeTransport{name: TransportPeerBundle, log: b.log, offer: TransportOffer{Available: true, Haves: []string{"1111111111111111111111111111111111111111"}}}
	a.svc.Transports = []CodeTransport{src}
	b.svc.Transports = []CodeTransport{dst}
	return src, dst
}

func TestStartMove_should_CarryCodeInTheBundleAndNeverTouchOrigin_When_PeerBundleRequested(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, _ := withPackTransport(a, b)

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportPeerBundle})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	assert.Zero(t, a.log.count("publish-ref "), "no remote publish")
	assert.Zero(t, b.log.count("fetch "+string(id))-b.log.count("fetch-pack "), "the target never fetched from a remote")
	assert.Equal(t, 1, b.log.count("fetch-pack "), "the target landed the branch from the staged pack")
	require.Len(t, src.stagedWith, 1)
	assert.Equal(t, []string{"1111111111111111111111111111111111111111"}, src.stagedWith[0].Haves, "the target's advertised tips reach the source's pack builder")
	left, _ := filepath.Glob(filepath.Join(a.svc.StagingDir, "*"))
	assert.Empty(t, left, "the staged pack and bundle are removed")
	left, _ = filepath.Glob(filepath.Join(b.svc.StagingDir, "*"))
	assert.Empty(t, left)
}

func TestStartMove_should_FallBackToPeerBundleWithWarning_When_AutoAndOriginPublishFails(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	withPackTransport(a, b)
	a.code.pubErr = errors.New("credential helper is waiting for a browser login")
	var warnings []MoveWarning
	a.svc.OnWarning = func(w MoveWarning) { warnings = append(warnings, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportAuto})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	require.Len(t, warnings, 1)
	assert.Equal(t, CodeTransportFallback, warnings[0].Code)
	assert.Contains(t, warnings[0].Detail, "credential helper")
	assert.Equal(t, 2, a.log.count("cleanup-ref "), "the failed origin attempt is discarded at once and again in final cleanup")
	assert.Equal(t, 1, b.log.count("fetch-pack "))
}

func TestStartMove_should_RetryOriginCleanupAtTheEnd_When_FallbackDiscardFailed(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	withPackTransport(a, b)
	a.code.pubErr = errors.New("push rejected after partially writing the ref")
	a.code.setCleanupErr(errors.New("remote unreachable"))
	var warnings []MoveWarning
	a.svc.OnWarning = func(w MoveWarning) { warnings = append(warnings, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportAuto})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	codes := make([]string, 0, len(warnings))
	for _, w := range warnings {
		codes = append(codes, w.Code)
	}
	assert.Contains(t, codes, CodeTransportUnstageFailed, "a failed discard is surfaced, not swallowed")
	assert.GreaterOrEqual(t, a.log.count("cleanup-ref "), 2, "final cleanup retries the transport that failed, not only the chosen one")
}

func TestStartMove_should_UseOriginAndStayOnIt_When_AutoAndOriginWorks(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, _ := withPackTransport(a, b)

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportAuto})

	require.NoError(t, err)
	assert.Equal(t, string(movespec.PhaseFinalized), mustMove(t, a, id).Phase)
	assert.Equal(t, 1, a.log.count("publish-ref "))
	assert.Empty(t, src.stagedWith, "peer-bundle is never staged when origin succeeds")
}

func TestStartMove_should_NotFallBack_When_OriginIsExplicitAndFails(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, _ := withPackTransport(a, b)
	a.code.pubErr = errors.New("push rejected")

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportOrigin})

	require.ErrorContains(t, err, "push rejected")
	assert.Empty(t, src.stagedWith, "an explicit transport never falls back silently")
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
}

func TestStartMove_should_UseServiceDefault_When_MoveNamesNoTransport(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	withPackTransport(a, b)
	a.svc.DefaultTransport = TransportPeerBundle

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Zero(t, a.log.count("publish-ref "))
	assert.Equal(t, 1, b.log.count("fetch-pack "))
}

func TestStartMove_should_RefuseBeforeQuiesce_When_TargetCannotUseRequestedTransport(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, dst := withPackTransport(a, b)
	src.name, dst.name = TransportRsync, TransportRsync
	dst.offer = TransportOffer{Reason: "rsync is not installed on the target"}

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportRsync})

	require.ErrorIs(t, err, ErrPreflightFailed)
	assert.Contains(t, err.Error(), CheckCodeTransport)
	assert.Zero(t, a.log.count("quiesce "), "the pane is never stopped for an unusable transport")
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
}

func TestStartMove_should_RefuseBeforeQuiesce_When_SourceCannotUseRequestedTransport(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, dst := withPackTransport(a, b)
	src.name, dst.name = TransportRsync, TransportRsync
	dst.offer = TransportOffer{Available: true}
	src.usableErr = errors.New("rsync is not installed on the source")

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportRsync})

	require.ErrorIs(t, err, ErrPreflightFailed)
	assert.Contains(t, err.Error(), "rsync is not installed on the source")
	assert.Zero(t, a.log.count("quiesce "))
}

func TestStartMove_should_RejectUnknownTransportBeforeCreatingAMove(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: "carrier-pigeon"})

	require.ErrorIs(t, err, ErrUnknownTransport)
	moves, lerr := a.store.ListNonTerminalMoves(context.Background())
	require.NoError(t, lerr)
	assert.Empty(t, moves)
}

func TestStartMove_should_AbortAndResumeSession_When_PackTransportOmitsThePackFromTheBundle(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, _ := withPackTransport(a, b)
	src.skipPack = true

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportPeerBundle})

	require.Error(t, err)
	assert.True(t, isCode(err, CodeBadBundle), "the target names the missing member: %v", err)
	assert.Equal(t, string(movespec.PhaseAborted), mustMove(t, a, id).Phase)
	assert.Equal(t, 1, a.log.count("unstage-"+TransportPeerBundle))
}

func TestDryRun_should_ReportTransportCheck_When_TargetDoesNotOfferIt(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	src, dst := withPackTransport(a, b)
	src.name, dst.name = TransportRsync, TransportRsync
	dst.offer = TransportOffer{Reason: "STAPLER_SQUAD_MOVE_RSYNC_TARGET is not set on the target"}

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id, StartOptions{CodeTransport: TransportRsync})

	require.NoError(t, err)
	assert.False(t, resp.OK)
	var found Check
	for _, c := range resp.Checks {
		if c.ID == CheckCodeTransport {
			found = c
		}
	}
	assert.True(t, found.Blocking)
	assert.Contains(t, found.FixHint, "RSYNC_TARGET")
}

func TestRequestedTransports_should_StayOffTheWire_When_OnlyOrigin(t *testing.T) {
	t.Parallel()
	assert.Nil(t, requestedTransports([]string{TransportOrigin}), "a plain origin move is byte-identical to an older source")
	assert.Equal(t, []string{TransportOrigin, TransportPeerBundle}, requestedTransports([]string{TransportOrigin, TransportPeerBundle}))
}

func TestPlanTransports_should_TreatOriginAsAvailable_When_OlderTargetSendsNoOffers(t *testing.T) {
	t.Parallel()
	a, _ := movePair(t, nil)
	plan, err := a.svc.planTransports(context.Background(), []string{TransportOrigin}, nil)
	require.NoError(t, err)
	require.Len(t, plan.Usable, 1)
	_, err = a.svc.planTransports(context.Background(), []string{TransportPeerBundle}, nil)
	require.Error(t, err, "a non-origin transport the target did not offer is unusable")
}

func TestPrepare_should_RemoveTheInbox_When_TheMoveIsRefused(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	_, dst := withPackTransport(a, b)
	dst.name, dst.mkInbox = TransportRsync, true
	dst.offer = TransportOffer{Reason: "no rsync"}
	id := mintID(t, b)

	resp, err := b.svc.Prepare(context.Background(), a.id, prepareRequestFor(id, a.session.info, 1, false, TransportRsync))

	require.NoError(t, err)
	require.False(t, resp.OK)
	assert.NoDirExists(t, b.svc.stagingFor(id), "a refused prepare leaves no staging directory behind")
}
