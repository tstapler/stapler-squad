package movespec

import "time"

// MoveRecord is one host's durable view of one move: the DTO the movestore leaf
// returns instead of an ent row. Phase holds a MovePhase for a source row and a
// TargetPhase for a target row.
type MoveRecord struct {
	ID             MoveID
	SessionUUID    SessionUUID
	Role           MoveRole
	PeerHostID     HostID
	Phase          string
	SubState       SubState
	Terminal       bool
	Epoch          Epoch
	BundleSHA256   string
	BundleBytes    int64
	FallbackReason FallbackReason
	TranscriptMode TranscriptMode
	LastErrorClass string
	LastErrorStep  string
	LastError      string
	IntentAt       time.Time
	DeadlineAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SourcePhase returns Phase as a source phase; meaningful only when Role is RoleSource.
func (r MoveRecord) SourcePhase() MovePhase { return MovePhase(r.Phase) }

// TargetPhase returns Phase as a target phase; meaningful only when Role is RoleTarget.
func (r MoveRecord) TargetPhase() TargetPhase { return TargetPhase(r.Phase) }

// OwnershipRecord is the per-session fence read.
type OwnershipRecord struct {
	SessionUUID   SessionUUID
	OwnerHostID   HostID
	Epoch         Epoch
	State         OwnershipState
	MovedToHostID HostID
	TombstoneAt   *time.Time
	// RetentionHold is the reason retention must not delete the session; empty means no hold.
	RetentionHold string
	UpdatedAt     time.Time
}

// RetentionHoldMovedTombstone is the hold reason the fence writes.
const RetentionHoldMovedTombstone = "moved_tombstone"

// StepRecord is a stored protocol response keyed by (move id, step).
type StepRecord struct {
	MoveID        MoveID
	Step          string
	RequestSHA256 string
	Status        int
	Body          []byte
}

// IsTerminalPhase reports whether phase ends a move of the given role.
func IsTerminalPhase(role MoveRole, phase string) bool {
	if role == RoleTarget {
		return TargetPhase(phase).IsTerminal()
	}
	return MovePhase(phase).IsTerminal()
}
