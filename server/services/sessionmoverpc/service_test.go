package sessionmoverpc

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeMoveRPCSvc struct {
	enabled   bool
	startID   movespec.MoveID
	startErr  error
	gotUUID   movespec.SessionUUID
	gotOpts   sessionmove.StartOptions
	cancelled []movespec.MoveID
	dry       sessionmove.PrepareResponse
}

func (f *fakeMoveRPCSvc) Enabled() bool { return f.enabled }
func (f *fakeMoveRPCSvc) DryRun(context.Context, movespec.SessionUUID, movespec.HostID, ...sessionmove.StartOptions) (sessionmove.PrepareResponse, error) {
	return f.dry, nil
}
func (f *fakeMoveRPCSvc) StartMove(_ context.Context, u movespec.SessionUUID, _ movespec.HostID, o sessionmove.StartOptions) (movespec.MoveID, error) {
	f.gotUUID, f.gotOpts = u, o
	return f.startID, f.startErr
}
func (f *fakeMoveRPCSvc) CancelMove(_ context.Context, id movespec.MoveID) error {
	f.cancelled = append(f.cancelled, id)
	return nil
}

type fakeMoveRPCStore struct {
	recs map[movespec.MoveID]movespec.MoveRecord
}

func (s fakeMoveRPCStore) GetMove(_ context.Context, id movespec.MoveID) (movespec.MoveRecord, error) {
	r, ok := s.recs[id]
	if !ok {
		return movespec.MoveRecord{}, domain.ErrNotFound
	}
	return r, nil
}
func (s fakeMoveRPCStore) ListNonTerminalMoves(context.Context) ([]movespec.MoveRecord, error) {
	out := make([]movespec.MoveRecord, 0, len(s.recs))
	for _, r := range s.recs {
		out = append(out, r)
	}
	return out, nil
}

func boundRPC(enabled bool) (*Service, *fakeMoveRPCSvc) {
	svc := &fakeMoveRPCSvc{enabled: enabled, startID: "m1"}
	store := fakeMoveRPCStore{recs: map[movespec.MoveID]movespec.MoveRecord{
		"m1": {ID: "m1", SessionUUID: "u", Role: movespec.RoleSource, PeerHostID: "t", Phase: "quiescing", Epoch: 3,
			TranscriptMode: movespec.TranscriptResumed, CreatedAt: time.Unix(5, 0), UpdatedAt: time.Unix(6, 0)},
	}}
	h := New()
	h.Bind(svc, store)
	return h, svc
}

func TestSessionMoveRPC_should_RefuseEverything_When_UnboundOrDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	unbound := New()
	_, err := unbound.GetSessionMove(ctx, connect.NewRequest(&sessionv1.GetSessionMoveRequest{MoveId: "m1"}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	off, svc := boundRPC(false)
	_, err = off.StartSessionMove(ctx, connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: "u"}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Empty(t, svc.gotUUID, "a disabled service must never start a move")
}

func TestSessionMoveRPC_should_StartAndReportStatus_When_Enabled(t *testing.T) {
	t.Parallel()
	h, svc := boundRPC(true)
	resp, err := h.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{
		SessionUuid: "u", TargetHostId: "t", Interrupt: true, CodeTransport: "peer-bundle",
	}))
	require.NoError(t, err)
	assert.Equal(t, movespec.SessionUUID("u"), svc.gotUUID)
	assert.True(t, svc.gotOpts.Interrupt)
	assert.Equal(t, "peer-bundle", svc.gotOpts.CodeTransport)
	assert.Equal(t, "m1", resp.Msg.Status.MoveId)
	assert.Equal(t, "quiescing", resp.Msg.Status.Phase)
	assert.Equal(t, uint64(3), resp.Msg.Status.Epoch)
	assert.Equal(t, "resumed", resp.Msg.Status.TranscriptMode)
}

func TestSessionMoveRPC_should_StillReportTheMove_When_DrivingStoppedEarly(t *testing.T) {
	t.Parallel()
	h, svc := boundRPC(true)
	svc.startErr = errors.New("peer unreachable")
	resp, err := h.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: "u"}))
	require.NoError(t, err, "the id exists, so the caller can poll instead of retrying")
	assert.Equal(t, "m1", resp.Msg.Status.MoveId)
}

