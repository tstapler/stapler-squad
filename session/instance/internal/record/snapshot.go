package record

// snapshot.go defines BuildSnapshot. The InstanceSnapshot struct itself lives in session/domain;
// the actor setters stay with Instance.
//
// IMPORTANT: domain.InstanceSnapshot's field set must be kept in sync with Instance's
// mutable fields. Whenever a field is added to Instance, add it here too — this
// is the single authoritative place that "knows" every mutable field, replacing
// the silently-drifting ad hoc read-allowlists that produced the unguarded-access
// catalog described in architecture.md §1.2.
//
// PPROF VERIFICATION (IAC Epic 2):
// After deploying the lock-free reader conversions in Epic 2, use the mutex/block
// profile to confirm reduced contention:
//
//	curl -s http://localhost:8543/debug/pprof/mutex > mutex.prof
//	go tool pprof -top mutex.prof
//
// Expected: stateMutex contention (RLock sites in instance_adapter.go,
// capacity_monitor.go, review_queue_poller.go, pr_status_poller.go, and
// connectrpc_websocket.go) no longer appears in the top lock holders.
// Any remaining stateMutex entries should be write-side only (Update*, transition*).
//
//	curl -s http://localhost:8543/debug/pprof/block > block.prof
//	go tool pprof -top block.prof
//
// Expected: goroutine blocking on (*deadlock.RWMutex).RLock should drop
// proportionally to the reader-path traffic these callers generate.
//
// GitHub.PRs / HasPRLinks / LegacyPRUnrepresented (multi-PR tracking) are fields
// of this authoritative list too: they are copied from Instance, and ToInstanceData
// copies them back out so a full save never rebuilds them away.

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/prset"
)

