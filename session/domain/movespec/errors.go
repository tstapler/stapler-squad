package movespec

import "errors"

// Sentinel errors for the move protocol value types.
var (
	ErrInvalidMoveID      = errors.New("movespec: invalid move id")
	ErrInvalidHostID      = errors.New("movespec: invalid host id")
	ErrInvalidSessionUUID = errors.New("movespec: invalid session uuid")

	// ErrIllegalTransition means the event is not legal in the current phase.
	ErrIllegalTransition = errors.New("movespec: illegal transition")
	// ErrPostCommitAbort means an abort was requested after the commit point; only
	// roll-forward, rollback with an attestation, or a forced takeover are legal.
	ErrPostCommitAbort = errors.New("movespec: abort after commit point")
	// ErrAlreadyActivating means a target abort lost the IMPORTED CAS to activation.
	ErrAlreadyActivating = errors.New("movespec: target already activating")

	ErrInvalidTitle       = errors.New("movespec: invalid title")
	ErrInvalidBranch      = errors.New("movespec: invalid branch name")
	ErrInvalidProjection  = errors.New("movespec: invalid projection")
	ErrUnsupportedProgram = errors.New("movespec: unsupported program kind")

	ErrBadSignature     = errors.New("movespec: bad grant signature")
	ErrAudienceMismatch = errors.New("movespec: grant audience mismatch")
	ErrGrantExpired     = errors.New("movespec: grant expired")
	ErrGrantNotYetValid = errors.New("movespec: grant not yet valid")
	ErrNoToken          = errors.New("movespec: no activation token")
	ErrUnknownSigner    = errors.New("movespec: unknown grant signer")

	ErrMoveInProgress   = errors.New("movespec: a move is already in progress for this session")
	ErrEpochNotMonotone = errors.New("movespec: epoch is not greater than the recorded epoch")
	ErrStalePhase       = errors.New("movespec: move is not in the expected phase")
	ErrStepConflict     = errors.New("movespec: step already recorded with a different request")
)
