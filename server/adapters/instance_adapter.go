package adapters

import (
	"fmt"
	"sync"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/terminalstate"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/cdp"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/detection/ratelimit"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tokens"
	"github.com/tstapler/stapler-squad/session/vnc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// piExtensionHealthResolverMu guards concurrent read/write of
// piExtensionHealthResolver. RWMutex rather than hook_injector.go's plain
// hookBaseURLFnMu: InstanceToProto's resolver read is on the session-listing
// hot path (called once per session per poll) while the write happens at
// most once at server startup, so concurrent readers should not serialize
// against each other.
var (
	piExtensionHealthResolverMu sync.RWMutex
	piExtensionHealthResolver   func(sessionID, program string) sessionv1.PiExtensionHealth
)

// SetPiExtensionHealthResolver wires server/services/piextension.PiExtensionHealthTracker
// (pi-support Epic 4.2) into InstanceToProto. adapters cannot import
// server/services directly (services already imports adapters), so server.go's
// wireDepsIntoServer supplies this closure during real server wiring, exactly
// like hook_injector.go's SetHookBaseURLFn. Passing nil is a no-op — every
// session's pi_extension_health field stays PI_EXTENSION_HEALTH_UNSPECIFIED
// (the zero value) until wired, which is the correct default for tests and
// any caller that never sets this up.
func SetPiExtensionHealthResolver(fn func(sessionID, program string) sessionv1.PiExtensionHealth) {
	piExtensionHealthResolverMu.Lock()
	defer piExtensionHealthResolverMu.Unlock()
	piExtensionHealthResolver = fn
}

func getPiExtensionHealthResolver() func(sessionID, program string) sessionv1.PiExtensionHealth {
	piExtensionHealthResolverMu.RLock()
	defer piExtensionHealthResolverMu.RUnlock()
	return piExtensionHealthResolver
}

// artifactsToProto maps the stored scan blob to the wire message. A session with
// no blob reports why: "scanning" when a transcript is linked and awaiting its
// first scan, otherwise "not_linked". supportsTranscript is only consulted for
// the unlinked case, since it reads program config from disk.
func artifactsToProto(a *domain.SessionArtifactsBlob, linked bool, supportsTranscript func() bool) *sessionv1.SessionArtifacts {
	if a == nil {
		if linked {
			return &sessionv1.SessionArtifacts{ScanState: string(domain.ScanStateScanning), TranscriptSupported: true}
		}
		return &sessionv1.SessionArtifacts{ScanState: string(domain.ScanStateNotLinked), TranscriptSupported: supportsTranscript()}
	}
	return &sessionv1.SessionArtifacts{
		PrUrls:              validUTF8All(a.PRURLs),
		CommitShas:          validUTF8All(a.CommitSHAs),
		ExternalUrls:        validUTF8All(a.ExternalURLs),
		LastScannedAt:       timestamppb.New(a.LastScannedAt),
		ScanState:           string(a.State()),
		TranscriptSupported: true,
		Records:             artifactRecordsToProto(a.Records),
	}
}

// InstanceToProto converts a session.Instance to a proto Session message.
// workflowNames is an optional map from workflow UUID to workflow name; pass nil to omit workflow_name.
func InstanceToProto(inst *instance.Instance, workflowNames map[string]string) *sessionv1.Session {
	if inst == nil {
		return nil
	}

	// Take a single lock-free snapshot so all field reads below are consistent and
	// race-free. Method calls (GetStableID, GetEffectiveStatus, etc.) have their own
	// synchronisation and are left as-is. Fields absent from InstanceSnapshot
	// (LaunchCommand, CreationProgress) remain as direct reads.
	snap := inst.Snapshot()
	// One Workspace() call for every path field, so the conversion keeps
	// costing at most the single os.Stat it always did.
	ws := inst.Workspace()

	protoSession := &sessionv1.Session{
		Id:         inst.GetStableID(),
		Title:      snap.Title,
		Path:       ws.ExistingDir,
		WorkingDir: ws.ActiveDir,

		RepoRoot:    ws.RepoRoot,
		WorktreeDir: ws.WorktreeDir,
		ActiveDir:   ws.ActiveDir,
		ExistingDir: ws.ExistingDir,

		Branch:             snap.Branch,
		Status:             statusToProto(inst.GetEffectiveStatus()),
		Program:            snap.Program,
		Height:             int32(snap.Height), //#nosec G115 -- terminal row count, bounded well under int32 max
		Width:              int32(snap.Width),  //#nosec G115 -- terminal column count, bounded well under int32 max
		CreatedAt:          timestamppb.New(snap.CreatedAt),
		UpdatedAt:          timestamppb.New(snap.UpdatedAt),
		AutoYes:            snap.AutoYes,
		AutoApprove:        snap.AutoApprove,
		AutonomousMode:     snap.Autonomous.AutonomousMode,
		AutonomousTurn:     snap.Autonomous.AutonomousTurn,
		AutonomousMaxTurns: snap.Autonomous.AutonomousMaxTurns,
		AutonomousOutcome:  snap.Autonomous.AutonomousOutcome,
		Prompt:             snap.Prompt,
		InitialPrompt:      snap.InitialPrompt,
		Category:           snap.Category,
		Note:               snap.Note,
		IsExpanded:         snap.IsExpanded,
		SessionType:        sessionTypeToProto(snap.SessionType),
		TmuxPrefix:         snap.TmuxPrefix,
		Tags:               snap.Tags,              // Tag-based organization
		RuleTagProvenance:  snap.RuleTagProvenance, // session-classifier-pipeline: tag -> owning rule ID / "llm"
		// Terminal activity timestamps for staleness detection
		LastTerminalUpdate:   timestamppb.New(snap.LastTerminalUpdate),
		LastMeaningfulOutput: timestamppb.New(snap.LastMeaningfulOutput),
		// GitHub integration fields
		GithubPrNumber:  int32(snap.GitHub.GitHubPRNumber), //#nosec G115 -- GitHub PR numbers are far below int32 max
		GithubPrUrl:     snap.GitHub.GitHubPRURL,
		PullRequests:    SessionPullRequestsForList(snap.GitHub.PRs, snap.Branch), // slim form (K11); the legacy scalars above stay the active PR's mirror
		GithubOwner:     snap.GitHub.GitHubOwner,
		GithubRepo:      snap.GitHub.GitHubRepo,
		GithubHost:      snap.GitHub.GitHubHost,
		GithubSourceRef: snap.GitHub.GitHubSourceRef,
		ClonedRepoPath:  snap.GitHub.ClonedRepoPath,
		// Instance type and external metadata
		InstanceType:     instanceTypeToProto(snap.InstanceType),
		ExternalMetadata: externalMetadataToProto(snap.ExternalMetadata),
		// PR status fields (populated by PRStatusPoller)
		GithubPrState:         inst.GitHubPRState,
		GithubPrIsDraft:       inst.GitHubPRIsDraft,
		GithubPrPriority:      inst.GitHubPRPriority,
		GithubApprovedCount:   int32(inst.GitHubApprovedCount),   //#nosec G115 -- PR review count, always small
		GithubChangesReqCount: int32(inst.GitHubChangesReqCount), //#nosec G115 -- PR review count, always small
		GithubCheckConclusion: snap.ActiveCheckConclusion(),
		GithubChecks:          checksToProto(inst.GitHubChecks),
		GithubReviewFeedback:  reviewFeedbackToProto(inst.GitHubReviewFeedback),
		GithubMergeable:       inst.GitHubMergeable,
		LastPrStatusCheck:     timestamppb.New(inst.LastPRStatusCheck),
		WorkspaceKey:          inst.WorkspaceKey(),
		LaunchCommand:         snap.LaunchCommand,
		// Restart-from-session lineage (Story 2.3.1)
		RestartedFromSessionId: snap.RestartedFromSessionID,
	}

	applyRetryState(protoSession, inst)

	protoSession.Artifacts = artifactsToProto(snap.Artifacts, snap.HistoryFilePath != "", inst.SupportsTranscript)

	applyWorktreeAndDiff(protoSession, inst)

	// Convert Claude session data if available
	if cs := inst.GetClaudeSession(); cs != nil {
		protoSession.ClaudeSession = &sessionv1.ClaudeSession{
			SessionId:      cs.ConversationUUID,
			ConversationId: cs.SquadSessionID,
			ProjectName:    cs.ProjectName,
		}
	}

	// History file linkage — path to the Claude JSONL conversation file.
	protoSession.HistoryFilePath = snap.HistoryFilePath

	// Outcome of the most recent start/cold-restore decision.
	protoSession.ReviveOutcome = reviveOutcomeToProto(snap.LastReviveOutcome)

	// Creation progress message — only meaningful during Creating state.
	if inst.IsCreating() {
		if inst.CreationProgress != "" {
			protoSession.CreationProgress = inst.CreationProgress
		} else {
			protoSession.CreationProgress = "Starting session..."
		}
	}

	// Reason the async creation pipeline failed — only meaningful when the
	// session is Failed. See session.Instance.FailureReason's doc comment.
	protoSession.FailureReason = inst.FailureReason()

	// Rate limit state propagation.
	protoSession.RateLimitState = rateLimitStateToProto(ratelimit.RateLimitState(inst.GetRateLimitState()))
	if t := inst.GetRateLimitResetTime(); !t.IsZero() {
		protoSession.RateLimitResetTime = timestamppb.New(t)
	}
	protoSession.RateLimitEnabled = inst.IsRateLimitEnabled()

	// Pause reason — empty for sessions that have never been paused.
	protoSession.PauseReason = snap.PauseReason

	// Exit reason — only meaningful when status == SESSION_STATUS_CRASHED.
	protoSession.ExitReason = snap.ExitReason

	applyBrowserStreamStates(protoSession, inst)

	applyStatusDetection(protoSession, inst, snap)

	// Hidden flag — system/background sessions excluded from default list/review queue.
	protoSession.Hidden = snap.Hidden
	protoSession.Pinned = snap.Pinned
	protoSession.TerminalReadOnly, _ = terminalstate.TerminalInputBlock(snap)

	// Workflow linkage, name, and archive state.
	protoSession.WorkflowId = snap.WorkflowID
	if snap.WorkflowID != "" && workflowNames != nil {
		protoSession.WorkflowName = workflowNames[snap.WorkflowID]
	}
	if snap.ArchivedAt != nil {
		protoSession.ArchivedAt = timestamppb.New(*snap.ArchivedAt)
	}

	// remote_name (field 76): host badge for a remote session (ssh-remote-workspaces
	// Epic 6.2). Derived live from ExecutionTarget rather than a persisted field --
	// see the proto field's doc comment for why (ExecutionTarget is `json:"-"`, not
	// reconstructed across a restart). Empty (the zero value) for a LocalTarget.
	if remoteTarget, ok := inst.GetExecutionTarget().(proccontract.RemoteExecutionTarget); ok {
		protoSession.RemoteName = remoteTarget.Target().Name
	}

	// pi approval-extension health (pi-support Epic 4.2) — derived live at read
	// time via the injected resolver, never persisted. Left at the zero value
	// (PI_EXTENSION_HEALTH_UNSPECIFIED) when unwired (e.g. tests) or when the
	// resolver itself determines this isn't a pi session / the flag is off.
	if resolver := getPiExtensionHealthResolver(); resolver != nil {
		protoSession.PiExtensionHealth = resolver(protoSession.Id, snap.Program)
	}

	applySessionGoal(protoSession, inst)

	return protoSession
}

// applyRetryState copies the session-retry-backoff fields (76-80).
func applyRetryState(protoSession *sessionv1.Session, inst *instance.Instance) {
	// Retry state (session-retry-backoff), fields 76-80. Read directly from
	// the instance (not the InstanceSnapshot atomic pointer, which predates
	// this feature) via RetrySnapshot's race-free copy.
	rs := inst.RetrySnapshot()
	protoSession.RetryAttempt = int32(rs.RetryAttempt)         //#nosec G115 -- retry attempt count, capped by policy
	protoSession.RetryMaxAttempts = int32(rs.RetryMaxAttempts) //#nosec G115 -- retry attempt cap, always small
	protoSession.LastFailureReason = rs.LastFailureReason
	if !rs.NextRetryAt.IsZero() {
		protoSession.NextRetryAt = timestamppb.New(rs.NextRetryAt)
	}
	if len(rs.RetryHistory) > 0 {
		protoSession.RetryHistory = make([]*sessionv1.RetryAttemptRecord, len(rs.RetryHistory))
		for i, rec := range rs.RetryHistory {
			protoSession.RetryHistory[i] = &sessionv1.RetryAttemptRecord{
				Attempt:   int32(rec.Attempt), //#nosec G115 -- retry attempt count, capped by policy
				Reason:    rec.Reason,
				Timestamp: timestamppb.New(rec.Timestamp),
			}
		}
	}
}

// applyWorktreeAndDiff copies git worktree, diff stats and the commits-ahead signal.
func applyWorktreeAndDiff(protoSession *sessionv1.Session, inst *instance.Instance) {
	// Convert git worktree data if available
	wt, err := inst.GetGitWorktree()
	if err == nil && wt != nil {
		protoSession.GitWorktree = &sessionv1.GitWorktree{
			RepoPath:      wt.GetRepoPath(),
			WorktreePath:  wt.GetWorktreePath(),
			BranchName:    wt.GetBranchName(),
			BaseCommitSha: wt.GetBaseCommitSHA(),

			GitStatusUnavailable: wt.GitStatusUnavailable(),
		}
	}

	// Convert diff stats if available
	if inst.GetDiffStats() != nil {
		stats := inst.GetDiffStats()
		protoSession.DiffStats = &sessionv1.DiffStats{
			Added:   int32(stats.Added),   //#nosec G115 -- diff line count, bounded well under int32 max
			Removed: int32(stats.Removed), //#nosec G115 -- diff line count, bounded well under int32 max
		}
	}

	// Cached "has commits ahead of base" signal (AC6) — see Instance.UpdateDiffStats.
	protoSession.HasCommitsAhead = inst.GetHasCommitsAhead()
}

// applyBrowserStreamStates copies the VNC and CDP browser-streaming state.
func applyBrowserStreamStates(protoSession *sessionv1.Session, inst *instance.Instance) {
	// VNC / browser-passthrough state.
	if vncMgr := inst.Display().VNCManager(); vncMgr != nil {
		vncState := vncMgr.State()
		protoSession.VncState = &sessionv1.VNCState{
			Status:                mapVNCStatus(vncState.Status),
			DisplayNumber:         int32(vncState.DisplayNumber), //#nosec G115 -- X11 display number, always small
			BrowserWindowDetected: vncState.BrowserWindowDetected,
			// VncPassword intentionally omitted in list/watch paths — only exposed by GetSession.
		}
	}

	// CDP / browser-streaming state.
	if cdpMgr := inst.Display().CDPManager(); cdpMgr != nil {
		cdpState := cdpMgr.State()
		protoSession.CdpState = &sessionv1.CDPState{
			Status: mapCDPStatus(cdpState.Status),
		}
	}
}

// applyStatusDetection copies SubStatus, DetectedStatus/Context, ContextHealth and SubagentCount.
func applyStatusDetection(protoSession *sessionv1.Session, inst *instance.Instance, snap *domain.InstanceSnapshot) {
	// Compute status info once for SubStatus + DetectedStatus + DetectedContext.
	var statusInfo statusmgr.InstanceStatusInfo
	if snap.Status == domain.Active {
		if mgr := inst.GetStatusManager(); mgr != nil {
			statusInfo = mgr.GetStatus(inst)
		}
	}

	// SubStatus: fine-grained activity state derived from terminal detection.
	// Only meaningful for Active sessions; non-Active sessions always return UNSPECIFIED.
	protoSession.SubStatus = toProtoSubStatusFromInfo(snap.Status, inst.GetRateLimitState(), statusInfo)

	// DetectedStatus / DetectedContext: typed detection fields (fields 68–69).
	if statusInfo.IsControllerActive && statusInfo.ClaudeStatus != detection.StatusUnknown {
		protoSession.DetectedStatus = detection.DetectedStatusToProto(statusInfo.ClaudeStatus)
		protoSession.DetectedContext = statusInfo.StatusContext
	}

	// ContextHealth / ContextHealthReason (fields 97–98): left UNSPECIFIED until a
	// verdict with enough samples exists (e.g. never for non-Claude sessions).
	if snap.ContextHealth.Level != domain.HealthUnknown {
		protoSession.ContextHealth = tokens.ContextHealthLevelToProto(snap.ContextHealth.Level)
		protoSession.ContextHealthReason = snap.ContextHealth.Reason
	}

	// SubagentCount (field 75): count of background agents/shells/monitors from the
	// WaitingForAgent detector. Set unconditionally — InstanceStatusInfo.SubagentCount is
	// already 0 by construction when the controller is inactive or status isn't
	// WaitingForAgent, so a guard here would be a no-op.
	protoSession.SubagentCount = int32(statusInfo.SubagentCount) //#nosec G115 -- detector-derived count of a handful of shells/monitors, always small
}

// applySessionGoal copies the goal summary set via the set_session_goal MCP tool.
func applySessionGoal(protoSession *sessionv1.Session, inst *instance.Instance) {
	// Session goal summary — populated when a goal has been set via set_session_goal MCP tool.
	if g := inst.Goal().Get(); g != nil {
		tasksJSON, _ := sessiongoal.EncodeTasks(g.Tasks) // empty string on error is safe
		protoSession.Goal = &sessionv1.SessionGoalSummary{
			GoalText:   g.Goal,
			Status:     g.Status,
			TasksTotal: int32(g.TasksTotal()), //#nosec G115 -- task list length, always small
			TasksDone:  int32(g.TasksDone()),  //#nosec G115 -- task list length, always small
			TasksJson:  tasksJSON,
			UpdatedAt:  timestamppb.New(g.UpdatedAt),
		}
	}
}

// mapVNCStatus converts a vnc.VNCStatus to the proto VNCStatus enum.
func mapVNCStatus(status vnc.VNCStatus) sessionv1.VNCStatus {
	switch status {
	case vnc.VNCStatusStarting:
		return sessionv1.VNCStatus_VNC_STATUS_STARTING
	case vnc.VNCStatusReady:
		return sessionv1.VNCStatus_VNC_STATUS_READY
	case vnc.VNCStatusNoBrowser:
		return sessionv1.VNCStatus_VNC_STATUS_NO_BROWSER
	case vnc.VNCStatusPassthrough:
		return sessionv1.VNCStatus_VNC_STATUS_PASSTHROUGH
	case vnc.VNCStatusUnavailable:
		return sessionv1.VNCStatus_VNC_STATUS_UNAVAILABLE
	default:
		return sessionv1.VNCStatus_VNC_STATUS_UNSPECIFIED
	}
}

// mapCDPStatus converts a cdp.CDPStatus to the proto CDPStatus enum.
func mapCDPStatus(status cdp.CDPStatus) sessionv1.CDPStatus {
	switch status {
	case cdp.CDPStatusWaiting:
		return sessionv1.CDPStatus_CDP_STATUS_WAITING
	case cdp.CDPStatusStreaming:
		return sessionv1.CDPStatus_CDP_STATUS_STREAMING
	case cdp.CDPStatusNoBrowser:
		return sessionv1.CDPStatus_CDP_STATUS_NO_BROWSER
	case cdp.CDPStatusUnavailable:
		return sessionv1.CDPStatus_CDP_STATUS_UNAVAILABLE
	default:
		return sessionv1.CDPStatus_CDP_STATUS_UNSPECIFIED
	}
}

// toProtoSubStatusFromInfo derives the SubStatus proto enum from pre-computed status info.
// Returns SUB_STATUS_UNSPECIFIED for non-Active sessions or when no detection data is available.
// Rate limit state takes precedence over ClaudeController-detected sub-status.
func toProtoSubStatusFromInfo(basicStatus domain.Status, rateLimitState int, info statusmgr.InstanceStatusInfo) sessionv1.SubStatus {
	if basicStatus != domain.Active {
		return sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED
	}
	// Rate limit state takes precedence.
	if ratelimit.RateLimitState(rateLimitState) == ratelimit.StateWaiting {
		return sessionv1.SubStatus_SUB_STATUS_RATE_LIMITED
	}
	switch info.ClaudeStatus {
	case detection.StatusWaitingForAgent:
		return sessionv1.SubStatus_SUB_STATUS_WAITING_FOR_AGENT
	case detection.StatusCompacting:
		return sessionv1.SubStatus_SUB_STATUS_COMPACTING
	case detection.StatusProcessing, detection.StatusExecuting:
		return sessionv1.SubStatus_SUB_STATUS_PROCESSING
	case detection.StatusNeedsApproval:
		return sessionv1.SubStatus_SUB_STATUS_NEEDS_APPROVAL
	case detection.StatusInputRequired:
		return sessionv1.SubStatus_SUB_STATUS_INPUT_REQUIRED
	case detection.StatusError:
		return sessionv1.SubStatus_SUB_STATUS_ERROR
	case detection.StatusTestsFailing:
		return sessionv1.SubStatus_SUB_STATUS_TESTS_FAILING
	case detection.StatusReady:
		return sessionv1.SubStatus_SUB_STATUS_READY
	case detection.StatusIdle:
		return sessionv1.SubStatus_SUB_STATUS_IDLE
	case detection.StatusSuccess:
		return sessionv1.SubStatus_SUB_STATUS_SUCCESS
	case detection.StatusUnknown:
		// Unknown / undetected — don't show a chip
		return sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED
	}
	return sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED
}

// rateLimitStateToProto converts a ratelimit.RateLimitState to proto RateLimitState enum.
func rateLimitStateToProto(state ratelimit.RateLimitState) sessionv1.RateLimitState {
	switch state {
	case ratelimit.StateNone:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_NONE
	case ratelimit.StateWaiting:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_WAITING
	case ratelimit.StateRecovering:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_RECOVERING
	case ratelimit.StateRecovered:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_RECOVERED
	case ratelimit.StateFailed:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_FAILED
	default:
		return sessionv1.RateLimitState_RATE_LIMIT_STATE_NONE
	}
}

// StatusToProto converts a session.Status to its proto SessionStatus wire value.
// Returns an explicit error for an unrecognized status instead of silently
// falling back to UNSPECIFIED, so a future new session.Status value that isn't
// added here fails loudly (see .golangci.yml's exhaustive-linter exclusion
// comment for why this is enforced at the code level here rather than via the
// linter, which is deliberately disabled repo-wide for iota-typed switches with
// intentional default arms).
func StatusToProto(status domain.Status) (sessionv1.SessionStatus, error) {
	switch status {
	case domain.Active:
		return sessionv1.SessionStatus_SESSION_STATUS_ACTIVE, nil // wire value 1 (same as legacy RUNNING)
	case domain.Paused:
		return sessionv1.SessionStatus_SESSION_STATUS_PAUSED, nil
	case domain.Creating:
		return sessionv1.SessionStatus_SESSION_STATUS_CREATING, nil
	case domain.Stopped:
		return sessionv1.SessionStatus_SESSION_STATUS_STOPPED, nil
	case domain.Hibernated:
		return sessionv1.SessionStatus_SESSION_STATUS_HIBERNATED, nil
	case domain.Restoring:
		return sessionv1.SessionStatus_SESSION_STATUS_RESTORING, nil
	case domain.Crashed:
		return sessionv1.SessionStatus_SESSION_STATUS_CRASHED, nil
	case domain.PermanentlyFailed:
		return sessionv1.SessionStatus_SESSION_STATUS_PERMANENTLY_FAILED, nil
	case domain.Failed:
		return sessionv1.SessionStatus_SESSION_STATUS_FAILED, nil
	default:
		return sessionv1.SessionStatus_SESSION_STATUS_UNSPECIFIED, fmt.Errorf("adapters.StatusToProto: unrecognized session.Status %d", int(status))
	}
}

// statusToProto is kept for backward compatibility with callers that predate
// StatusToProto's explicit-error signature. An unrecognized status is logged
// (it should never happen — every session.Status value is handled above) and
// mapped to UNSPECIFIED rather than propagated, matching this wrapper's
// original no-error contract.
func statusToProto(status domain.Status) sessionv1.SessionStatus {
	proto, err := StatusToProto(status)
	if err != nil {
		log.Error("statusToProto: unrecognized session.Status", "status", int(status), "err", err)
		return sessionv1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	}
	return proto
}

// StatusStringToProto converts a status string (from session.Status.String()) to proto SessionStatus.
// Used when the status is stored as a string in ReviewItem rather than session.Status.
func StatusStringToProto(status string) sessionv1.SessionStatus {
	switch status {
	case "Active", "Running", "Ready": // Running/Ready are deprecated aliases
		return sessionv1.SessionStatus_SESSION_STATUS_ACTIVE
	case "Paused":
		return sessionv1.SessionStatus_SESSION_STATUS_PAUSED
	case "NeedsApproval": // deprecated — NeedsApproval is now a sub-status; sessions are Active
		return sessionv1.SessionStatus_SESSION_STATUS_ACTIVE
	case "Creating":
		return sessionv1.SessionStatus_SESSION_STATUS_CREATING
	case "Stopped":
		return sessionv1.SessionStatus_SESSION_STATUS_STOPPED
	case "Hibernated":
		return sessionv1.SessionStatus_SESSION_STATUS_HIBERNATED
	case "Crashed":
		return sessionv1.SessionStatus_SESSION_STATUS_CRASHED
	case "PermanentlyFailed":
		return sessionv1.SessionStatus_SESSION_STATUS_PERMANENTLY_FAILED
	default:
		return sessionv1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	}
}

// sessionTypeToProto converts session.SessionType to proto SessionType enum.
func sessionTypeToProto(sessionType domain.SessionType) sessionv1.SessionType {
	switch sessionType {
	case domain.SessionTypeDirectory:
		return sessionv1.SessionType_SESSION_TYPE_DIRECTORY
	case domain.SessionTypeNewWorktree:
		return sessionv1.SessionType_SESSION_TYPE_NEW_WORKTREE
	case domain.SessionTypeExistingWorktree:
		return sessionv1.SessionType_SESSION_TYPE_EXISTING_WORKTREE
	default:
		return sessionv1.SessionType_SESSION_TYPE_UNSPECIFIED
	}
}

// reviveOutcomeToProto converts session.ReviveOutcome to the proto ReviveOutcome enum.
func reviveOutcomeToProto(outcome domain.ReviveOutcome) sessionv1.ReviveOutcome {
	switch outcome {
	case domain.ReviveOutcomeResumeLive:
		return sessionv1.ReviveOutcome_REVIVE_OUTCOME_RESUME_LIVE
	case domain.ReviveOutcomeResumeRecovered:
		return sessionv1.ReviveOutcome_REVIVE_OUTCOME_RESUME_RECOVERED
	case domain.ReviveOutcomeFreshExpected:
		return sessionv1.ReviveOutcome_REVIVE_OUTCOME_FRESH_EXPECTED
	case domain.ReviveOutcomeFreshLostHistory:
		return sessionv1.ReviveOutcome_REVIVE_OUTCOME_FRESH_LOST_HISTORY
	default:
		return sessionv1.ReviveOutcome_REVIVE_OUTCOME_UNSPECIFIED
	}
}

// ProtoToStatus converts proto SessionStatus enum to session.Status.
// Legacy wire values from older clients (READY=2, NEEDS_APPROVAL=5, LOADING=3) are
// mapped to the appropriate new lifecycle states.
func ProtoToStatus(status sessionv1.SessionStatus) domain.Status {
	switch status {
	case sessionv1.SessionStatus_SESSION_STATUS_ACTIVE:
		// Also handles RUNNING(1) which shares the same integer wire value.
		return domain.Active
	case 2: // SESSION_STATUS_READY — deprecated legacy wire value → Active
		return domain.Active
	case 5: // SESSION_STATUS_NEEDS_APPROVAL — deprecated legacy wire value → Active (sub-status only now)
		return domain.Active
	case 3: // SESSION_STATUS_LOADING — deprecated legacy wire value → Creating
		return domain.Creating
	case sessionv1.SessionStatus_SESSION_STATUS_CREATING:
		return domain.Creating
	case sessionv1.SessionStatus_SESSION_STATUS_PAUSED:
		return domain.Paused
	case sessionv1.SessionStatus_SESSION_STATUS_STOPPED:
		return domain.Stopped
	case sessionv1.SessionStatus_SESSION_STATUS_HIBERNATED:
		return domain.Hibernated
	case sessionv1.SessionStatus_SESSION_STATUS_RESTORING:
		return domain.Restoring
	case sessionv1.SessionStatus_SESSION_STATUS_CRASHED:
		// Collateral fix: this case was missing before session-retry-backoff
		// touched this switch — a round-tripped CRASHED session silently fell
		// to the default: below and reopened as Creating.
		return domain.Crashed
	case sessionv1.SessionStatus_SESSION_STATUS_PERMANENTLY_FAILED:
		return domain.PermanentlyFailed
	default:
		return domain.Creating // Default to Creating for unknown statuses
	}
}

// instanceTypeToProto converts session.InstanceType to proto InstanceType enum.
func instanceTypeToProto(instanceType domain.InstanceType) sessionv1.InstanceType {
	switch instanceType {
	case domain.InstanceTypeManaged:
		return sessionv1.InstanceType_INSTANCE_TYPE_MANAGED
	case domain.InstanceTypeExternal:
		return sessionv1.InstanceType_INSTANCE_TYPE_EXTERNAL
	default:
		return sessionv1.InstanceType_INSTANCE_TYPE_UNSPECIFIED
	}
}

// checksToProto converts the itemized GitHub statusCheckRollup into proto GithubCheckItem messages.
func checksToProto(checks []domain.GitHubCheckItem) []*sessionv1.GithubCheckItem {
	out := make([]*sessionv1.GithubCheckItem, len(checks))
	for i, c := range checks {
		out[i] = &sessionv1.GithubCheckItem{Name: c.Name, Context: c.Context, State: c.State, Status: c.Status, Conclusion: c.Conclusion}
	}
	return out
}

// reviewFeedbackToProto converts the itemized GitHub PR review list into proto GithubReviewFeedback messages.
func reviewFeedbackToProto(reviews []domain.GitHubReviewItem) []*sessionv1.GithubReviewFeedback {
	out := make([]*sessionv1.GithubReviewFeedback, len(reviews))
	for i, r := range reviews {
		out[i] = &sessionv1.GithubReviewFeedback{Author: r.Author, State: r.State, Body: r.Body}
	}
	return out
}

// externalMetadataToProto converts session.ExternalInstanceMetadata to proto ExternalInstanceMetadata.
func externalMetadataToProto(metadata *domain.ExternalInstanceMetadata) *sessionv1.ExternalInstanceMetadata {
	if metadata == nil {
		return nil
	}

	return &sessionv1.ExternalInstanceMetadata{
		TmuxSocket:      metadata.TmuxSocket,
		TmuxSessionName: metadata.TmuxSessionName,
		DiscoveredAt:    timestamppb.New(metadata.DiscoveredAt),
		LastSeen:        timestamppb.New(metadata.LastSeen),
		OriginalPid:     int32(metadata.OriginalPID), //#nosec G115 -- OS PIDs are bounded well under int32 max
		MuxSocketPath:   metadata.MuxSocketPath,
		MuxEnabled:      metadata.MuxEnabled,
		SourceTerminal:  metadata.SourceTerminal,
	}
}
