package sessionretention

import "context"

// MoveHold is the consumer-side port through which the sweeper learns that a session
// is a moved-source tombstone or a pending import and must not be deleted.
type MoveHold interface {
	// Held reports whether retention must keep the session and why.
	Held(sessionUUID string) (reason string, held bool)
}

// MoveHoldSource is what the move store offers; *session.EntRepository satisfies it by
// promotion, so the composition root can pass it to NewMoveHoldAdapter without this
// leaf importing session/movestore.
type MoveHoldSource interface {
	MoveHold(ctx context.Context, sessionUUID string) (reason string, held bool, err error)
}

// NewMoveHoldAdapter adapts a MoveHoldSource to MoveHold. A lookup error holds the
// session: retention may only withhold a delete on doubt, never grant one.
func NewMoveHoldAdapter(src MoveHoldSource) MoveHold { return moveHoldAdapter{src: src} }

type moveHoldAdapter struct{ src MoveHoldSource }

func (a moveHoldAdapter) Held(sessionUUID string) (string, bool) {
	reason, held, err := a.src.MoveHold(context.Background(), sessionUUID)
	if err != nil {
		return "move_hold_unreadable", true
	}
	return reason, held
}

// SetMoveHold installs the move hold. nil (the default) disables it, so a build without
// session moves behaves exactly as before.
func (s *SessionRetentionSweeper) SetMoveHold(h MoveHold) { s.moveHold = h }
