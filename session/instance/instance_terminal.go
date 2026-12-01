package instance

// instance_terminal.go contains working-directory capture, identity/title methods,
// GitHub metadata delegation, permissions, and other display-oriented Instance methods.

import (
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/repopath"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git"
)

// GetCreatedAt returns the time this instance was created. The field is immutable after creation.
func (i *Instance) GetCreatedAt() time.Time {
	return i.CreatedAt
}

// GetTitle returns the session title/name.
func (i *Instance) GetTitle() string {
	return i.Title
}

// GetStableID returns a stable identifier for this instance.
// If UUID is set, returns it. Falls back to Title for backward compatibility
// with sessions that pre-date UUID assignment.
func (i *Instance) GetStableID() string {
	if i.UUID != "" {
		return i.UUID
	}
	return i.Title
}

// GetProgram returns the program this instance runs (e.g. "claude", "aider").
//
// Reads via Snapshot(), not a direct i.Program field access: actor commands
// (SetProgram/SwitchProgram and friends) write i.Program directly outside
// i.mu, publishing the change only by atomically storing a fresh snapshot at
// the end of the mutation — the same reasoning as GetStatus's doc comment.
// claudectl.ClaudeController.Start reads this from a different goroutine than whatever
// last set it, so only the atomic snapshot read is synchronized with that
// write; a direct field read or an i.mu-guarded read would not be.
func (i *Instance) GetProgram() string {
	return i.Snapshot().Program
}

// GetAltScreenActive reports whether this instance's pane was last observed
// in the alternate screen buffer. Reads via Snapshot(), not the raw field --
// see .claude/rules/instance-lock-free-reads.md.
func (i *Instance) GetAltScreenActive() bool {
	return i.Snapshot().AltScreenActive
}

// GetAltScreenBootstrapped reports whether AltScreenActive reflects a
// confirmed observation (live transition or a completed
// IsAlternateScreenActiveBootstrap query) rather than its unset zero value --
// see altScreenActiveForSnapshot (server/services/connectrpc_websocket.go),
// the one caller that needs to tell "confirmed not in alt screen" apart from
// "never checked" before deciding whether a fresh tmux query is warranted.
func (i *Instance) GetAltScreenBootstrapped() bool {
	return i.Snapshot().AltScreenBootstrapped
}

// MatchesID reports whether id refers to this instance.
// Accepts the stable UUID, the legacy Title, or the full tmux session name
// (e.g. "staplersquad_my-session") so that hook notifications sent from inside
// managed tmux sessions are correctly attributed to their human-readable session.
func (i *Instance) MatchesID(id string) bool {
	if i.Title == id || i.GetStableID() == id {
		return true
	}
	if tmuxName := i.GetTmuxSessionName(); tmuxName != "" && tmuxName == id {
		return true
	}
	return false
}

// SetTitle sets the title of the instance. Returns an error if the instance has started.
// We can't change the title once it's been used for a tmux session etc.
func (i *Instance) SetTitle(title string) error {
	if i.started.Load() {
		return fmt.Errorf("cannot change title of a started instance")
	}
	i.Title = title
	return nil
}

// Rename renames this session. Validates title constraints and updates UpdatedAt.
func (i *Instance) Rename(newTitle string) error {
	// Validate title length
	if len(newTitle) < MinTitleLength || len(newTitle) > MaxTitleLength {
		return ErrInvalidTitleLength
	}

	// Validate title characters
	if !isValidTitle(newTitle) {
		return ErrInvalidTitleChars
	}

	if newTitle == i.Title {
		// No change needed
		return nil
	}

	// Use mutex for thread safety
	i.mu.Lock()
	// Update the title
	i.pinTmuxTitleLocked()
	oldTitle := i.Title
	i.Title = newTitle
	i.UpdatedAt = time.Now()
	i.snapshot.Store(BuildSnapshot(i))
	i.mu.Unlock()

	// After releasing i.mu: pm() takes pmMu, and updateProcessManagerForRestart nests i.mu inside
	// pmMu, so calling it with i.mu held would be an ABBA deadlock.
	i.syncProcessLabel(newTitle)
	log.Info("renamed session", "from", oldTitle, "to", newTitle)
	return nil
}

// pinTmuxTitleLocked remembers, before a rename, the title a started session's tmux
// session was named after. Caller holds i.mu.
func (i *Instance) pinTmuxTitleLocked() {
	if i.started.Load() && i.TmuxTitle == "" {
		i.TmuxTitle = i.Title
	}
}

