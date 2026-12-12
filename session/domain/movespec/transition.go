package movespec

import "fmt"

// Event is something that happens to the source side of a move.
type Event string

// Source events.
const (
	EventQuiesceRequested Event = "QuiesceRequested"
	EventQuiesced         Event = "Quiesced"
	EventUploadCommitted  Event = "UploadCommitted"
	EventImportConfirmed  Event = "ImportConfirmed"
	EventFenceCommitted   Event = "FenceCommitted"
	EventGrantSent        Event = "GrantSent"
	EventTargetActive     Event = "TargetActive"
	EventAbortRequested   Event = "AbortRequested"
	EventRollbackAttested Event = "RollbackAttested"
	EventForcedTakeover   Event = "ForcedTakeover"
)

// AllEvents lists every source event.
func AllEvents() []Event {
	return []Event{
		EventQuiesceRequested, EventQuiesced, EventUploadCommitted, EventImportConfirmed,
		EventFenceCommitted, EventGrantSent, EventTargetActive,
		EventAbortRequested, EventRollbackAttested, EventForcedTakeover,
	}
}

// Apply is the pure source transition function. An illegal event returns the
// unchanged phase and an error, so a caller can never advance on failure.
func Apply(p MovePhase, e Event) (MovePhase, error) {
	if next, ok := sourceTable[p][e]; ok {
		return next, nil
	}
	if e == EventAbortRequested && (p == PhaseFenced || p == PhaseActivating) {
		return p, fmt.Errorf("%w: phase %s", ErrPostCommitAbort, p)
	}
	return p, fmt.Errorf("%w: event %s in phase %s", ErrIllegalTransition, e, p)
}

var sourceTable = map[MovePhase]map[Event]MovePhase{
	PhasePreparing: {
		EventQuiesceRequested: PhaseQuiescing,
		EventAbortRequested:   PhaseAborted,
	},
	PhaseQuiescing: {
		EventQuiesced:       PhaseTransferring,
		EventAbortRequested: PhaseAborted,
	},
	PhaseTransferring: {
		EventUploadCommitted: PhaseImportRequested,
		EventAbortRequested:  PhaseAborted,
	},
	PhaseImportRequested: {
		EventImportConfirmed: PhaseImported,
		EventAbortRequested:  PhaseAborted,
	},
	PhaseImported: {
		EventFenceCommitted: PhaseFenced,
		EventAbortRequested: PhaseAborted,
	},
	PhaseFenced: {
		EventGrantSent:        PhaseActivating,
		EventRollbackAttested: PhaseRolledBack,
		EventForcedTakeover:   PhaseForcedTakeover,
	},
	PhaseActivating: {
		EventTargetActive:     PhaseFinalized,
		EventRollbackAttested: PhaseRolledBack,
		EventForcedTakeover:   PhaseForcedTakeover,
	},
}

// TargetEvent is something that happens to the target side of a move.
type TargetEvent string

// Target events.
const (
	TargetEventChunkReceived     TargetEvent = "ChunkReceived"
	TargetEventUploadCommitted   TargetEvent = "UploadCommitted"
	TargetEventImported          TargetEvent = "Imported"
	TargetEventActivateGranted   TargetEvent = "ActivateGranted"
	TargetEventStarted           TargetEvent = "Started"
	TargetEventAbort             TargetEvent = "Abort"
	TargetEventReleaseActivating TargetEvent = "ReleaseActivating"
)

// AllTargetEvents lists every target event.
func AllTargetEvents() []TargetEvent {
	return []TargetEvent{
		TargetEventChunkReceived, TargetEventUploadCommitted, TargetEventImported,
		TargetEventActivateGranted, TargetEventStarted, TargetEventAbort, TargetEventReleaseActivating,
	}
}

// ApplyTarget is the pure target transition function. IMPORTED to ACTIVATING and
// IMPORTED to ABORTED are the two mutually exclusive CASes; abort after the first
// wins returns ErrAlreadyActivating.
func ApplyTarget(p TargetPhase, e TargetEvent) (TargetPhase, error) {
	if next, ok := targetTable[p][e]; ok {
		return next, nil
	}
	if e == TargetEventAbort && (p == TargetActivating || p == TargetActive) {
		return p, fmt.Errorf("%w: phase %s", ErrAlreadyActivating, p)
	}
	return p, fmt.Errorf("%w: target event %s in phase %s", ErrIllegalTransition, e, p)
}

var targetTable = map[TargetPhase]map[TargetEvent]TargetPhase{
	TargetPrepared: {
		TargetEventChunkReceived: TargetReceiving,
		TargetEventAbort:         TargetAborted,
	},
	TargetReceiving: {
		TargetEventChunkReceived:   TargetReceiving,
		TargetEventUploadCommitted: TargetReceived,
		TargetEventAbort:           TargetAborted,
	},
	TargetReceived: {
		TargetEventImported: TargetImported,
		TargetEventAbort:    TargetAborted,
	},
	TargetImported: {
		TargetEventActivateGranted: TargetActivating,
		TargetEventAbort:           TargetAborted,
	},
	TargetActivating: {
		TargetEventStarted:           TargetActive,
		TargetEventReleaseActivating: TargetImported,
	},
}
