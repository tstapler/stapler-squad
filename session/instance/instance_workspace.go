package instance

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/vcs"
	"github.com/tstapler/stapler-squad/session/workspacequery"
)

// WorkspaceSwitchType defines the type of workspace switch operation
type WorkspaceSwitchType int

const (
	// SwitchTypeDirectory is a simple directory change (no VCS, no restart)
	SwitchTypeDirectory WorkspaceSwitchType = iota
	// SwitchTypeRevision switches to a different revision/branch
	SwitchTypeRevision
	// SwitchTypeWorktree switches to or creates a different worktree
	SwitchTypeWorktree
)

func (t WorkspaceSwitchType) String() string {
	switch t {
	case SwitchTypeDirectory:
		return "directory"
	case SwitchTypeRevision:
		return "revision"
	case SwitchTypeWorktree:
		return "worktree"
	default:
		return "unknown"
	}
}

// WorkspaceSwitchRequest represents a request to switch the workspace
type WorkspaceSwitchRequest struct {
	// Type is the type of switch operation
	Type WorkspaceSwitchType
	// Target is the destination (directory path, revision/branch, or worktree path)
	Target string
	// ChangeStrategy determines how to handle uncommitted changes
	ChangeStrategy vcs.ChangeStrategy
	// CreateIfMissing creates the bookmark/branch/worktree if it doesn't exist
	CreateIfMissing bool
	// BaseRevision is the base for new bookmark creation (empty = current)
	BaseRevision string
	// VCSPreference overrides the default VCS preference for this operation
	VCSPreference vcs.VCSPreference
}

// WorkspaceSwitchResult contains the result of a workspace switch operation
type WorkspaceSwitchResult struct {
	// Success indicates if the switch was successful
	Success bool
	// Error contains any error that occurred
	Error error
	// PreviousRevision is the revision before the switch
	PreviousRevision string
	// CurrentRevision is the revision after the switch
	CurrentRevision string
	// VCSType is the VCS that was used
	VCSType vcs.VCSType
	// ChangesHandled describes how uncommitted changes were handled
	ChangesHandled string
}

// SwitchWorkspace switches the session's workspace according to the request.
// For directory changes, this is a simple cd operation.
// For revision/worktree switches, this restarts Claude with --resume to preserve conversation.
func (i *Instance) SwitchWorkspace(req WorkspaceSwitchRequest) (*WorkspaceSwitchResult, error) {
	// Extract conversation UUID before the actor command to avoid holding the mailbox
	// slot during expensive syscalls (tmux PID lookup, CGo) and I/O (JSONL reads).
	// False negatives are safe — switchWorkspaceLocked re-checks under the actor.
	if !i.HasClaudeSession() {
		i.TryExtractConversationUUID()
	}

	watched := i.HasRunningController()
	result, err := sendSyncValue(i, func(s *instanceState) (*WorkspaceSwitchResult, error) {
		return switchWorkspaceLocked(s, req)
	})
	// A switch that restarted the pane stopped the controller; startLocked does not start one.
	if watched && !i.HasRunningController() && i.Started() {
		if ctrlErr := i.StartController(); ctrlErr != nil {
			log.Warn("workspace switch: failed to restart controller", "session", i.Snapshot().Title, "err", ctrlErr)
		}
	}
	return result, err
}

// killSessionLocked kills the tmux session from within an actor command.
func killSessionLocked(s *instanceState) error {
	return s.inst.KillSession()
}

// switchRevisionLocked is the actor-safe wrapper for switchRevision.
func switchRevisionLocked(s *instanceState, vcsClient vcs.VCS, req WorkspaceSwitchRequest, result *WorkspaceSwitchResult) error {
	return s.inst.switchRevision(vcsClient, req, result)
}

// switchWorktreeLocked is the actor-safe wrapper for switchWorktree.
func switchWorktreeLocked(s *instanceState, vcsClient vcs.VCS, req WorkspaceSwitchRequest, result *WorkspaceSwitchResult) error {
	return s.inst.switchWorktree(vcsClient, req, result)
}

