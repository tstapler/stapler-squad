package server

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// errMoveSessionNotLive is returned when the registry has no live instance for the UUID.
var errMoveSessionNotLive = errors.New("sessionmove: session is not live on this host")

// moveLiveInstance is the slice of *instance.Instance the source side of a move uses.
type moveLiveInstance interface {
	Snapshot() *domain.InstanceSnapshot
	ArchiveWithStop(t time.Time) error
	SetArchivedAt(t *time.Time)
	GetClaudeSession() *domain.ClaudeSessionData
}

// moveQuiescer owns the parts that touch the pane and git: interrupt, commit, tip, and a
// backend-neutral liveness probe. It is separate so the archive/unarchive logic is testable
// without a terminal.
type moveQuiescer interface {
	Quiesce(ctx context.Context, uuid movespec.SessionUUID, interrupt bool) (sessionmove.QuiesceResult, error)
	Resume(ctx context.Context, uuid movespec.SessionUUID) error
	PaneAlive(ctx context.Context, uuid movespec.SessionUUID) (bool, error)
	// Busy reports in-flight work and any pending approval ids.
	Busy(uuid movespec.SessionUUID) (busy bool, approvals []string)
}

// liveMoveSource is the source half of sessionmove.SessionPort over live instances.
// Revive restarts a session after its archive mark is cleared; the caller supplies the
// hot-restore path so this file never calls Start itself.
type liveMoveSource struct {
	Lookup func(uuid string) (moveLiveInstance, bool)
	Q      moveQuiescer
	Revive func(ctx context.Context, uuid movespec.SessionUUID) error
}

func (s liveMoveSource) inst(uuid movespec.SessionUUID) (moveLiveInstance, error) {
	in, ok := s.Lookup(string(uuid))
	if !ok || in == nil {
		return nil, errMoveSessionNotLive
	}
	return in, nil
}

func (s liveMoveSource) Snapshot(_ context.Context, uuid movespec.SessionUUID) (sessionmove.SessionInfo, error) {
	in, err := s.inst(uuid)
	if err != nil {
		return sessionmove.SessionInfo{}, err
	}
	snap := in.Snapshot()
	busy, approvals := s.Q.Busy(uuid)
	return sessionmove.SessionInfo{
		Projection:       projectionOf(in, snap),
		Archived:         snap.ArchivedAt != nil,
		Busy:             busy,
		PendingApprovals: approvals,
		RepoOwner:        snap.GitHub.GitHubOwner,
		RepoName:         snap.GitHub.GitHubRepo,
	}, nil
}

func (s liveMoveSource) Quiesce(ctx context.Context, uuid movespec.SessionUUID, interrupt bool) (sessionmove.QuiesceResult, error) {
	if _, err := s.inst(uuid); err != nil {
		return sessionmove.QuiesceResult{}, err
	}
	return s.Q.Quiesce(ctx, uuid, interrupt)
}

func (s liveMoveSource) ResumeAfterAbort(ctx context.Context, uuid movespec.SessionUUID) error {
	if _, err := s.inst(uuid); err != nil {
		return err
	}
	return s.Q.Resume(ctx, uuid)
}

func (s liveMoveSource) PaneAlive(ctx context.Context, uuid movespec.SessionUUID) (bool, error) {
	if _, err := s.inst(uuid); err != nil {
		return false, err
	}
	return s.Q.PaneAlive(ctx, uuid)
}

// FenceLocal archives and stops in one actor command so the session never sits archived but running.
func (s liveMoveSource) FenceLocal(_ context.Context, uuid movespec.SessionUUID, at time.Time) error {
	in, err := s.inst(uuid)
	if err != nil {
		return err
	}
	return in.ArchiveWithStop(at)
}

// UnfenceLocal clears the archive mark when the durable commit did not happen. It does not
// restart: the move was never committed, so the abort path's ResumeAfterAbort owns that.
func (s liveMoveSource) UnfenceLocal(_ context.Context, uuid movespec.SessionUUID) error {
	in, err := s.inst(uuid)
	if err != nil {
		return err
	}
	in.SetArchivedAt(nil)
	return nil
}

// RestoreOwned makes the session live again after a rollback or forced takeover. The archive
// mark is cleared before the revive so the revive path never sees an archived session.
func (s liveMoveSource) RestoreOwned(ctx context.Context, uuid movespec.SessionUUID) error {
	in, err := s.inst(uuid)
	if err != nil {
		return err
	}
	in.SetArchivedAt(nil)
	return s.Revive(ctx, uuid)
}

// projectionOf maps a snapshot to the data-only bundle projection; host-local fields are omitted.
func projectionOf(in moveLiveInstance, snap *domain.InstanceSnapshot) movespec.InstanceProjection {
	p := movespec.InstanceProjection{
		SessionUUID: movespec.SessionUUID(snap.UUID),
		Title:       snap.Title, Branch: snap.Branch, Category: snap.Category, Note: snap.Note,
		Prompt: snap.Prompt, Tags: append([]string(nil), snap.Tags...),
		SessionType: string(snap.SessionType), ProgramKind: programKindOf(snap.Program),
		GitHubOwner: snap.GitHub.GitHubOwner, GitHubRepo: snap.GitHub.GitHubRepo, GitHubHost: snap.GitHub.GitHubHost,
		IsExpanded: snap.IsExpanded, CreatedAt: snap.CreatedAt,
	}
	if conv := in.GetClaudeSession(); conv != nil {
		p.ClaudeConversationID = conv.ConversationUUID
	}
	if snap.GitHub.GitHubPRURL != "" {
		p.PullRequestURLs = []string{snap.GitHub.GitHubPRURL}
	}
	return p
}

// programKindOf classifies by the executable's base name; anything unknown is unsupported so
// the move is refused instead of guessed.
func programKindOf(program string) movespec.ProgramKind {
	fields := strings.Fields(program)
	if len(fields) == 0 {
		return movespec.ProgramUnsupported
	}
	switch filepath.Base(fields[0]) {
	case "claude":
		return movespec.ProgramClaude
	case "pi":
		return movespec.ProgramPi
	case "gemini":
		return movespec.ProgramGemini
	case "opencode":
		return movespec.ProgramOpencode
	case "agy":
		return movespec.ProgramAgy
	}
	return movespec.ProgramUnsupported
}
