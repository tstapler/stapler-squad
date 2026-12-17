package services

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudehistory"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveImportedState lists the ownership rows that mark an archived, unstarted import.
type moveImportedState interface {
	ListOwnershipByState(ctx context.Context, state movespec.OwnershipState) ([]movespec.SessionUUID, error)
}

var errMoveSessionMissing = errors.New("session not found")

// MoveHost adapts the live SessionService to the session-move adapters in package server: it
// finds and admits instances, stops and restarts panes, and lists what runs on this host. The
// process-touching methods are covered by a live run, not by unit tests.
type MoveHost struct {
	svc *SessionService
	// Imports lists import-pending sessions (the movestore ownership rows).
	Imports moveImportedState
	// WorktreeRoot is the directory new worktrees for moved sessions are created under.
	WorktreeRoot string
	// RepoRoot returns the repository root for the request's repository, when this host has it.
	RepoRoot func(req sessionmove.PrepareRequest) (string, bool)
	// Instances lists the tracked instances; defaults to the service's poller set.
	Instances func() []*instance.Instance

	modes sync.Map // SessionUUID -> movespec.TranscriptMode chosen at import
}

// NewMoveHost returns the host adapter for svc.
func (h *MoveHost) instances() []*instance.Instance {
	if h.Instances != nil {
		return h.Instances()
	}
	return h.svc.allInstances()
}

func (s *SessionService) NewMoveHost(imports moveImportedState, worktreeRoot string) *MoveHost {
	h := &MoveHost{svc: s, Imports: imports, WorktreeRoot: worktreeRoot}
	h.RepoRoot = h.repoRootFromSessions
	return h
}

// Find returns the live instance with this UUID.
func (h *MoveHost) Find(uuid string) (*instance.Instance, bool) {
	for _, inst := range h.instances() {
		if inst.Snapshot().UUID == uuid {
			return inst, true
		}
	}
	return nil, false
}

// Exists reports whether a session with this UUID is tracked here.
func (h *MoveHost) Exists(uuid movespec.SessionUUID) bool {
	_, ok := h.Find(string(uuid))
	return ok
}

// repoRootFromSessions treats a repository as known when a session here already works in it, and
// returns that session's clone. Sessions of one repository sit in many places (the main clone, linked
// worktrees, scratch clones, deleted directories), so candidates resolve to their main repository
// root and the choice is deterministic: a usable clone (opens, not shallow) beats an unusable one,
// then the clone most sessions share, then the lowest path. An empty owner or name never matches: it
// would otherwise equal every session without a GitHub identity.
func (h *MoveHost) repoRootFromSessions(req sessionmove.PrepareRequest) (string, bool) {
	if req.RepoOwner == "" || req.RepoName == "" {
		return "", false
	}
	byPath := map[string]int{}
	for _, inst := range h.instances() {
		snap := inst.Snapshot()
		if snap.GitHub.GitHubOwner == req.RepoOwner && snap.GitHub.GitHubRepo == req.RepoName && snap.Path != "" {
			byPath[snap.Path]++
		}
	}
	sessions := map[string]int{} // resolving a path spawns git, so resolve each distinct path once
	for path, n := range byPath {
		sessions[mainRepoRootOrSelf(path)] += n
	}
	type clone struct {
		root     string
		usable   bool
		sessions int
	}
	better := func(a, b clone) bool { // a ranks above b
		if a.usable != b.usable {
			return a.usable
		}
		if a.sessions != b.sessions {
			return a.sessions > b.sessions
		}
		return a.root < b.root
	}
	var best clone
	for root, n := range sessions {
		c := clone{root: root, usable: git.MoveCloneUsable(root), sessions: n}
		if best.root == "" || better(c, best) {
			best = c
		}
	}
	return best.root, best.root != ""
}

func mainRepoRootOrSelf(path string) string {
	if root, err := git.MainRepoRoot(path); err == nil && root != "" {
		return root
	}
	return path
}

// RepoKnown reports whether the request's repository is available on this host.
func (h *MoveHost) RepoKnown(req sessionmove.PrepareRequest) bool {
	_, ok := h.RepoRoot(req)
	return ok
}

// Holds reports the title and archive state of the session tracked here with this UUID.
func (h *MoveHost) Holds(uuid movespec.SessionUUID) (title string, archived, found bool) {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return "", false, false
	}
	snap := inst.Snapshot()
	return snap.Title, snap.ArchivedAt != nil, true
}

// ConversationID returns the Claude conversation the session resumes, or "" when it has none.
func (h *MoveHost) ConversationID(uuid movespec.SessionUUID) string {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return ""
	}
	if conv := inst.GetClaudeSession(); conv != nil {
		return conv.ConversationUUID
	}
	return ""
}

// NoteRevived records how a revived tombstone will start. The record, title and settings are kept
// and it stays archived and stopped until the activation grant starts it.
func (h *MoveHost) NoteRevived(uuid movespec.SessionUUID, mode movespec.TranscriptMode) {
	h.modes.Store(uuid, mode)
}