// combineErrors combines multiple errors into a single error.
func (i *Instance) combineErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}

	errMsg := "multiple cleanup errors occurred:"
	for _, err := range errs {
		errMsg += "\n  - " + err.Error()
	}
	return fmt.Errorf("%s", errMsg)
}

// CaptureCurrentState records the pane's current working directory into WorkingDir.
// Called during graceful shutdown so cold restore can restart in the right directory.
// No-op if the session is not started, paused, or the tmux session is dead.
//
// For a worktree session, a captured path outside the worktree is refused rather
// than persisted (BUG-033): live-confirmed on an autonomous backlog session whose
// own isolated worktree was created successfully and never touched, while its agent
// ran real work — two feature commits and a branch checkout — directly in the
// shared parent repo checkout instead, apparently after `cd`-ing there mid-task.
// resolveStartPath already had a read-side backstop against a stale out-of-worktree
// WorkingDir, but that guard only fires when i.gitManager.HasWorktree() happens to
// already be true at the moment a session (re)starts — not guaranteed on every
// restart ordering — so a bad path could still be captured here, persisted, and
// later used unguarded. Gating the write itself closes the gap at its source
// instead of only defending against it on read.
func (i *Instance) CaptureCurrentState() error {
	if !i.started.Load() || i.gateStatus() == domain.Paused {
		return nil
	}
	if !i.pm().IsAlive() {
		return nil
	}
	path, err := func() (string, error) {
		r, ok := proccontract.CapabilityOf[proccontract.PaneCwdReporter](i.wiredManager())
		if !ok {
			return "", nil
		}
		return r.PaneCurrentPath()
	}()
	if err != nil {
		return fmt.Errorf("CaptureCurrentState '%s': %w", i.Title, err)
	}
	if path == "" {
		return nil
	}
	if i.gitManager.HasWorktree() {
		if worktreePath := i.gitManager.GetWorktreePath(); worktreePath != "" && PathEscapesRoot(worktreePath, path) {
			log.Warn("refusing to persist working dir outside worktree", "session", i.Title, "path", path, "worktree", worktreePath)
			return nil
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.WorkingDir = path
	i.snapshot.Store(BuildSnapshot(i))
	return nil
}

// GetPermissions returns the permissions for this instance based on its type.
func (i *Instance) GetPermissions() domain.InstancePermissions {
	if i.IsManaged {
		return domain.GetManagedPermissions()
	}

	// External instance - permissions depend on discovery configuration
	// For now, we'll use a conservative default (view-only)
	// TODO: This should be configurable via PTYDiscoveryConfig
	return domain.GetExternalPermissions(false)
}

// GetStatusIconForType returns the appropriate status icon based on instance type.
func (i *Instance) GetStatusIconForType() string {
	if !i.IsManaged {
		return "👁" // Eye icon for external/view-only instances
	}

	// Managed instance - use standard status icons
	switch i.gateStatus() {
	case domain.Active:
		return "●"
	case domain.Creating:
		return "⏳"
	case domain.Paused:
		return "⏸"
	case domain.Hibernated:
		return "❄"
	default:
		return "?"
	}
}

// ---- GitHub Metadata Delegation ------------------------------------------------
// The following methods delegate to GitHubMetadataView value object.
// The 6 GitHub fields remain on Instance for backward compatibility with
// instance_adapter.go and serialization (ToInstanceData/FromInstanceData).

// GitHub returns a read-only view of the GitHub metadata for this instance.
// Reads through Snapshot() rather than the raw fields: setGitHubResolutionLocked
// writes these under i.mu from the actor goroutine, so an unguarded read here
// races it exactly like the pre-fix GetEffectiveRootDir did (backlog 10fc3913).
func (i *Instance) GitHub() repopath.GitHubMetadataView {
	gh := i.Snapshot().GitHub
	return repopath.GitHubMetadataView{
		PRNumber:       gh.GitHubPRNumber,
		PRURL:          gh.GitHubPRURL,
		Owner:          gh.GitHubOwner,
		Repo:           gh.GitHubRepo,
		Host:           gh.GitHubHost,
		SourceRef:      gh.GitHubSourceRef,
		ClonedRepoPath: gh.ClonedRepoPath,
	}
}

// IsPRSession returns true if this session was created from a GitHub PR URL.
// Delegates to GitHubMetadataView.IsPRSession.
func (i *Instance) IsPRSession() bool { return i.GitHub().IsPRSession() }

// GetGitHubRepoFullName returns "owner/repo" format, or empty string.
// Delegates to GitHubMetadataView.RepoFullName.
func (i *Instance) GetGitHubRepoFullName() string { return i.GitHub().RepoFullName() }

// GetPRDisplayInfo returns a human-readable PR description for UI display.
// Delegates to GitHubMetadataView.PRDisplayInfo.
func (i *Instance) GetPRDisplayInfo() string { return i.GitHub().PRDisplayInfo() }

// IsGitHubSession returns true if this session has GitHub owner and repo set.
// Delegates to GitHubMetadataView.IsGitHubSession.
func (i *Instance) IsGitHubSession() bool { return i.GitHub().IsGitHubSession() }

// prUpdateResult is returned by UpdatePRStatus.
type prUpdateResult struct {
	PriorityChanged        bool
	CheckConclusionChanged bool
}

// CurrentBranch returns the branch the session is currently on.
// For worktree sessions, it returns the stored Branch field (set at creation and on worktree
// changes). For directory sessions, Branch is never stored, so it reads the branch live
// from the working directory via git. Returns "" if the branch cannot be determined.
func (i *Instance) CurrentBranch() string {
	if branch := i.Snapshot().Branch; branch != "" {
		return branch
	}
	workDir := i.GetWorkingDirectory()
	if workDir == "" {
		return ""
	}
	branch, err := git.GetCurrentBranchName(workDir)
	if err != nil {
		log.Debug("CurrentBranch: could not read branch from git", "session", i.Title, "err", err)
		return ""
	}
	return branch
}

// PRStatusUpdate bundles the fields PRStatusPoller writes to an Instance on each
// successful fetch. Introduced when itemized checks/review feedback/mergeable were
// added — the prior 7-positional-parameter signature was already at the limit this
// repo's primitive-obsession checklist flags.
type PRStatusUpdate struct {
	State           string
	Priority        string
	CheckConclusion string
	Mergeable       string
	ApprovedCount   int
	ChangesReqCount int
	IsDraft         bool
	Terminal        bool
	Checks          []domain.GitHubCheckItem
	Reviews         []domain.GitHubReviewItem
}

// UpdatePRStatus atomically updates the PR status fields on this instance.
// Called by PRStatusPoller on each successful fetch.
// Returns prUpdateResult indicating whether the priority changed.
func (i *Instance) UpdatePRStatus(update PRStatusUpdate) prUpdateResult {
	result, _ := sendSyncValue(i, func(s *instanceState) (prUpdateResult, error) {
		var result prUpdateResult
		inst := s.inst
		// i.mu guards the writes + buildSnapshot together: legacy setters
		// (MarkViewed & co.) mutate other fields directly under i.mu.Lock() from
		// outside the actor — see runActor's doc comment in actor.go.
		inst.mu.Lock()
		result.PriorityChanged = update.Priority != inst.GitHubPRPriority
		result.CheckConclusionChanged = update.CheckConclusion != inst.GitHubCheckConclusion
		inst.GitHubPRState = update.State
		inst.GitHubPRPriority = update.Priority
		inst.GitHubPRIsDraft = update.IsDraft
		inst.GitHubApprovedCount = update.ApprovedCount
		inst.GitHubChangesReqCount = update.ChangesReqCount
		inst.GitHubCheckConclusion = update.CheckConclusion
		inst.GitHubPRStatusTerminal = update.Terminal
		inst.GitHubChecks = update.Checks
		inst.GitHubReviewFeedback = update.Reviews
		inst.GitHubMergeable = update.Mergeable
		inst.LastPRStatusCheck = time.Now()
		applyLegacyUpdateToActivePR(inst, update)
		snap := BuildSnapshot(inst)
		inst.mu.Unlock()
		inst.snapshot.Store(snap)
		return result, nil
	})
	return result
}

// syncProcessLabel tells the process manager the record's new title: tymux keys record identity
// and daemon session names on it, so a stale label would leave the old one registered.
func (i *Instance) syncProcessLabel(title string) {
	if l, ok := proccontract.CapabilityOf[proccontract.SessionLabeler](i.pm()); ok {
		l.SetSessionLabel(title)
	}
}
