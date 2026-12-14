package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveTargetHost is the target's record and process side. Create must leave the session
// archived and unstarted so no automation can start it before Activate.
type moveTargetHost interface {
	Exists(uuid movespec.SessionUUID) bool
	Create(ctx context.Context, in sessionmove.ImportedSession) error
	Delete(ctx context.Context, uuid movespec.SessionUUID) error
	// StartMoved clears the archive mark and starts the session with the move context, reporting
	// whether the conversation resumed or fell back to the handoff summary.
	StartMoved(ctx context.Context, uuid movespec.SessionUUID, sc sessionmove.StartContext) (movespec.TranscriptMode, error)
	ProgramInstalled(kind movespec.ProgramKind) bool
	// RepoKnown reports whether the request's repository is cloned on this host.
	RepoKnown(req sessionmove.PrepareRequest) bool
}

// moveTranscriptPlacer puts a bundle transcript where the program resumes it from.
type moveTranscriptPlacer interface {
	Place(ctx context.Context, in sessionmove.ImportedSession) error
}

// liveMoveTarget is the target half of sessionmove.SessionPort.
type liveMoveTarget struct {
	Host        moveTargetHost
	Transcripts moveTranscriptPlacer
}

var errMoveTokenRequired = errors.New("sessionmove: activation requires a verified token")

func (t liveMoveTarget) PreflightTarget(_ context.Context, req sessionmove.PrepareRequest) []sessionmove.Check {
	absent := sessionmove.Check{ID: "session_absent", Status: sessionmove.CheckPass, Blocking: true}
	if t.Host.Exists(req.SessionUUID) {
		absent.Status, absent.FixHint = sessionmove.CheckFail, "a session with this id already exists on the target"
	}
	repo := sessionmove.Check{ID: "repo_known", Status: sessionmove.CheckPass, Blocking: true}
	identity := sessionmove.Check{ID: sessionmove.CheckRepoIdentityPresent, Status: sessionmove.CheckPass, Blocking: true}
	switch {
	case req.RepoOwner == "" || req.RepoName == "":
		identity.Status = sessionmove.CheckFail
		identity.FixHint = "the request names no GitHub owner and repository, so no repository on the target can be matched"
		repo.Status = sessionmove.CheckFail
		repo.FixHint = "unknown until the repository identity is available"
	case !t.Host.RepoKnown(req):
		repo.Status, repo.FixHint = sessionmove.CheckFail, "clone "+req.RepoOwner+"/"+req.RepoName+" on the target first"
	}
	return []sessionmove.Check{absent, repo, identity}
}

func (t liveMoveTarget) CreateImported(ctx context.Context, in sessionmove.ImportedSession) (movespec.TranscriptMode, error) {
	if !in.Projection.ProgramKind.Movable() || !t.Host.ProgramInstalled(in.Projection.ProgramKind) {
		return "", fmt.Errorf("%w: program %s is not installed on the target", movespec.ErrUnsupportedProgram, in.Projection.ProgramKind)
	}
	mode := movespec.TranscriptSummaryFallback
	if in.TranscriptPath != "" && in.Projection.ProgramKind.CarriesClaudeTranscript() {
		if err := t.Transcripts.Place(ctx, in); err != nil {
			return "", fmt.Errorf("place transcript: %w", err)
		}
		mode = movespec.TranscriptResumed
	}
	if err := t.Host.Create(ctx, in); err != nil {
		return "", fmt.Errorf("create imported session: %w", err)
	}
	return mode, nil
}

// DeleteImported is idempotent: a missing session is already deleted.
func (t liveMoveTarget) DeleteImported(ctx context.Context, uuid movespec.SessionUUID) error {
	if !t.Host.Exists(uuid) {
		return nil
	}
	return t.Host.Delete(ctx, uuid)
}

// Activate refuses an invalid token itself, as the port contract requires.
func (t liveMoveTarget) Activate(ctx context.Context, token *movespec.ActivationToken, sc sessionmove.StartContext) (string, error) {
	if err := token.Require(); err != nil {
		return "", fmt.Errorf("%w: %v", errMoveTokenRequired, err)
	}
	uuid := token.Grant().SessionUUID
	mode, err := t.Host.StartMoved(ctx, uuid, sc)
	if err != nil {
		return "", fmt.Errorf("start moved session: %w", err)
	}
	return string(mode), nil
}