// ForgetRevived drops the mode NoteRevived recorded, so a rolled-back revival leaves none behind.
func (h *MoveHost) ForgetRevived(uuid movespec.SessionUUID) {
	h.modes.Delete(uuid)
}

// ProgramInstalled reports whether the agent binary for kind is on PATH.
func (h *MoveHost) ProgramInstalled(kind movespec.ProgramKind) bool {
	_, err := exec.LookPath(string(kind))
	return err == nil
}

// Create registers the imported session archived and stopped so no automation starts it.
func (h *MoveHost) Create(_ context.Context, in sessionmove.ImportedSession) error {
	p := in.Projection
	opts := instance.InstanceOptions{
		UUID:  string(p.SessionUUID),
		Title: p.Title, Path: in.WorktreePath, Branch: p.Branch, Program: string(p.ProgramKind),
		Category: p.Category, Note: p.Note, Tags: p.Tags, Prompt: p.Prompt,
		SessionType: domain.SessionTypeExistingWorktree, ExistingWorktree: in.WorktreePath,
		GitHubOwner: p.GitHubOwner, GitHubRepo: p.GitHubRepo, GitHubHost: p.GitHubHost,
	}
	mode := movespec.TranscriptSummaryFallback
	if in.TranscriptPath != "" && p.ProgramKind.CarriesClaudeTranscript() {
		opts.ResumeId = p.ClaudeConversationID
		mode = movespec.TranscriptResumed
	}
	inst, err := instance.NewInstance(opts)
	if err != nil {
		return fmt.Errorf("build imported instance: %w", err)
	}
	if err := inst.ArchiveWithStop(time.Now()); err != nil {
		return fmt.Errorf("archive imported instance: %w", err)
	}
	if err := h.svc.storage.AddInstance(inst); err != nil {
		return fmt.Errorf("persist imported session: %w", err)
	}
	h.svc.wireCallbacks(inst)
	h.svc.indexSessionForDelivery(inst)
	if h.svc.ReviewQueuePoller != nil {
		h.svc.ReviewQueuePoller.AddInstance(inst)
	}
	h.modes.Store(p.SessionUUID, mode)
	return nil
}

// Delete removes an imported session; it is idempotent.
func (h *MoveHost) Delete(_ context.Context, uuid movespec.SessionUUID) error {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return nil
	}
	title := inst.Snapshot().Title
	if h.svc.ReviewQueuePoller != nil {
		h.svc.ReviewQueuePoller.RemoveInstance(title)
	}
	h.modes.Delete(uuid)
	return h.svc.storage.DeleteInstance(title)
}

// StartMoved clears the archive mark and starts the session with a move context, so a
// conversation that cannot resume falls back to the handoff summary visibly.
func (h *MoveHost) StartMoved(_ context.Context, uuid movespec.SessionUUID, sc sessionmove.StartContext) (movespec.TranscriptMode, error) {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return "", errors.New("imported session not found")
	}
	mode := movespec.TranscriptSummaryFallback
	if v, found := h.modes.Load(uuid); found {
		mode = v.(movespec.TranscriptMode)
	}
	inst.SetMoveStartContext(&instance.MoveStartContext{
		MoveID: string(sc.MoveID),
		OnFallback: func(reason movespec.FallbackReason) {
			log.Warn("moved session fell back from resume", "move", sc.MoveID, "reason", reason)
			h.modes.Store(uuid, movespec.TranscriptSummaryFallback)
		},
	})
	inst.RecoverFromStopped()
	if err := h.unarchiveDurably(inst); err != nil {
		return "", err
	}
	//nolint:noarchivedrevival the activation grant was verified before StartMoved and the archive mark was cleared above
	if err := inst.Start(true); err != nil {
		return "", fmt.Errorf("start moved session: %w", err)
	}
	if err := h.svc.storage.SaveInstances([]*instance.Instance{inst}); err != nil {
		log.Warn("moved session: persist after start", "move", sc.MoveID, "err", err)
	}
	if v, found := h.modes.Load(uuid); found {
		mode = v.(movespec.TranscriptMode)
	}
	return mode, nil
}

// unarchiveDurably clears the archive mark in memory and in the row before the pane exists.
// The archived reaper reads rows, so a pane started over an archived row dies on its next tick.
// AddInstance rather than SaveInstances: the import is not started yet and saves skip those.
func (h *MoveHost) unarchiveDurably(inst *instance.Instance) error {
	inst.SetArchivedAt(nil)
	if err := h.svc.storage.AddInstance(inst); err != nil {
		return fmt.Errorf("persist unarchived moved session: %w", err)
	}
	return nil
}

// Interrupt sends Ctrl-C to the agent, best effort.
func (h *MoveHost) Interrupt(_ context.Context, uuid movespec.SessionUUID) error {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return errMoveSessionMissing
	}
	return inst.SendKeys("\x03")
}

// Stop ends the agent process and keeps the worktree.
func (h *MoveHost) Stop(_ context.Context, uuid movespec.SessionUUID) error {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return errMoveSessionMissing
	}
	return inst.KillSessionKeepWorktree()
}

