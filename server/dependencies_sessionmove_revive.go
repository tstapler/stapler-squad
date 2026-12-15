package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/movetranscript"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// Check ids reported for a held copy that cannot be revived.
const checkStaleWorktreeClean = "stale_worktree_clean"

// moveRevivalHost is the host's view of the archived copy a return move revives.
type moveRevivalHost interface {
	Holds(uuid movespec.SessionUUID) (title string, archived, found bool)
	Dir(uuid movespec.SessionUUID) (string, bool)
	ConversationID(uuid movespec.SessionUUID) string
	TargetPaths(req sessionmove.FetchRequest) (repoDir, worktree string, err error)
	NoteRevived(uuid movespec.SessionUUID, mode movespec.TranscriptMode)
}

// moveRevivalGit is the slice of *movegit.Git revival uses.
type moveRevivalGit interface {
	InspectHeldWorktree(ctx context.Context, worktree, branch string) (backend.CommitSHA, error)
	ReviveWorktree(ctx context.Context, in movegit.ReviveInput, oldTip backend.CommitSHA) error
	RestoreWorktree(ctx context.Context, worktree, branch string, oldTip backend.CommitSHA) error
}

var _ moveRevivalGit = (*movegit.Git)(nil)

// moveRevivalTranscripts replaces and restores the held copy's Claude transcript.
type moveRevivalTranscripts interface {
	Replace(worktree string, in sessionmove.ImportedSession) (movetranscript.PlaceResult, error)
	Restore(worktree, conversationID string, created bool) error
	Finalize(worktree, conversationID string) error
}

// reviveMarker is the durable record of what a revival replaced, written before anything is
// touched so a crash or an abort can always put the old copy back.
type reviveMarker struct {
	UUID           movespec.SessionUUID `json:"uuid"`
	Worktree       string               `json:"worktree"`
	Branch         string               `json:"branch"`
	OldTip         backend.CommitSHA    `json:"old_tip"`
	ConversationID string               `json:"conversation_id,omitempty"`
	// Transcript is "replaced" (old kept as .orig), "created" (none existed) or "" (untouched).
	Transcript string `json:"transcript,omitempty"`
}

const (
	transcriptReplaced = "replaced"
	transcriptCreated  = "created"
)

// liveMoveRevival is sessionmove.TombstonePort. It fast-forwards the held worktree in place (git
// keeps the old tip, so a restore is exact and the worktree's untracked and ignored files are
// never touched) and swaps the transcript with the .orig pattern; both come back on Rollback.
type liveMoveRevival struct {
	Host        moveRevivalHost
	Git         moveRevivalGit
	Transcripts moveRevivalTranscripts
	// StateDir holds one marker file per pending revival.
	StateDir string

	mu sync.Mutex // serializes marker writes with rollback and finalize
}

var _ sessionmove.TombstonePort = (*liveMoveRevival)(nil)

func (r *liveMoveRevival) HoldsTombstone(_ context.Context, uuid movespec.SessionUUID) bool {
	_, archived, found := r.Host.Holds(uuid)
	return found && archived
}

func (r *liveMoveRevival) PreflightRevival(ctx context.Context, req sessionmove.PrepareRequest) []sessionmove.Check {
	c := sessionmove.Check{ID: checkStaleWorktreeClean, Status: sessionmove.CheckPass, Blocking: true}
	dir, ok := r.Host.Dir(req.SessionUUID)
	if !ok {
		c.Status, c.FixHint = sessionmove.CheckFail, "the archived copy has no worktree directory on this host"
		return []sessionmove.Check{c}
	}
	if _, err := r.Git.InspectHeldWorktree(ctx, dir, req.Branch); err != nil {
		c.Status = sessionmove.CheckFail
		switch {
		case errors.Is(err, movegit.ErrWorktreeNotClean):
			c.FixHint = "the archived copy's worktree has uncommitted changes; commit or discard them in " + dir + ", then move again"
		case errors.Is(err, movegit.ErrWorktreeOnOtherBranch):
			c.FixHint = "the archived copy's worktree is not on branch " + req.Branch + "; check it out in " + dir + " or delete the copy, then move again"
		default:
			c.FixHint = "the archived copy's worktree could not be inspected: " + err.Error()
		}
	}
	return []sessionmove.Check{c}
}

