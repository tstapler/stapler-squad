package services

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
)

// MoveTombstoneLookup tells the lifecycle RPCs whether a session was moved to another host.
// The composition root adapts the move store to it; nil (the default) means no session
// moves exist, so behaviour is unchanged.
type MoveTombstoneLookup interface {
	// MovedTo returns the destination host and true when the session is fenced for a move
	// or already moved.
	MovedTo(ctx context.Context, sessionUUID string) (host string, moved bool, err error)
}

// SetMoveTombstoneLookup installs the lookup; call it before serving.
func (s *SessionService) SetMoveTombstoneLookup(l MoveTombstoneLookup) {
	s.moveTombstones.Store(&l)
}

// refuseIfMoved returns FailedPrecondition for a moved-source tombstone and Unavailable
// when the lookup fails (an unreadable fence must not allow an unarchive).
func (s *SessionService) refuseIfMoved(ctx context.Context, sessionUUID string) error {
	lp := s.moveTombstones.Load()
	if lp == nil || *lp == nil || sessionUUID == "" {
		return nil
	}
	host, moved, err := (*lp).MovedTo(ctx, sessionUUID)
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, fmt.Errorf("cannot confirm the session was not moved: %w", err))
	}
	if moved {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("This session was moved to %s. Use Move back or Take it back.", host)) //nolint:staticcheck // user-facing sentence, per the move UX copy
	}
	return nil
}