// Restart brings a stopped session back after an aborted move.
func (h *MoveHost) Restart(_ context.Context, uuid movespec.SessionUUID) error {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return errMoveSessionMissing
	}
	inst.RecoverFromStopped()
	//nolint:noarchivedrevival only called from a move abort or rollback, which clear the archive mark first
	return inst.Start(false)
}

// Alive reports, backend-neutrally, whether the agent process runs.
func (h *MoveHost) Alive(_ context.Context, uuid movespec.SessionUUID) (bool, error) {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return false, nil
	}
	return inst.Terminal().IsBackendProcessAlive(), nil
}

// Busy reports a turn in progress and the pending approval ids for the session.
func (h *MoveHost) Busy(uuid movespec.SessionUUID) (bool, []string) {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return false, nil
	}
	var ids []string
	if store := h.svc.GetApprovalStore(); store != nil {
		for _, a := range store.GetBySession(inst.Snapshot().Title) {
			ids = append(ids, a.ID)
		}
	}
	busy := false
	if sm := inst.GetStatusManager(); sm != nil {
		busy = sm.GetStatus(inst).ClaudeStatus == detection.StatusProcessing
	}
	return busy, ids
}

// moveLookup is the slice of the move store MoveDir reads.
type moveLookup interface {
	GetMove(ctx context.Context, id movespec.MoveID) (movespec.MoveRecord, error)
}

// MoveDir returns the directory a move's ref was published from; cleanup may run after a restart.
func (h *MoveHost) MoveDir(ctx context.Context, moves moveLookup, id movespec.MoveID) (string, bool) {
	rec, err := moves.GetMove(ctx, id)
	if err != nil {
		return "", false
	}
	return h.Dir(rec.SessionUUID)
}

// TargetPaths returns the target's clone and the worktree path a fetch creates, derived from the
// session UUID so a retried import lands in the same place.
func (h *MoveHost) TargetPaths(req sessionmove.FetchRequest) (repoDir, worktree string, err error) {
	repoDir, ok := h.heldCopyRepo(req.SessionUUID)
	if !ok {
		repoDir, ok = h.RepoRoot(sessionmove.PrepareRequest{RepoOwner: req.RepoOwner, RepoName: req.RepoName})
	}
	if !ok {
		return "", "", fmt.Errorf("repository %s/%s is not available on this host", req.RepoOwner, req.RepoName)
	}
	return repoDir, h.FetchedWorktree(req.SessionUUID), nil
}

// FetchedWorktree is the worktree path a fetch for the session lands in, derived from the UUID so
// a retried import lands in the same place and an abort can find what it left.
func (h *MoveHost) FetchedWorktree(uuid movespec.SessionUUID) string {
	short := string(uuid)
	if len(short) > 8 {
		short = short[:8]
	}
	return filepath.Join(h.WorktreeRoot, "move-"+short)
}

// heldCopyRepo returns the repository that owns the worktree of the archived copy of uuid, when this
// host holds one. A revival must land in that repository (it holds the copy's branch), not in some
// other clone of the same GitHub repository.
func (h *MoveHost) heldCopyRepo(uuid movespec.SessionUUID) (string, bool) {
	dir, ok := h.Dir(uuid)
	if !ok {
		return "", false
	}
	root, err := git.MainRepoRoot(dir)
	if err != nil || root == "" {
		return "", false
	}
	return root, true
}

// TranscriptPath returns the session's Claude conversation file, or "" when it has none.
func (h *MoveHost) TranscriptPath(ctx context.Context, uuid movespec.SessionUUID) string {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return ""
	}
	conv := inst.GetClaudeSession()
	if conv == nil || conv.ConversationUUID == "" {
		return ""
	}
	path, err := claudehistory.FindConversationFilePath(ctx, conv.ConversationUUID)
	if err != nil {
		return ""
	}
	return path
}

// Dir returns the session's active directory.
func (h *MoveHost) Dir(uuid movespec.SessionUUID) (string, bool) {
	inst, ok := h.Find(string(uuid))
	if !ok {
		return "", false
	}
	return inst.ActiveDir(), true
}

// Live lists the unarchived sessions.
func (h *MoveHost) Live(context.Context) ([]movespec.SessionUUID, error) {
	var out []movespec.SessionUUID
	for _, inst := range h.instances() {
		if snap := inst.Snapshot(); snap.ArchivedAt == nil {
			out = append(out, movespec.SessionUUID(snap.UUID))
		}
	}
	return out, nil
}

// ImportPending lists archived sessions whose ownership row is import_pending.
func (h *MoveHost) ImportPending(ctx context.Context) ([]movespec.SessionUUID, error) {
	rows, err := h.Imports.ListOwnershipByState(ctx, movespec.OwnershipImportPending)
	if err != nil {
		return nil, fmt.Errorf("list import-pending ownership: %w", err)
	}
	var out []movespec.SessionUUID
	for _, uuid := range rows {
		if inst, ok := h.Find(string(uuid)); ok && inst.Snapshot().ArchivedAt != nil {
			out = append(out, uuid)
		}
	}
	return out, nil
}