func (r *liveMoveRevival) Revive(ctx context.Context, fetch sessionmove.FetchRequest, in sessionmove.ImportedSession) (movespec.TranscriptMode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	uuid := fetch.SessionUUID
	dir, ok := r.Host.Dir(uuid)
	if !ok {
		return "", errors.New("the archived copy has no worktree directory")
	}
	repoDir, _, err := r.Host.TargetPaths(fetch)
	if err != nil {
		return "", err
	}
	carries := in.TranscriptPath != "" && in.Projection.ProgramKind.CarriesClaudeTranscript()
	if carries && r.Host.ConversationID(uuid) != in.Projection.ClaudeConversationID {
		return "", fmt.Errorf("the conversation changed on the other host (%s here, %s there); delete the archived copy and move again",
			r.Host.ConversationID(uuid), in.Projection.ClaudeConversationID)
	}
	oldTip, err := r.Git.InspectHeldWorktree(ctx, dir, fetch.Branch)
	if err != nil {
		return "", err
	}
	m := reviveMarker{UUID: uuid, Worktree: dir, Branch: fetch.Branch, OldTip: oldTip}
	if carries {
		m.ConversationID = in.Projection.ClaudeConversationID
	}
	if err := r.writeMarker(m); err != nil {
		return "", err
	}
	mode, err := r.replace(ctx, m, repoDir, fetch, in, carries)
	if err != nil {
		if rerr := r.rollbackLocked(ctx, uuid); rerr != nil {
			return "", errors.Join(err, fmt.Errorf("restore archived copy: %w", rerr))
		}
		return "", err
	}
	return mode, nil
}

// replace swaps the transcript, then the worktree; the marker is rewritten after the transcript
// so a rollback knows whether to restore an .orig or remove a created file.
func (r *liveMoveRevival) replace(ctx context.Context, m reviveMarker, repoDir string, fetch sessionmove.FetchRequest, in sessionmove.ImportedSession, carries bool) (movespec.TranscriptMode, error) {
	mode := movespec.TranscriptSummaryFallback
	if carries {
		res, err := r.Transcripts.Replace(m.Worktree, in)
		if err != nil {
			return "", fmt.Errorf("replace transcript: %w", err)
		}
		m.Transcript = transcriptCreated
		if res.OrigPath != "" {
			m.Transcript = transcriptReplaced
		}
		if err := r.writeMarker(m); err != nil {
			return "", err
		}
		mode = movespec.TranscriptResumed
	}
	err := r.Git.ReviveWorktree(ctx, movegit.ReviveInput{
		RepoDir: repoDir, WorktreePath: m.Worktree, Branch: fetch.Branch, MoveID: fetch.MoveID, Tip: backend.CommitSHA(fetch.Tip),
	}, m.OldTip)
	if err != nil {
		return "", fmt.Errorf("fast-forward archived worktree: %w", err)
	}
	r.Host.NoteRevived(m.UUID, mode)
	return mode, nil
}

func (r *liveMoveRevival) Rollback(ctx context.Context, uuid movespec.SessionUUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, found, err := r.readMarker(uuid); err != nil || !found {
		return false, err
	}
	return true, r.rollbackLocked(ctx, uuid)
}

func (r *liveMoveRevival) rollbackLocked(ctx context.Context, uuid movespec.SessionUUID) error {
	m, found, err := r.readMarker(uuid)
	if err != nil || !found {
		return err
	}
	if err := r.Git.RestoreWorktree(ctx, m.Worktree, m.Branch, m.OldTip); err != nil {
		return err
	}
	if m.Transcript != "" {
		if err := r.Transcripts.Restore(m.Worktree, m.ConversationID, m.Transcript == transcriptCreated); err != nil {
			return err
		}
	}
	return r.removeMarker(uuid)
}

func (r *liveMoveRevival) Finalize(_ context.Context, uuid movespec.SessionUUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, found, err := r.readMarker(uuid)
	if err != nil || !found {
		return err
	}
	if m.Transcript == transcriptReplaced {
		if err := r.Transcripts.Finalize(m.Worktree, m.ConversationID); err != nil {
			return err
		}
	}
	return r.removeMarker(uuid)
}

func (r *liveMoveRevival) markerPath(uuid movespec.SessionUUID) string {
	return filepath.Join(r.StateDir, filepath.Base(string(uuid))+".json")
}

func (r *liveMoveRevival) writeMarker(m reviveMarker) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.StateDir, 0o700); err != nil {
		return fmt.Errorf("create revival state dir: %w", err)
	}
	tmp := r.markerPath(m.UUID) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write revival marker: %w", err)
	}
	if err := os.Rename(tmp, r.markerPath(m.UUID)); err != nil {
		return fmt.Errorf("commit revival marker: %w", err)
	}
	return nil
}

func (r *liveMoveRevival) readMarker(uuid movespec.SessionUUID) (reviveMarker, bool, error) {
	raw, err := os.ReadFile(r.markerPath(uuid))
	if errors.Is(err, os.ErrNotExist) {
		return reviveMarker{}, false, nil
	}
	if err != nil {
		return reviveMarker{}, false, fmt.Errorf("read revival marker: %w", err)
	}
	var m reviveMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return reviveMarker{}, false, fmt.Errorf("decode revival marker: %w", err)
	}
	return m, true, nil
}

func (r *liveMoveRevival) removeMarker(uuid movespec.SessionUUID) error {
	if err := os.Remove(r.markerPath(uuid)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove revival marker: %w", err)
	}
	return nil
}
