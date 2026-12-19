package movespec

// MovePhase is a source-side phase of one move. The set is closed: timeouts and
// attention flags are SubState values on a phase, never phases of their own.
type MovePhase string

// Source phases, in order, then the terminals.
const (
	PhasePreparing       MovePhase = "PREPARING"
	PhaseQuiescing       MovePhase = "QUIESCING"
	PhaseTransferring    MovePhase = "TRANSFERRING"
	PhaseImportRequested MovePhase = "IMPORT_REQUESTED"
	PhaseImported        MovePhase = "IMPORTED"
	// PhaseFenced is the commit point: the source is archived and tombstoned.
	PhaseFenced     MovePhase = "FENCED"
	PhaseActivating MovePhase = "ACTIVATING"
	PhaseFinalized  MovePhase = "FINALIZED"

	PhaseAborted        MovePhase = "ABORTED"
	PhaseRolledBack     MovePhase = "ROLLED_BACK"
	PhaseForcedTakeover MovePhase = "FORCED_TAKEOVER"
)

// AllMovePhases lists every source phase; tests use it to prove exhaustiveness.
func AllMovePhases() []MovePhase {
	return []MovePhase{
		PhasePreparing, PhaseQuiescing, PhaseTransferring, PhaseImportRequested, PhaseImported,
		PhaseFenced, PhaseActivating, PhaseFinalized,
		PhaseAborted, PhaseRolledBack, PhaseForcedTakeover,
	}
}

// IsTerminal reports whether no event can leave the phase.
func (p MovePhase) IsTerminal() bool {
	switch p {
	case PhaseFinalized, PhaseAborted, PhaseRolledBack, PhaseForcedTakeover:
		return true
	case PhasePreparing, PhaseQuiescing, PhaseTransferring, PhaseImportRequested,
		PhaseImported, PhaseFenced, PhaseActivating:
		return false
	}
	return false
}

// IsPreCommit reports whether the move can still be aborted with no loss: the
// source holds everything and has not been fenced.
func (p MovePhase) IsPreCommit() bool {
	switch p {
	case PhasePreparing, PhaseQuiescing, PhaseTransferring, PhaseImportRequested, PhaseImported:
		return true
	case PhaseFenced, PhaseActivating, PhaseFinalized, PhaseAborted, PhaseRolledBack, PhaseForcedTakeover:
		return false
	}
	return false
}

// IsPostCommit reports whether the commit point has been written.
func (p MovePhase) IsPostCommit() bool {
	switch p {
	case PhaseFenced, PhaseActivating, PhaseFinalized, PhaseRolledBack, PhaseForcedTakeover:
		return true
	case PhasePreparing, PhaseQuiescing, PhaseTransferring, PhaseImportRequested, PhaseImported, PhaseAborted:
		return false
	}
	return false
}

// TargetPhase is a target-side phase, persisted in the target's own row.
type TargetPhase string

// Target phases.
const (
	TargetPrepared   TargetPhase = "PREPARED"
	TargetReceiving  TargetPhase = "RECEIVING"
	TargetReceived   TargetPhase = "RECEIVED"
	TargetImported   TargetPhase = "IMPORTED"
	TargetActivating TargetPhase = "ACTIVATING"
	TargetActive     TargetPhase = "ACTIVE"
	TargetAborted    TargetPhase = "ABORTED"
)

// AllTargetPhases lists every target phase.
func AllTargetPhases() []TargetPhase {
	return []TargetPhase{
		TargetPrepared, TargetReceiving, TargetReceived, TargetImported,
		TargetActivating, TargetActive, TargetAborted,
	}
}

// IsTerminal reports whether no event can leave the target phase.
func (p TargetPhase) IsTerminal() bool { return p == TargetActive || p == TargetAborted }

// SubState is a flag carried on a phase row; it is not a phase.
type SubState string

// Sub-states.
const (
	SubNone SubState = ""
	// SubNeedsAttention marks FENCED where the pane was still alive after the fence
	// on three release attempts, so no grant was sent.
	SubNeedsAttention SubState = "needs_attention"
	// SubTimedOut marks any non-terminal phase whose per-step deadline passed.
	SubTimedOut SubState = "timed_out"
	// SubActivatingNoPane marks target ACTIVATING found at boot with no live pane.
	SubActivatingNoPane SubState = "activating_no_pane"
)

// Valid reports whether s is one of the closed sub-states.
func (s SubState) Valid() bool {
	switch s {
	case SubNone, SubNeedsAttention, SubTimedOut, SubActivatingNoPane:
		return true
	}
	return false
}

// MoveRole says which side of a move a persisted row belongs to.
type MoveRole string

// Roles.
const (
	RoleSource MoveRole = "source"
	RoleTarget MoveRole = "target"
)

// OwnershipState is the fence read: who may run the session on this host.
type OwnershipState string

// Ownership states.
const (
	OwnershipOwned                    OwnershipState = "owned"
	OwnershipFencedAwaitingActivation OwnershipState = "fenced_awaiting_activation"
	OwnershipMoved                    OwnershipState = "moved"
	OwnershipImportPending            OwnershipState = "import_pending"
)

// Valid reports whether s is one of the closed ownership states.
func (s OwnershipState) Valid() bool {
	switch s {
	case OwnershipOwned, OwnershipFencedAwaitingActivation, OwnershipMoved, OwnershipImportPending:
		return true
	}
	return false
}

// MayRunLocally reports whether the host may start the session's pane.
func (s OwnershipState) MayRunLocally() bool { return s == OwnershipOwned }
