package reads

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
)

// ListAcAuditEvents returns the read-only audit trail of AC changes for an item.
// +api: ListAcAuditEvents
func (s *ReadHandlers) ListAcAuditEvents(
	ctx context.Context,
	req *connect.Request[sessionv1.ListAcAuditEventsRequest],
) (*connect.Response[sessionv1.ListAcAuditEventsResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	rows, err := s.storage.ListAcAudit(ctx, req.Msg.ItemId)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := make([]*sessionv1.AcAuditEvent, len(rows))
	for i, r := range rows {
		out[i] = &sessionv1.AcAuditEvent{
			Id: r.ID, ItemId: r.ItemID,
			// #nosec G115 -- index into one item's short AC list.
			CriterionIndex: int32(r.CriterionIndex),
			PreviousStatus: r.PreviousStatus, NewStatus: r.NewStatus, Reason: r.Reason, Outcome: r.Outcome,
			ActorClass: r.ActorClass, ActorSessionUuid: r.ActorSessionUUID, SessionVerified: r.SessionVerified,
			Source: r.Source, RemoteAddr: r.RemoteAddr, UserAgent: r.UserAgent,
			CreatedAt: timestamppb.New(r.CreatedAt),
		}
	}
	return connect.NewResponse(&sessionv1.ListAcAuditEventsResponse{Events: out}), nil
}
