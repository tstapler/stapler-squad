package fields

import (
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// Data is the exported part of a session's state. The owning Instance guards it with its mutex
// and publishes every change through its snapshot; this package holds the values, not the locking.
type Data struct {
	// ID is the stable, immutable identifier for this instance.
	// Set once at creation; never changes even if Title is renamed.
	// Falls back to Title when empty for backward compatibility.
	ID string

	// Title is the title of the instance.
	Title string

	// UUID is a stable unique identifier for this instance, generated at creation time.
	// Unlike Title, UUID does not change when the session is renamed.
	UUID string

	// Path is the path to the workspace repository root.
	Path string

	// WorkingDir is the directory within the repository to start in.
	WorkingDir string

	// Branch is the branch of the instance.
	Branch string

	// CreationWarning is a one-time, non-fatal signal set during
	// setupFirstTimeWorktree (SessionTypeNewWorktree) when the source repo's
	// ambient checked-out HEAD diverged from the resolved default branch the
	// new worktree actually branched from — see gitwt.Provision.
	// Surfaced to MCP callers via instanceToDetail rather than logged only,
	// per this bug's AC1. Never cleared or updated again after creation, so
	// no actor setter is needed for it the way GetPath()'s doc comment
	// requires for fields background goroutines can mutate later.
	CreationWarning string

	// Status is the status of the instance.
	Status domain.Status

	// Program is the program to run in the instance.
	Program string

	// AltScreenActive reports whether the pane's PTY output stream is
	// currently in the alternate screen buffer (DECSET 1049), per the last
	// chunk observed by altScreenTracker. Written under mu by
	// record.StoreAltScreenActive; read only via GetAltScreenActive's
	// Snapshot() path -- see .claude/rules/instance-lock-free-reads.md.
	AltScreenActive bool

	// AltScreenBootstrapped distinguishes "confirmed not in alt screen" from
	// "never checked" -- AltScreenActive's zero value is false either way, so
	// without this a session that's genuinely not in alt screen would fail
	// altScreenActiveForSnapshot's fast path forever and re-run
	// IsAlternateScreenActiveBootstrap's real tmux query on every connect and
	// resize. Set alongside AltScreenActive by record.StoreAltScreenActive.
	AltScreenBootstrapped bool

	// Height is the height of the instance.
	Height int

	// Width is the width of the instance.
	Width int

	// CreatedAt is the time the instance was created.
	CreatedAt time.Time

	// UpdatedAt is the time the instance was last updated.
	UpdatedAt time.Time

	// AutoYes is true if the instance should automatically press enter when prompted.
	AutoYes bool

	// AutoApprove is true if the launch command should get a per-agent CLI flag
	// that skips permission/approval prompts entirely (e.g.
	// --dangerously-skip-permissions for Claude). Independent of AutoYes (see
	// its doc comment above) -- resolved via programkind.YoloFlagFor.
	AutoApprove bool

	// Prompt is passed as a CLI argument to the program at process-spawn time (buildClaudeCommand),
	// so it only takes effect on a truly fresh spawn (claudeSessionID == "", no --resume) or OneShot.
	// Use for content that must exist before the process's first turn, e.g. backlog task context.
	// See InitialPrompt for the tmux-typed alternative — the two are independent and can both be
	// set on the same instance (e.g. Omnibar sends attachments via Prompt, typed text via InitialPrompt).
	Prompt string

	// InitialPrompt, unlike Prompt, is typed into the tmux pane as simulated keystrokes once the
	// session reaches Ready state (session_driver.go) — the only delivery path that works for
	// resuming/attaching to an already-running pane, where a CLI arg can't be injected after the
	// fact. Replaces the static driverInitialPrompt when non-empty.
	InitialPrompt string

	// InitialPromptSentAt records when InitialPrompt was actually typed into the tmux pane, set
	// via SetInitialPromptSentAt and persisted to storage. runSessionDriverWithPrompt checks this
	// FIRST (before the output/JSONL heuristics in outputShowsConversationStarted) so a service
	// restart's fresh driver goroutine doesn't re-derive -- and risk getting wrong -- whether the
	// prompt was already sent, which used to re-type it into an already-completed session.
	InitialPromptSentAt time.Time

	// ExistingWorktree is an optional path to an existing worktree to reuse
	ExistingWorktree string

	// Category is used for organizing sessions into groups
	Category string

	// Note is a user-authored free-form markdown note attached to this session.
	Note string

	// IsExpanded indicates whether this session's category is expanded in the UI
	IsExpanded bool

	// SessionType determines the session workflow (directory, new_worktree, existing_worktree)
	SessionType domain.SessionType

	// CreateIfMissing: when SessionTypeDirectory, create the directory and run git init
	// if the path does not exist. Set from the request's create_if_missing field.
	// Not persisted — only relevant during initial session start.
	CreateIfMissing bool `json:"-"`

	// RequestedNewWorktree records whether the ORIGINAL wire-level CreateSession
	// request asked explicitly for SESSION_TYPE_NEW_WORKTREE, captured before any
	// legitimate remap (alias fallback, deferred-GitHub-URL, resume-forced-directory,
	// remote-target remap) runs. Feeds startLocked's invariant check that a
	// non-remote NEW_WORKTREE request always resolves to SessionTypeNewWorktree
	// by the time startLocked runs. Not persisted; same convention as CreateIfMissing.
	RequestedNewWorktree bool `json:"-"`

	// TmuxPrefix is the prefix to use for tmux session names
	TmuxPrefix string

	// TmuxTitle pins the tmux session name across renames; empty means Title.
	TmuxTitle string

	// TmuxServerSocket is the server socket name for tmux isolation (used with -L flag)
	// If empty, uses the default tmux server. For complete isolation (e.g., testing),
	// set to a unique value like "test" or "teatest_123" to create separate tmux servers.
	TmuxServerSocket string

	// Backend is a per-session ProcessManager backend override (e.g. BackendTymux),
	// threaded into NewProcessManager's ProcessManagerOptions.Backend at construction.
	// Empty ("") means "use the process-wide default" (RegisterBackendProvider's
	// global, or BackendTmux). See ProcessManagerOptions.Backend's doc comment for
	// precedence. Can also change post-construction via Restart's migration path;
	// read it via Snapshot(), not this raw field.
	Backend domain.ProcessManagerBackend `json:"backend,omitempty"`

	// Tags are multi-valued labels for flexible session organization
	// Sessions can have multiple tags and appear in multiple groups simultaneously
	// Examples: ["frontend", "urgent", "client-work"]
	Tags []string

	// RuleTagProvenance maps a tag value to the TaggingRule.ID (or the "llm"
	// sentinel, llmSentinelRuleID) that most recently applied it (ADR-002).
	// Absence of a tag here means it is user-owned and is never auto-retracted
	// by reclassifyTagsLocked. Guarded by i.mu, same as Tags.
	RuleTagProvenance map[string]string

	// SuppressedRuleTags records tags the user explicitly removed while they
	// carried rule provenance (ADR-002). The fixpoint/LLM apply paths
	// (tagging.FilterSuppressed) never re-add a tag present here until the user
	// re-adds it explicitly via AddTag/SetTags, which clears its entry.
	// Guarded by i.mu, same as Tags.
	SuppressedRuleTags map[string]bool

	// AutonomousMode enables autonomous Earpiece mode (crew autonomy).
	// When true, the Fixer will inject correction prompts without user confirmation.
	// When false (default), the session runs in supervised mode.
	AutonomousMode bool `json:"autonomous_mode,omitempty"`

	// AutonomousTurn is the current turn during an active autonomous run.
	AutonomousTurn int32 `json:"autonomous_turn,omitempty"`

	// AutonomousMaxTurns is the configured max turns for the current run.
	AutonomousMaxTurns int32 `json:"autonomous_max_turns,omitempty"`

	// AutonomousOutcome is the result of the last autonomous run: "", "done", or "stuck".
	AutonomousOutcome string `json:"autonomous_outcome,omitempty"`

	// AutonomousStopReason is why the last autonomous run ended. In-memory only
	// (not persisted, not on the wire); written through the actor setters.
	AutonomousStopReason domain.StopReason `json:"-"`

	// GitHub integration fields for PR/URL-based session creation
	// GitHubPRNumber is the PR number if this session was created from a PR URL
	GitHubPRNumber int `json:"github_pr_number,omitempty"`

	// GitHubPRURL is the full URL to the PR on GitHub
	GitHubPRURL string `json:"github_pr_url,omitempty"`

	// GitHubOwner is the repository owner (user or organization)
	GitHubOwner string `json:"github_owner,omitempty"`

	// GitHubRepo is the repository name
	GitHubRepo string `json:"github_repo,omitempty"`

	// GitHubHost is the GitHub Enterprise host that owns GitHubOwner/GitHubRepo,
	// or "" for github.com. Needed to poll/link the right PR for GHE sessions —
	// see session/repopath's ParseGitHubRemoteURL and github.RepoRef.Host().
	GitHubHost string `json:"github_host,omitempty"`

	// GitHubSourceRef is the original URL or reference used to create this session
	GitHubSourceRef string `json:"github_source_ref,omitempty"`

	// ClonedRepoPath is the path where we cloned the repo (if cloned)
	ClonedRepoPath string `json:"cloned_repo_path,omitempty"`

	// MainRepoPath is the path to the main repository when Path is a worktree
	// Detected automatically via `git rev-parse --git-common-dir`
	MainRepoPath string `json:"main_repo_path,omitempty"`

	// IsWorktree indicates whether Path is a git worktree (not the main repo)
	IsWorktree bool `json:"is_worktree,omitempty"`

	// GitHubIsFork is true when the remote repo is a fork (PR lookup uses upstream)
	GitHubIsFork bool `json:"github_is_fork,omitempty"`

	// PR status fields — populated by PRStatusPoller; not set on session creation
	// GitHubPRState is the PR lifecycle state: "open", "closed", "merged"
	GitHubPRState string `json:"github_pr_state,omitempty"`

	// GitHubPRIsDraft is true when the PR is in draft mode
	GitHubPRIsDraft bool `json:"github_pr_is_draft,omitempty"`

	// GitHubPRPriority is the derived priority: blocking/ready/pending/draft/complete/no_pr
	GitHubPRPriority string `json:"github_pr_priority,omitempty"`

	// GitHubApprovedCount is the count of current non-dismissed APPROVED reviews
	GitHubApprovedCount int `json:"github_approved_count,omitempty"`

	// GitHubChangesReqCount is the count of current non-dismissed CHANGES_REQUESTED reviews
	GitHubChangesReqCount int `json:"github_changes_req_count,omitempty"`

	// GitHubCheckConclusion is the CI rollup: success/failure/pending/action_required/neutral/""
	GitHubCheckConclusion string `json:"github_check_conclusion,omitempty"`

	// GitHubChecks is the itemized statusCheckRollup from the last successful poll.
	GitHubChecks []domain.GitHubCheckItem `json:"github_checks,omitempty"`

	// GitHubReviewFeedback is the itemized review list (author/state/body) from the
	// last successful poll.
	GitHubReviewFeedback []domain.GitHubReviewItem `json:"github_review_feedback,omitempty"`

	// GitHubMergeable mirrors PRInfo.Mergeable: "mergeable"/"conflicting"/"unknown".
	GitHubMergeable string `json:"github_mergeable,omitempty"`

	// GitHubPRStatusTerminal is true when the PR is merged/closed and polling should stop
	GitHubPRStatusTerminal bool `json:"github_pr_status_terminal,omitempty"`

	// PRs, LegacyPRUnrepresented and HasPRLinks back Snapshot().GitHub.PRs and its
	// siblings. Written only by the PR setters (record/prs.go) and load
	// hydration; never serialized from here (links live in their own table).
	PRs []domain.PRView `json:"-"`

	LegacyPRUnrepresented bool `json:"-"`

	HasPRLinks bool `json:"-"`

	// LastPRStatusCheck is when the PR status was last successfully fetched
	LastPRStatusCheck time.Time `json:"last_pr_status_check,omitempty"`

	Checkpoints domain.CheckpointList

	ActiveCheckpoint string

	ForkedFromID string

	// RestartedFromSessionID is the ID of the source session this session was
	// restarted from (CreateSessionRequest.restart_from_session_id), empty for
	// normally-created sessions. Distinct from ForkedFromID, which records
	// checkpoint-based forking -- this lineage comes from Story 2.3.1's
	// restart-from-session-id flow (CreateSession's restart-source resolution
	// block in server/services/session_service.go).
	RestartedFromSessionID string

	// OneShot runs claude in -p mode; the session exits after the task completes.
	OneShot bool

	// Hidden excludes this session from the default session list and review queue.
	// Set true for system/background sessions (triage, validation) that should not
	// appear in the user-facing session viewer.
	Hidden bool

	// Pinned surfaces the session in the dedicated Pinned section of the list.
	// Cleared automatically on archive (see record.SetArchivedAtLocked).
	Pinned bool

	// ProjectID is the optional project this session belongs to.
	ProjectID string

	// HistoryFilePath is the path to the Claude conversation JSONL history file.
	// Set by HistoryLinker when it correlates this session to an open JSONL file.
	HistoryFilePath string

	// EverHadConversationHistory is true once a conversation UUID has ever been
	// captured for this instance; reset to false only by ClearConversationState().
	// Guarded by the conversation lock, same lock order as HistoryFilePath.
	EverHadConversationHistory bool

	// LastReviveOutcome records the outcome of the most recent start/cold-restore
	// decision. Guarded by the conversation lock, same lock order as HistoryFilePath.
	LastReviveOutcome domain.ReviveOutcome

	// MCPServerURL is the URL of the stapler-squad HTTP MCP endpoint, passed
	// as --mcp-config to claude on session start. A one-shot value resolved
	// at construction time; buildClaudeCommand prefers mcpServerURLProvider
	// and only falls back to this field (via GetMCPServerURL) when no
	// provider is wired or the provider itself resolves empty.
	MCPServerURL string `json:"mcp_server_url,omitempty"`

	// AppendSystemPrompt, when non-empty and the program is claude, passes
	// --append-system-prompt to inject extra instructions into the system prompt
	// without modifying any file on disk. Survives context compaction.
	AppendSystemPrompt string `json:"append_system_prompt,omitempty"`

	// AllowedTools, when non-empty, passes --allowedTools to claude to pre-approve
	// specific tool calls without requiring interactive permission prompts.
	// Format: "Bash,Read,Edit" or "Bash(git commit *),Read".
	AllowedTools string `json:"allowed_tools,omitempty"`

	// PermissionMode, when non-empty, passes --permission-mode to claude.
	// Values: "default", "acceptEdits", "bypassPermissions", "auto".
	PermissionMode string `json:"permission_mode,omitempty"`

	// CreationProgress holds a human-readable progress message during Creating state.
	// Set by the async creation goroutine; cleared once the session becomes Active.
	// Not persisted to the database — only meaningful in-memory during startup.
	CreationProgress string `json:"-"`

	// LaunchCommand is the full command passed to tmux on session start, including
	// any injected flags (--resume, --mcp-config, -y, initial prompt). Set once on
	// first start and updated on restart. Empty for external (mux-discovered) sessions.
	LaunchCommand string `json:"launch_command,omitempty"`

	// RateLimitAutoResume controls whether the rate-limit manager will automatically
	// send recovery input when a rate limit expires. Persisted so the setting survives
	// server restarts. Defaults to true (enabled) when zero value.
	RateLimitAutoResume *bool `json:"rate_limit_auto_resume,omitempty"`

	// PauseReason records why this session was paused. Use PauseReason* constants.
	// Empty when session has never been paused.
	PauseReason string `json:"pause_reason,omitempty"`

	// ExitReason records why this session's pane exited when Status == Crashed
	// (e.g. "signal SIGKILL (exit code 137)"). Empty otherwise. Set by
	// SessionHealthChecker when it detects a dead pane (session/autonomous/health.go).
	ExitReason string `json:"exit_reason,omitempty"`

	// WorkflowID is the UUID of the Workflow that spawned this session.
	// Empty for manually-created sessions.
	WorkflowID string `json:"workflow_id,omitempty"`

	// EnvVars are session-level environment variables injected at tmux session creation.
	EnvVars map[string]string `json:"env_vars,omitempty"`

	// CLIFlags are additional CLI flags appended to the program launch command.
	CLIFlags string `json:"cli_flags,omitempty"`

	// ExtraArgs are additional argv elements appended verbatim (never whitespace-split) after
	// CLIFlags at launch time. Populated by a selected launcher preset's argv[1:]; see
	// buildLaunchCommand in instance_tmux.go for the shell-quoting boundary.
	ExtraArgs []string `json:"extra_args,omitempty"`

	// ArchivedAt is set when the session is archived. Nil means not archived.
	ArchivedAt *time.Time `json:"archived_at,omitempty"`

	// ReviewState holds all review queue and terminal activity timestamps.
	// Fields are embedded (promoted) so external code can still access inst.LastViewed etc.
	// Protected by mu (via sendSyncErr / Snapshot).
	domain.ReviewState

	// RetryState holds the automated crash/stall retry lifecycle (attempt
	// count, resolved max, last failure reason, pending-retry timestamp,
	// history) for the configurable retry policy (session-retry-backoff).
	// Fields are embedded (promoted) so callers can access inst.RetryAttempt
	// etc. directly, mirroring ReviewState. Protected by mu.
	domain.RetryState

	// Instance type and management metadata
	// InstanceType indicates whether this is a squad-managed or external instance
	InstanceType domain.InstanceType

	// IsManaged is true if this is a squad-managed session (backward compatible helper)
	IsManaged bool

	// ExternalMetadata contains additional information for externally discovered instances
	ExternalMetadata *domain.ExternalInstanceMetadata

	// Permissions defines what operations are allowed on this instance
	Permissions domain.InstancePermissions

	// LastMeaningfulChangeAt advances only via touchLocked (see session_activity.go).
	LastMeaningfulChangeAt time.Time

	// TurnEnded is the latest agent turn-end fact (zero until one is recorded).
	TurnEnded domain.TurnEnded

	// Artifacts holds structured artifacts extracted from the session's JSONL history.
	// Populated asynchronously by ArtifactExtractor. Protected by mu.
	Artifacts *domain.SessionArtifactsBlob

	// ContextHealth is the latest transcript-derived verdict, pushed by the
	// server's TokenStore subscriber. Zero value is HealthUnknown. Protected by mu.
	ContextHealth domain.ContextHealthVerdict
}