// switchWorkspaceLocked is the actor-safe body of SwitchWorkspace.
// All state mutations happen inside the actor command; no stateMutex needed.
func switchWorkspaceLocked(s *instanceState, req WorkspaceSwitchRequest) (*WorkspaceSwitchResult, error) {
	i := s.inst
	result := &WorkspaceSwitchResult{}

	// Validate session state
	if !i.started().Load() {
		return nil, fmt.Errorf("cannot switch workspace for session that has not been started")
	}
	if i.liveStatus() == domain.Paused {
		return nil, fmt.Errorf("cannot switch workspace for paused session - resume first")
	}

	log.Info("starting workspace switch", "type", req.Type, "session", i.Title, "target", req.Target)

	// Handle simple directory change separately (no VCS, no restart)
	if req.Type == SwitchTypeDirectory {
		if err := i.changeDirectory(req.Target); err != nil {
			result.Error = err
			return result, err
		}
		result.Success = true
		result.ChangesHandled = "none (directory change only)"
		i.mu().Lock()
		snap := BuildSnapshot(i)
		i.snapshot().Store(snap)
		i.mu().Unlock()
		return result, nil
	}

	// 1. Determine repository path
	repoPath := i.getRepoPath()
	if repoPath == "" {
		return nil, fmt.Errorf("cannot determine repository path for session")
	}

	if err := os.MkdirAll(repoPath, 0750); err != nil {
		return nil, fmt.Errorf("failed to create repository directory: %w", err)
	}
	log.Info("ensured directory exists", "path", repoPath)

	// 2. Get VCS client
	detectOpts := vcs.DefaultDetectOptions()
	if req.VCSPreference != "" {
		detectOpts.Preference = req.VCSPreference
	}

	vcsClient, err := vcs.DetectWithOptions(repoPath, detectOpts)
	if err != nil {
		if i.SessionType == domain.SessionTypeDirectory {
			log.Info("no vcs detected, falling back to simple directory change", "path", repoPath)
			i.mu().Lock()
			i.Path = repoPath
			i.snapshot().Store(BuildSnapshot(i))
			i.mu().Unlock()

			log.Info("stopping tmux session for directory change")
			if err := killSessionLocked(s); err != nil {
				return nil, fmt.Errorf("failed to stop session: %w", err)
			}
			i.started().Store(false)

			log.Info("restarting session in new directory", "path", repoPath)
			i.mu().Lock()
			snap := BuildSnapshot(i)
			i.snapshot().Store(snap)
			i.mu().Unlock()
			if err := startLocked(s, false); err != nil {
				result.Error = fmt.Errorf("failed to restart session: %w", err)
				return result, result.Error
			}

			result.Success = true
			result.ChangesHandled = "directory change without VCS"
			log.Info("successfully switched directory session", "session", i.Title, "path", repoPath)
			return result, nil
		}
		return nil, fmt.Errorf("failed to detect VCS: %w", err)
	}
	result.VCSType = vcsClient.Type()

	if currentRev, err := vcsClient.GetCurrentRevision(); err == nil {
		result.PreviousRevision = currentRev.ShortID
	}

	if uuid := i.GetConversationUUID(); uuid != "" {
		log.Info("captured conversation id for resume", "uuid", uuid)
	} else {
		log.Info("no conversation id found, restart will begin fresh conversation")
	}

	log.Info("stopping tmux session for workspace switch")
	if err := killSessionLocked(s); err != nil {
		return nil, fmt.Errorf("failed to stop session: %w", err)
	}
	i.started().Store(false)

	var switchErr error
	switch req.Type {
	case SwitchTypeRevision:
		switchErr = switchRevisionLocked(s, vcsClient, req, result)
	case SwitchTypeWorktree:
		switchErr = switchWorktreeLocked(s, vcsClient, req, result)
	}

	if switchErr != nil {
		log.Warn("switch failed, attempting recovery", "err", switchErr)
		i.mu().Lock()
		snap := BuildSnapshot(i)
		i.snapshot().Store(snap)
		i.mu().Unlock()
		if err := startLocked(s, false); err != nil {
			log.Error("recovery failed", "err", err)
		}
		result.Error = switchErr
		return result, switchErr
	}

	log.Info("restarting session with claude --resume")
	i.mu().Lock()
	snap := BuildSnapshot(i)
	i.snapshot().Store(snap)
	i.mu().Unlock()
	if err := startLocked(s, false); err != nil {
		result.Error = fmt.Errorf("failed to restart session: %w", err)
		return result, result.Error
	}

	if newRev, err := vcsClient.GetCurrentRevision(); err == nil {
		result.CurrentRevision = newRev.ShortID
	}

	result.Success = true
	log.Info("successfully switched session", "session", i.Title, "target", req.Target)

	return result, nil
}

// switchRevision handles switching to a different revision/branch
func (i *Instance) switchRevision(vcsClient vcs.VCS, req WorkspaceSwitchRequest, result *WorkspaceSwitchResult) error {
	opts := vcs.SwitchOptions{
		ChangeStrategy:  req.ChangeStrategy,
		CreateIfMissing: req.CreateIfMissing,
		BaseRevision:    req.BaseRevision,
	}

	// Record how changes will be handled
	hasChanges, _ := vcsClient.HasUncommittedChanges()
	if hasChanges {
		result.ChangesHandled = req.ChangeStrategy.String()
	} else {
		result.ChangesHandled = "no changes to handle"
	}

	// Perform the switch
	if err := vcsClient.SwitchTo(req.Target, opts); err != nil {
		return fmt.Errorf("failed to switch to %s: %w", req.Target, err)
	}

	// Update instance branch
	i.mu().Lock()
	i.Branch = req.Target
	i.snapshot().Store(BuildSnapshot(i))
	i.mu().Unlock()

	return nil
}