// BuildSnapshot builds a point-in-time InstanceSnapshot from r.
// Must be called while the instance lock is held so all fields are stable.
// All reference types (slices, maps, pointers) are deep-copied so that
// mutations to the live Instance after Unlock cannot corrupt the snapshot.
func BuildSnapshot(r *Record) *domain.InstanceSnapshot {
	s := &domain.InstanceSnapshot{
		ID:                        r.ID,
		UUID:                      r.UUID,
		Title:                     r.Title,
		Path:                      r.Path,
		WorkingDir:                r.WorkingDir,
		Branch:                    r.Branch,
		CreationWarning:           r.CreationWarning,
		CreatedAt:                 r.CreatedAt,
		UpdatedAt:                 r.UpdatedAt,
		Status:                    r.Status,
		CreationProgressUpdatedAt: r.core.creationProgressUpdatedAt,
		Program:                   r.Program,
		AltScreenActive:           r.AltScreenActive,
		AltScreenBootstrapped:     r.AltScreenBootstrapped,
		Height:                    r.Height,
		Width:                     r.Width,
		AutoYes:                   r.AutoYes,
		AutoApprove:               r.AutoApprove,
		IsExpanded:                r.IsExpanded,
		Prompt:                    r.Prompt,
		InitialPrompt:             r.InitialPrompt,
		InitialPromptSentAt:       r.InitialPromptSentAt,
		Category:                  r.Category,
		Note:                      r.Note,
		SessionType:               r.SessionType,
		TmuxPrefix:                r.TmuxPrefix,
		TmuxTitle:                 r.TmuxTitle,
		TmuxServerSocket:          r.TmuxServerSocket,
		Backend:                   r.Backend,
		Tags:                      append([]string(nil), r.Tags...),
		Autonomous: domain.AutonomousModeState{
			AutonomousMode:       r.AutonomousMode,
			AutonomousTurn:       r.AutonomousTurn,
			AutonomousMaxTurns:   r.AutonomousMaxTurns,
			AutonomousOutcome:    r.AutonomousOutcome,
			AutonomousStopReason: r.AutonomousStopReason,
		},
		GitHub: domain.GitHubIntegration{
			GitHubPRNumber:         r.GitHubPRNumber,
			GitHubPRURL:            r.GitHubPRURL,
			GitHubOwner:            r.GitHubOwner,
			GitHubRepo:             r.GitHubRepo,
			GitHubHost:             r.GitHubHost,
			GitHubSourceRef:        r.GitHubSourceRef,
			ClonedRepoPath:         r.ClonedRepoPath,
			MainRepoPath:           r.MainRepoPath,
			IsWorktree:             r.IsWorktree,
			GitHubIsFork:           r.GitHubIsFork,
			GitHubPRState:          r.GitHubPRState,
			GitHubPRIsDraft:        r.GitHubPRIsDraft,
			GitHubPRPriority:       r.GitHubPRPriority,
			GitHubApprovedCount:    r.GitHubApprovedCount,
			GitHubChangesReqCount:  r.GitHubChangesReqCount,
			GitHubCheckConclusion:  r.GitHubCheckConclusion,
			GitHubChecks:           append([]domain.GitHubCheckItem(nil), r.GitHubChecks...),
			GitHubReviewFeedback:   append([]domain.GitHubReviewItem(nil), r.GitHubReviewFeedback...),
			GitHubMergeable:        r.GitHubMergeable,
			GitHubPRStatusTerminal: r.GitHubPRStatusTerminal,
			LastPRStatusCheck:      r.LastPRStatusCheck,
			PRs:                    append([]domain.PRView(nil), r.PRs...),
			LegacyPRUnrepresented:  r.LegacyPRUnrepresented,
			HasPRLinks:             r.HasPRLinks,
		},
		Checkpoints:                append(domain.CheckpointList(nil), r.Checkpoints...),
		ActiveCheckpoint:           r.ActiveCheckpoint,
		ForkedFromID:               r.ForkedFromID,
		RestartedFromSessionID:     r.RestartedFromSessionID,
		OneShot:                    r.OneShot,
		Hidden:                     r.Hidden,
		Pinned:                     r.Pinned,
		ProjectID:                  r.ProjectID,
		HistoryFilePath:            r.HistoryFilePath,
		EverHadConversationHistory: r.EverHadConversationHistory,
		LastReviveOutcome:          r.LastReviveOutcome,
		MCPServerURL:               r.MCPServerURL,
		AppendSystemPrompt:         r.AppendSystemPrompt,
		AllowedTools:               r.AllowedTools,
		PermissionMode:             r.PermissionMode,
		PauseReason:                r.PauseReason,
		ExitReason:                 r.ExitReason,
		WorkflowID:                 r.WorkflowID,
		CLIFlags:                   r.CLIFlags,
		ExistingWorktree:           r.ExistingWorktree,
		ExtraArgs:                  append([]string(nil), r.ExtraArgs...),
		LaunchCommand:              r.LaunchCommand,
		CreationProgress:           r.CreationProgress,
		Retry:                      r.RetryState,
		ReviewState:                r.ReviewState,
		LastMeaningfulChangeAt:     r.LastMeaningfulChangeAt,
		TurnEnded:                  r.TurnEnded,
		InstanceType:               r.InstanceType,
		IsManaged:                  r.IsManaged,
		Artifacts:                  r.Artifacts,
		ContextHealth:              r.ContextHealth,
	}

	// With any link, the legacy scalars show the active PR (pure: no config read).
	if m, ok := prset.ProjectLegacyPRMirror(s.GitHub.PRs, s.Branch); ok {
		s.GitHub.GitHubPRNumber = m.Number
		s.GitHub.GitHubPRURL = m.URL
		s.GitHub.GitHubPRStatusTerminal = m.Terminal
	}

	s.Retry.RetryHistory = append([]domain.RetryAttemptRecord(nil), r.RetryHistory...)

	// Deep copy RateLimitAutoResume *bool
	if r.RateLimitAutoResume != nil {
		v := *r.RateLimitAutoResume
		s.RateLimitAutoResume = &v
	}

	// Deep copy ArchivedAt *time.Time
	if r.ArchivedAt != nil {
		t := *r.ArchivedAt
		s.ArchivedAt = &t
	}

	// Deep copy EnvVars map[string]string
	if r.EnvVars != nil {
		s.EnvVars = make(map[string]string, len(r.EnvVars))
		for k, v := range r.EnvVars {
			s.EnvVars[k] = v
		}
	}

	// Deep copy Permissions.RequiresConfirmation map[string]bool
	s.Permissions = r.Permissions
	if r.Permissions.RequiresConfirmation != nil {
		s.Permissions.RequiresConfirmation = make(map[string]bool, len(r.Permissions.RequiresConfirmation))
		for k, v := range r.Permissions.RequiresConfirmation {
			s.Permissions.RequiresConfirmation[k] = v
		}
	}

	// Deep copy ExternalMetadata pointer (copy the pointee, not the pointer)
	if r.ExternalMetadata != nil {
		meta := *r.ExternalMetadata
		s.ExternalMetadata = &meta
	}

	// Deep copy RuleTagProvenance map[string]string (ADR-002) — never alias the
	// live Instance map, mirroring Tags' copy above (instance-lock-free-reads.md).
	if r.RuleTagProvenance != nil {
		s.RuleTagProvenance = make(map[string]string, len(r.RuleTagProvenance))
		for k, v := range r.RuleTagProvenance {
			s.RuleTagProvenance[k] = v
		}
	}

	// Deep copy SuppressedRuleTags map[string]bool (ADR-002).
	if r.SuppressedRuleTags != nil {
		s.SuppressedRuleTags = make(map[string]bool, len(r.SuppressedRuleTags))
		for k, v := range r.SuppressedRuleTags {
			s.SuppressedRuleTags[k] = v
		}
	}

	return s
}

// Snapshot returns r's published snapshot, never nil. On the first call for a record that bypassed
// the construction path (struct literals in tests) it builds one lazily under the read lock and
// stores it with a CAS so concurrent first callers converge on one value.
func Snapshot(r *Record) *domain.InstanceSnapshot {
	if snap := r.core.snapshot.Load(); snap != nil {
		return snap
	}
	r.core.mu.RLock()
	snap := BuildSnapshot(r)
	r.core.mu.RUnlock()
	r.core.snapshot.CompareAndSwap(nil, snap)
	return r.core.snapshot.Load()
}
