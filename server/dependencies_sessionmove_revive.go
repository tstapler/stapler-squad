package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	// ForgetRevived drops the mode NoteRevived recorded, once the revival is rolled back.
	ForgetRevived(uuid movespec.SessionUUID)
}

// moveRevivalGit is the slice of *movegit.Git revival uses.
type moveRevivalGit interface {
	InspectHeldWorktree(ctx context.Context, worktree, branch string) (backend.CommitSHA, error)
	ReviveWorktree(ctx context.Context, in movegit.ReviveInput, oldTip backend.CommitSHA) error
	RestoreWorktree(ctx context.Context, worktree, branch string, oldTip backend.CommitSHA) error
	RollbackWorktree(ctx context.Context, worktree, branch string, oldTip, newTip backend.CommitSHA) error
}

var _ moveRevivalGit = (*movegit.Git)(nil)

// moveRevivalTranscripts replaces and restores the held copy's Claude transcript.
type moveRevivalTranscripts interface {
	// State reports whether the worktree has a transcript for the conversation and a kept-aside .orig.
	State(worktree, conversationID string) (transcript, orig bool, err error)
	Replace(worktree string, in sessionmove.ImportedSession) (movetranscript.PlaceResult, error)
	Restore(worktree, conversationID string, created bool) error
	Finalize(worktree, conversationID string) error
}

// reviveMarker is the durable record of what a revival replaced, written before anything is
// touched so a crash or an abort can always put the old copy back.
type reviveMarker struct {
	UUID     movespec.SessionUUID `json:"uuid"`
	MoveID   movespec.MoveID      `json:"move_id"`
	Worktree string               `json:"worktree"`
	Branch   string               `json:"branch"`
	OldTip   backend.CommitSHA    `json:"old_tip"`
	NewTip   backend.CommitSHA    `json:"new_tip"`
	// ConversationID is set when the revival swaps the transcript. Transcript says how: "replace"
	// (an old transcript exists and is kept as .orig) or "create" (none existed). It is decided
	// before the swap so a crash in the middle still knows how to undo it.
	ConversationID string `json:"conversation_id,omitempty"`
	Transcript     string `json:"transcript,omitempty"`
}

const (
	transcriptReplace = "replace"
	transcriptCreate  = "create"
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
	// A leftover from this move's own earlier attempt is undone first, so the old tip recorded
	// below is the held copy's own and never a half-revived state. Another move's marker is not
	// ours to undo: the service settled it already, so what is left is still in flight.
	if m, found, err := r.readMarker(uuid); err != nil {
		return "", err
	} else if found && m.MoveID != fetch.MoveID {
		return "", fmt.Errorf("a revival of this session by move %s is still pending", m.MoveID)
	} else if found {
		if err := r.rollbackLocked(ctx, uuid, ""); err != nil {
			return "", fmt.Errorf("an earlier revival of this session could not be undone: %w", err)
		}
	}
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
	m := reviveMarker{UUID: uuid, MoveID: fetch.MoveID, Worktree: dir, Branch: fetch.Branch, OldTip: oldTip, NewTip: backend.CommitSHA(fetch.Tip)}
	if carries {
		hadOld, hadOrig, err := r.Transcripts.State(dir, in.Projection.ClaudeConversationID)
		if err != nil {
			return "", fmt.Errorf("look for the old transcript: %w", err)
		}
		if hadOrig {
			// Restoring over it would put a stale copy in place of the current transcript.
			return "", errors.New("an old transcript copy (.orig) from an earlier move is still beside the transcript; delete it and move again")
		}
		m.ConversationID, m.Transcript = in.Projection.ClaudeConversationID, transcriptCreate
		if hadOld {
			m.Transcript = transcriptReplace
		}
	}
	if err := r.writeMarker(m); err != nil {
		return "", err
	}
	mode, err := r.replace(ctx, m, repoDir, fetch, in, carries)
	if err != nil {
		// A cancelled request must not leave the compensating restore cancelled too.
		if rerr := r.rollbackLocked(context.WithoutCancel(ctx), uuid, ""); rerr != nil {
			return "", errors.Join(err, fmt.Errorf("restore archived copy: %w", rerr))
		}
		return "", err
	}
	return mode, nil
}

