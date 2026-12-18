package sessionmove

import (
	"context"
	"io"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/movestore"
)

// FlagReader reads the two config-only flags.
type FlagReader interface {
	SessionMoveEnabled() bool
	PeerWriteChannelEnabled() bool
}

// Store is the slice of movestore.Moves the service uses; *movestore.Moves satisfies it.
type Store interface {
	CreateMove(ctx context.Context, rec movespec.MoveRecord) error
	GetMove(ctx context.Context, id movespec.MoveID) (movespec.MoveRecord, error)
	AdvanceMove(ctx context.Context, id movespec.MoveID, from, to string) (movespec.MoveRecord, error)
	RecordMoveError(ctx context.Context, id movespec.MoveID, class, step, message string) error
	RecordMoveFallback(ctx context.Context, id movespec.MoveID, reason movespec.FallbackReason) error
	AdvanceMoveIfLapsed(ctx context.Context, id movespec.MoveID, from, to string, now time.Time) (movespec.MoveRecord, error)
	ExtendDeadline(ctx context.Context, id movespec.MoveID, deadline time.Time) error
	ListNonTerminalMoves(ctx context.Context) ([]movespec.MoveRecord, error)
	ListTerminalMoves(ctx context.Context, role movespec.MoveRole, since time.Time) ([]movespec.MoveRecord, error)
	GetOwnership(ctx context.Context, sessionUUID string) (movespec.OwnershipRecord, error)
	PutOwnership(ctx context.Context, rec movespec.OwnershipRecord) error
	CommitFence(ctx context.Context, in movestore.FenceInput) (movespec.OwnershipRecord, error)
	GetStep(ctx context.Context, moveID movespec.MoveID, step string) (movespec.StepRecord, bool, error)
	RecordStepWith(ctx context.Context, rec movespec.StepRecord, effect func(context.Context, *ent.Tx) error) (movespec.StepRecord, bool, error)
}

// SessionInfo is what the source needs to know about a live local session.
type SessionInfo struct {
	Projection       movespec.InstanceProjection
	Archived         bool
	Busy             bool
	PendingApprovals []string
	RepoOwner        string
	RepoName         string
}

// QuiesceResult is the proof that the pane is dead and the work is committed.
type QuiesceResult struct {
	TipSHA           string
	TranscriptPath   string // empty when the session has no transcript
	PaneDeadVerified bool
	// TranscriptNotLinked is set when the program carries a transcript but none was linked in time,
	// so the target will restart from the handoff summary.
	TranscriptNotLinked bool
}

// ImportedSession is what the target builds from a verified bundle. The adapter places
// the transcript and creates an archived, import_pending record that no automation starts.
type ImportedSession struct {
	MoveID         movespec.MoveID
	Projection     movespec.InstanceProjection
	WorktreePath   string
	TranscriptPath string // extracted file; empty when the bundle carried none
}

// StartContext tells the activating session why and how it is starting.
type StartContext struct {
	MoveID movespec.MoveID
	Epoch  movespec.Epoch
}

// SessionPort is the live-session side of a move. The adapter owns Instance, tmux and the
// process backend; PaneAlive is backend-neutral and must never be a literal tmux probe.
type SessionPort interface {
	// Source side.
	Snapshot(ctx context.Context, uuid movespec.SessionUUID) (SessionInfo, error)
	Quiesce(ctx context.Context, uuid movespec.SessionUUID, interrupt bool) (QuiesceResult, error)
	ResumeAfterAbort(ctx context.Context, uuid movespec.SessionUUID) error
	PaneAlive(ctx context.Context, uuid movespec.SessionUUID) (bool, error)
	// FenceLocal archives the live session and stops it (the in-memory half of the commit point).
	FenceLocal(ctx context.Context, uuid movespec.SessionUUID, at time.Time) error
	// UnfenceLocal compensates FenceLocal when the durable commit did not happen.
	UnfenceLocal(ctx context.Context, uuid movespec.SessionUUID) error
	// RestoreOwned makes the session live again after a rollback or forced takeover.
	RestoreOwned(ctx context.Context, uuid movespec.SessionUUID) error

	// Target side.
	PreflightTarget(ctx context.Context, req PrepareRequest) []Check
	CreateImported(ctx context.Context, in ImportedSession) (movespec.TranscriptMode, error)
	DeleteImported(ctx context.Context, uuid movespec.SessionUUID) error
	// Activate starts the imported session. It must refuse an invalid token itself.
	Activate(ctx context.Context, token *movespec.ActivationToken, sc StartContext) (mode string, err error)
}

// FetchRequest asks the target to land the pushed branch in a worktree and verify its tip.
type FetchRequest struct {
	MoveID      movespec.MoveID
	SessionUUID movespec.SessionUUID
	Branch      string
	Tip         string
	RepoOwner   string
	RepoName    string
	// PackPath is a receiver-staged git pack of Tip carried by a peer transport; when set the
	// branch is landed from it and no remote is contacted.
	PackPath string
}

// CodePort moves the code. PublishRef is create-only and CleanupRef is idempotent.
type CodePort interface {
	PublishRef(ctx context.Context, moveID movespec.MoveID, uuid movespec.SessionUUID, tip string) error
	FetchIntoWorktree(ctx context.Context, req FetchRequest) (worktreePath string, err error)
	CleanupRef(ctx context.Context, moveID movespec.MoveID) error
}

// FetchDiscarder is optionally implemented by a CodePort. DiscardFetched undoes what
// FetchIntoWorktree left on the target for the session (worktree, its git registration, a branch
// the move created); it is idempotent and does nothing when nothing was fetched.
type FetchDiscarder interface {
	DiscardFetched(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) error
}

// PeerClient is the source's signed channel to a target.
type PeerClient interface {
	Prepare(ctx context.Context, to movespec.HostID, req PrepareRequest) (PrepareResponse, error)
	// Upload sends the bundle in signed, hashed chunks and resumes from the offset the target reports.
	Upload(ctx context.Context, to movespec.HostID, moveID movespec.MoveID, bundle io.ReaderAt, size int64) error
	Import(ctx context.Context, to movespec.HostID, req ImportRequest) (ImportResponse, error)
	Activate(ctx context.Context, to movespec.HostID, req ActivateRequest) (ActivateResponse, error)
	Abort(ctx context.Context, to movespec.HostID, req AbortRequest) (AbortResponse, error)
	Status(ctx context.Context, to movespec.HostID, moveID movespec.MoveID) (StatusResponse, error)
}