// switchWorktree handles switching to or creating a worktree
func (i *Instance) switchWorktree(vcsClient vcs.VCS, req WorkspaceSwitchRequest, result *WorkspaceSwitchResult) error {
	// Check if target worktree exists
	worktrees, err := vcsClient.ListWorktrees()
	if err != nil {
		log.Warn("failed to list worktrees", "err", err)
	}

	var targetWorktree *vcs.Worktree
	for _, wt := range worktrees {
		if wt.Path == req.Target || wt.Name == req.Target {
			targetWorktree = &wt
			break
		}
	}

	if targetWorktree == nil && req.CreateIfMissing {
		// Create new worktree
		// Use target as both path and name
		name := filepath.Base(req.Target)
		if err := vcsClient.CreateWorktree(req.Target, name); err != nil {
			return fmt.Errorf("failed to create worktree: %w", err)
		}

		// Refresh worktree info
		worktrees, _ = vcsClient.ListWorktrees()
		for _, wt := range worktrees {
			if wt.Path == req.Target {
				targetWorktree = &wt
				break
			}
		}
	}

	if targetWorktree == nil {
		return fmt.Errorf("worktree not found: %s", req.Target)
	}

	// Update instance to point to new worktree
	i.mu().Lock()
	i.Path = targetWorktree.Path
	if targetWorktree.Bookmark != "" {
		i.Branch = targetWorktree.Bookmark
	}
	i.snapshot().Store(BuildSnapshot(i))
	i.mu().Unlock()

	// Try to create GitWorktree wrapper for compatibility
	if gitWt, err := git.NewGitWorktreeFromExisting(targetWorktree.Path, i.Title); err == nil {
		i.gitManager.SetWorktree(gitWt)
	}

	result.ChangesHandled = "worktree switch (changes remain in original worktree)"
	return nil
}

// changeDirectory handles simple directory navigation without VCS
func (i *Instance) changeDirectory(newDir string) error {
	// Resolve path
	var absPath string
	var err error

	if filepath.IsAbs(newDir) {
		absPath = newDir
	} else {
		// Relative to current working directory
		basePath := i.getRepoPath()
		if basePath == "" {
			basePath = i.GetPath()
		}
		absPath, err = filepath.Abs(filepath.Join(basePath, newDir))
		if err != nil {
			return fmt.Errorf("invalid path: %w", err)
		}
	}

	// Verify path exists
	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("directory does not exist: %s", absPath)
		}
		return fmt.Errorf("cannot access directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory: %s", absPath)
	}

	// Security: validate path is within allowed boundaries
	if err := i.validatePathSecurity(absPath); err != nil {
		return err
	}

	// Send cd command to tmux
	cdCmd := fmt.Sprintf("cd %q\n", absPath)
	if _, err := i.pm().SendKeys(cdCmd); err != nil {
		return fmt.Errorf("failed to change directory: %w", err)
	}

	// Update instance state
	i.mu().Lock()
	i.WorkingDir = absPath
	i.UpdatedAt = timeNow()
	i.snapshot().Store(BuildSnapshot(i))
	i.mu().Unlock()

	log.Info("changed directory", "path", absPath)
	return nil
}

// validatePathSecurity ensures the target path is within allowed boundaries.
func (i *Instance) validatePathSecurity(targetPath string) error {
	repoRoot := i.getRepoPath()
	if repoRoot == "" {
		repoRoot = i.GetPath()
	}
	homeDir, _ := os.UserHomeDir()
	return workspacequery.ValidatePath(targetPath, repoRoot, homeDir)
}

// getRepoPath returns the repository root path for the session. It reads the published snapshot
// because worktree detection writes MainRepoPath from another goroutine.
func (i *Instance) getRepoPath() string {
	if wt := i.gitManager.GetWorktree(); wt != nil {
		return wt.GetWorktreePath()
	}
	snap := i.Snapshot()
	if snap.GitHub.MainRepoPath != "" {
		return snap.GitHub.MainRepoPath
	}
	return snap.Path
}

// GetVCSInfo returns information about the VCS for this session.
func (i *Instance) GetVCSInfo() (*workspacequery.VCSInfo, error) {
	return workspacequery.Describe(i.getRepoPath())
}

// ListAvailableTargets returns available switch targets (branches, bookmarks, worktrees).
func (i *Instance) ListAvailableTargets() (*workspacequery.AvailableTargets, error) {
	return workspacequery.ListTargets(i.getRepoPath())
}

// Helper to get current time (can be mocked in tests)
var timeNow = func() time.Time {
	return time.Now()
}