// replace swaps the transcript, then the worktree.
func (r *liveMoveRevival) replace(ctx context.Context, m reviveMarker, repoDir string, fetch sessionmove.FetchRequest, in sessionmove.ImportedSession, carries bool) (movespec.TranscriptMode, error) {
	mode := movespec.TranscriptSummaryFallback
	if carries {
		if _, err := r.Transcripts.Replace(m.Worktree, in); err != nil {
			return "", fmt.Errorf("replace transcript: %w", err)
		}
		mode = movespec.TranscriptResumed
	}
	err := r.Git.ReviveWorktree(ctx, movegit.ReviveInput{
		RepoDir: repoDir, WorktreePath: m.Worktree, Branch: fetch.Branch, MoveID: fetch.MoveID, Tip: backend.CommitSHA(fetch.Tip), PackPath: fetch.PackPath,
	}, m.OldTip)
	if err != nil {
		return "", fmt.Errorf("fast-forward archived worktree: %w", err)
	}
	r.Host.NoteRevived(m.UUID, mode)
	return mode, nil
}

func (r *liveMoveRevival) Rollback(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, found, err := r.readMarker(uuid)
	if err != nil || !found || (moveID != "" && m.MoveID != moveID) {
		return false, err
	}
	return true, r.rollbackLocked(ctx, uuid, moveID)
}

// rollbackLocked undoes the pending revival of uuid, if any (and, with a moveID, if it is that move's).
func (r *liveMoveRevival) rollbackLocked(ctx context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) error {
	m, found, err := r.readMarker(uuid)
	if err != nil || !found || (moveID != "" && m.MoveID != moveID) {
		return err
	}
	if err := r.Git.RollbackWorktree(ctx, m.Worktree, m.Branch, m.OldTip, m.NewTip); err != nil {
		return err
	}
	if m.Transcript != "" {
		if err := r.Transcripts.Restore(m.Worktree, m.ConversationID, m.Transcript == transcriptCreate); err != nil {
			return err
		}
	}
	r.Host.ForgetRevived(uuid)
	return r.removeMarker(uuid)
}

// Finalize drops what the revival kept aside. The marker goes even when the .orig cannot be
// removed: a leftover marker could later roll back a worktree that has moved on, while a leftover
// .orig only makes the next revival of this session refuse until it is deleted.
func (r *liveMoveRevival) Finalize(_ context.Context, uuid movespec.SessionUUID, moveID movespec.MoveID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, found, err := r.readMarker(uuid)
	if err != nil || !found || (moveID != "" && m.MoveID != moveID) {
		return err
	}
	var origErr error
	if m.Transcript == transcriptReplace {
		origErr = r.Transcripts.Finalize(m.Worktree, m.ConversationID)
	}
	return errors.Join(origErr, r.removeMarker(uuid))
}

func (r *liveMoveRevival) Pending(context.Context) ([]sessionmove.PendingRevival, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entries, err := os.ReadDir(r.StateDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list pending revivals: %w", err)
	}
	var (
		out  []sessionmove.PendingRevival
		errs []error
	)
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		uuid := movespec.SessionUUID(strings.TrimSuffix(e.Name(), ".json"))
		m, found, err := r.readMarker(uuid)
		if err != nil {
			errs = append(errs, fmt.Errorf("skipped %s: %w", e.Name(), err))
			continue
		}
		if found {
			out = append(out, sessionmove.PendingRevival{SessionUUID: m.UUID, MoveID: m.MoveID})
		}
	}
	return out, errors.Join(errs...)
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
	path := r.markerPath(m.UUID)
	if err := writeFileSync(path+".tmp", raw); err != nil {
		return fmt.Errorf("write revival marker: %w", err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return fmt.Errorf("commit revival marker: %w", err)
	}
	return syncDir(r.StateDir)
}

// syncDir fsyncs a directory so a rename inside it survives a crash.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // a directory cannot be opened for sync there
	}
	d, err := os.Open(dir) // #nosec G304 -- the revival state dir
	if err != nil {
		return fmt.Errorf("open revival state dir: %w", err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync revival state dir: %w", err)
	}
	return nil
}

// writeFileSync writes and fsyncs, so a rename that follows publishes durable content.
func writeFileSync(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- path is under the state dir
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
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
		return reviveMarker{}, false, fmt.Errorf("decode revival marker %s: %w", r.markerPath(uuid), err)
	}
	if m.UUID != uuid {
		return reviveMarker{}, false, fmt.Errorf("revival marker %s names session %q", r.markerPath(uuid), m.UUID)
	}
	return m, true, nil
}

func (r *liveMoveRevival) removeMarker(uuid movespec.SessionUUID) error {
	if err := os.Remove(r.markerPath(uuid)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove revival marker: %w", err)
	}
	// Best effort: the marker is gone, and a failed sync must not stop callers restoring ownership.
	// A marker that reappears after a crash is settled again by its move's phase.
	_ = syncDir(r.StateDir)
	return nil
}
