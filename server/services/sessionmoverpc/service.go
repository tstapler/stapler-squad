// Package sessionmoverpc serves SessionMoveService: start, check, list, cancel and report session moves.
package sessionmoverpc

import (
	"context"
	"errors"
	"sync/atomic"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveRPCService is the slice of *sessionmove.Service the RPC handler uses.
type moveRPCService interface {
	Enabled() bool
	DryRun(ctx context.Context, uuid movespec.SessionUUID, to movespec.HostID, opts ...sessionmove.StartOptions) (sessionmove.PrepareResponse, error)
	StartMove(ctx context.Context, uuid movespec.SessionUUID, to movespec.HostID, opts sessionmove.StartOptions) (movespec.MoveID, error)
	CancelMove(ctx context.Context, id movespec.MoveID) error
}

// moveRPCStore is the slice of the move store the handler reads.
type moveRPCStore interface {
	GetMove(ctx context.Context, id movespec.MoveID) (movespec.MoveRecord, error)
	ListNonTerminalMoves(ctx context.Context) ([]movespec.MoveRecord, error)
}

// sessionMoveRPC serves SessionMoveService. The move service is built after the HTTP server
// (it needs the host registry), so it is bound late; until then every call is a precondition
// failure, the same answer as the flags being off.
type Service struct {
	sessionv1connect.UnimplementedSessionMoveServiceHandler
	bound atomic.Pointer[moveRPCBinding]
}

type moveRPCBinding struct {
	svc   moveRPCService
	store moveRPCStore
}

var _ sessionv1connect.SessionMoveServiceHandler = (*Service)(nil)

// New returns an unbound service.
func New() *Service { return &Service{} }

// Bind attaches the move service and store.
func (h *Service) Bind(svc moveRPCService, store moveRPCStore) {
	h.bound.Store(&moveRPCBinding{svc: svc, store: store})
}

var errMovesOff = connect.NewError(connect.CodeFailedPrecondition, errors.New("session moves are disabled: turn on session_move and peer_write_channel"))

func (h *Service) binding() (*moveRPCBinding, error) {
	b := h.bound.Load()
	if b == nil || !b.svc.Enabled() {
		return nil, errMovesOff
	}
	return b, nil
}

// +api: CheckSessionMove
func (h *Service) CheckSessionMove(ctx context.Context, req *connect.Request[sessionv1.CheckSessionMoveRequest]) (*connect.Response[sessionv1.CheckSessionMoveResponse], error) {
	b, err := h.binding()
	if err != nil {
		return nil, err
	}
	resp, err := b.svc.DryRun(ctx, movespec.SessionUUID(req.Msg.SessionUuid), movespec.HostID(req.Msg.TargetHostId),
		sessionmove.StartOptions{CodeTransport: req.Msg.CodeTransport})
	if err != nil {
		return nil, moveRPCError(err)
	}
	out := &sessionv1.CheckSessionMoveResponse{Ok: resp.OK}
	for _, c := range resp.Checks {
		out.Checks = append(out.Checks, &sessionv1.SessionMoveCheck{Id: c.ID, Status: c.Status, FixHint: c.FixHint, Blocking: c.Blocking})
	}
	return connect.NewResponse(out), nil
}

// +api: StartSessionMove
func (h *Service) StartSessionMove(ctx context.Context, req *connect.Request[sessionv1.StartSessionMoveRequest]) (*connect.Response[sessionv1.StartSessionMoveResponse], error) {
	b, err := h.binding()
	if err != nil {
		return nil, err
	}
	id, startErr := b.svc.StartMove(ctx, movespec.SessionUUID(req.Msg.SessionUuid), movespec.HostID(req.Msg.TargetHostId),
		sessionmove.StartOptions{Interrupt: req.Msg.Interrupt, CodeTransport: req.Msg.CodeTransport})
	if id == "" {
		return nil, moveRPCError(startErr)
	}
	// The id exists even when driving stopped; report the stored state so the caller can poll.
	st, err := h.statusOf(ctx, b, id)
	if err != nil {
		return nil, err
	}
	if startErr != nil {
		log.Warn("session move stopped while driving", "move_id", string(id), "err", startErr)
		if st.LastError == "" {
			st.LastError = startErr.Error() // the step recorded nothing (for example the store read failed)
		}
	}
	return connect.NewResponse(&sessionv1.StartSessionMoveResponse{Status: st}), nil
}

// +api: GetSessionMove
func (h *Service) GetSessionMove(ctx context.Context, req *connect.Request[sessionv1.GetSessionMoveRequest]) (*connect.Response[sessionv1.GetSessionMoveResponse], error) {
	b, err := h.binding()
	if err != nil {
		return nil, err
	}
	st, err := h.statusOf(ctx, b, movespec.MoveID(req.Msg.MoveId))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&sessionv1.GetSessionMoveResponse{Status: st}), nil
}