func TestSessionMoveRPC_should_SurfaceTheRecordedStepError_When_DrivingStopped(t *testing.T) {
	t.Parallel()
	h := New()
	svc := &fakeMoveRPCSvc{enabled: true, startID: "m1", startErr: errors.New("peer unreachable")}
	h.Bind(svc, fakeMoveRPCStore{recs: map[movespec.MoveID]movespec.MoveRecord{
		"m1": {ID: "m1", Phase: "QUIESCING", LastErrorClass: "internal", LastErrorStep: "QUIESCING", LastError: "pane still alive"},
	}})

	started, err := h.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: "u"}))
	require.NoError(t, err)
	polled, err := h.GetSessionMove(context.Background(), connect.NewRequest(&sessionv1.GetSessionMoveRequest{MoveId: "m1"}))
	require.NoError(t, err)

	for _, got := range []*sessionv1.SessionMoveStatus{started.Msg.Status, polled.Msg.Status} {
		assert.Equal(t, "QUIESCING", got.LastErrorStep)
		assert.Equal(t, "pane still alive", got.LastError, "the recorded step error wins over the start error")
		assert.Equal(t, "internal", got.LastErrorClass)
	}
}

func TestSessionMoveRPC_should_FallBackToTheStartError_When_NothingWasRecorded(t *testing.T) {
	t.Parallel()
	h, svc := boundRPC(true)
	svc.startErr = errors.New("peer unreachable")

	resp, err := h.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: "u"}))

	require.NoError(t, err)
	assert.Equal(t, "peer unreachable", resp.Msg.Status.LastError)
}

func TestSessionMoveRPC_should_MapErrors_When_NoMoveWasCreated(t *testing.T) {
	t.Parallel()
	h, svc := boundRPC(true)
	svc.startID = ""
	for err, want := range map[error]connect.Code{
		sessionmove.ErrSessionBusy:      connect.CodeFailedPrecondition,
		sessionmove.ErrSessionNotLive:   connect.CodeNotFound,
		sessionmove.ErrUnknownTransport: connect.CodeInvalidArgument,
		errors.New("boom"):              connect.CodeInternal,
	} {
		svc.startErr = err
		_, got := h.StartSessionMove(context.Background(), connect.NewRequest(&sessionv1.StartSessionMoveRequest{SessionUuid: "u"}))
		assert.Equal(t, want, connect.CodeOf(got), err.Error())
	}
}

func TestSessionMoveRPC_should_ListCancelAndCheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, svc := boundRPC(true)
	list, err := h.ListSessionMoves(ctx, connect.NewRequest(&sessionv1.ListSessionMovesRequest{}))
	require.NoError(t, err)
	assert.Len(t, list.Msg.Moves, 1)

	_, err = h.CancelSessionMove(ctx, connect.NewRequest(&sessionv1.CancelSessionMoveRequest{MoveId: "m1"}))
	require.NoError(t, err)
	assert.Equal(t, []movespec.MoveID{"m1"}, svc.cancelled)

	_, err = h.GetSessionMove(ctx, connect.NewRequest(&sessionv1.GetSessionMoveRequest{MoveId: "zz"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	svc.dry = sessionmove.PrepareResponse{OK: false, Checks: []sessionmove.Check{{ID: "repo_known", Status: sessionmove.CheckFail, Blocking: true, FixHint: "clone it"}}}
	chk, err := h.CheckSessionMove(ctx, connect.NewRequest(&sessionv1.CheckSessionMoveRequest{SessionUuid: "u", TargetHostId: "t"}))
	require.NoError(t, err)
	assert.False(t, chk.Msg.Ok)
	assert.Equal(t, "clone it", chk.Msg.Checks[0].FixHint)
}

func TestSessionMoveRPC_should_ReportFallbackReason_When_TheMoveRestartsFromTheSummary(t *testing.T) {
	t.Parallel()
	h := New()
	h.Bind(&fakeMoveRPCSvc{enabled: true}, fakeMoveRPCStore{recs: map[movespec.MoveID]movespec.MoveRecord{
		"m1": {ID: "m1", Phase: "QUIESCING", FallbackReason: movespec.FallbackTranscriptNotLinked},
	}})

	got, err := h.GetSessionMove(context.Background(), connect.NewRequest(&sessionv1.GetSessionMoveRequest{MoveId: "m1"}))

	require.NoError(t, err)
	assert.Equal(t, "transcript_not_linked", got.Msg.Status.FallbackReason)
}