// +api: ListSessionMoves
func (h *Service) ListSessionMoves(ctx context.Context, _ *connect.Request[sessionv1.ListSessionMovesRequest]) (*connect.Response[sessionv1.ListSessionMovesResponse], error) {
	b, err := h.binding()
	if err != nil {
		return nil, err
	}
	recs, err := b.store.ListNonTerminalMoves(ctx)
	if err != nil {
		return nil, moveRPCError(err)
	}
	out := &sessionv1.ListSessionMovesResponse{}
	for _, r := range recs {
		out.Moves = append(out.Moves, moveStatusProto(r))
	}
	return connect.NewResponse(out), nil
}

// +api: CancelSessionMove
func (h *Service) CancelSessionMove(ctx context.Context, req *connect.Request[sessionv1.CancelSessionMoveRequest]) (*connect.Response[sessionv1.CancelSessionMoveResponse], error) {
	b, err := h.binding()
	if err != nil {
		return nil, err
	}
	id := movespec.MoveID(req.Msg.MoveId)
	if err := b.svc.CancelMove(ctx, id); err != nil {
		return nil, moveRPCError(err)
	}
	st, err := h.statusOf(ctx, b, id)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&sessionv1.CancelSessionMoveResponse{Status: st}), nil
}

func (h *Service) statusOf(ctx context.Context, b *moveRPCBinding, id movespec.MoveID) (*sessionv1.SessionMoveStatus, error) {
	rec, err := b.store.GetMove(ctx, id)
	if err != nil {
		return nil, moveRPCError(err)
	}
	return moveStatusProto(rec), nil
}

func moveStatusProto(r movespec.MoveRecord) *sessionv1.SessionMoveStatus {
	return &sessionv1.SessionMoveStatus{
		MoveId: string(r.ID), SessionUuid: string(r.SessionUUID), Role: string(r.Role), PeerHostId: string(r.PeerHostID),
		Phase: r.Phase, Terminal: r.Terminal, Epoch: uint64(r.Epoch), LastErrorClass: r.LastErrorClass, LastErrorStep: r.LastErrorStep, LastError: r.LastError,
		TranscriptMode: string(r.TranscriptMode), FallbackReason: string(r.FallbackReason), CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt),
	}
}

// moveRPCError maps move errors to Connect codes; the message is the error text, which carries
// ids and codes only.
func moveRPCError(err error) error {
	var pe *sessionmove.Error
	switch {
	case err == nil:
		return connect.NewError(connect.CodeInternal, errors.New("move failed"))
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, sessionmove.ErrSessionNotLive):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, sessionmove.ErrMovesDisabled), errors.Is(err, sessionmove.ErrSessionBusy),
		errors.Is(err, sessionmove.ErrNotOwner), errors.Is(err, sessionmove.ErrNotMovable), errors.Is(err, sessionmove.ErrPaneAlive), errors.Is(err, movespec.ErrMoveInProgress),
		errors.Is(err, movespec.ErrUnsupportedProgram):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, sessionmove.ErrUnknownTransport):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.As(err, &pe) && pe.Code == sessionmove.CodeUnauthenticated:
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}
