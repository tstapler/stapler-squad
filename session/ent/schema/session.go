package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Session holds the schema definition for the Session entity.
type Session struct {
	ent.Schema
}

// Fields of the Session.
func (Session) Fields() []ent.Field {
	return []ent.Field{
		field.String("title").
			Unique().
			NotEmpty(),
		// uuid is a stable identifier assigned at creation time and persisted across restarts.
		// Optional with empty-string default so existing rows (which have no uuid) migrate safely.
		field.String("uuid").
			Optional().
			Default(""),
		field.String("path").
			NotEmpty(),
		field.String("working_dir").
			Optional(),
		field.String("branch").
			Optional(),
		field.Int("status").
			Comment("Session status: Running, Paused, etc."),
		field.Int("height").
			Optional(),
		field.Int("width").
			Optional(),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
		field.Bool("auto_yes").
			Default(false),
		field.Bool("auto_approve").
			Default(false).
			Comment("Independent of auto_yes: injects a per-agent CLI flag (--dangerously-skip-permissions for Claude, --yes-always for Aider) that skips permission prompts entirely. See auto_yes for the separate TapEnter/daemon keystroke mechanism."),
		field.Bool("autonomous_mode").
			Default(false).
			Comment("Crew autonomy mode — when true, the Fixer injects correction prompts without user confirmation."),
		field.String("prompt").
			Optional(),
		field.String("program").
			NotEmpty(),
		field.String("existing_worktree").
			Optional(),
		field.String("category").
			Optional(),
		field.Bool("is_expanded").
			Default(true),
		field.String("session_type").
			Optional(),
		field.String("tmux_prefix").
			Optional(),
		// tmux_title is the title the live tmux session was named after, set when a
		// rename leaves it behind. Empty means the current title.
		field.String("tmux_title").
			Optional(),
		field.String("backend").
			Optional().
			Default("").
			Comment("Per-session ProcessManager backend pin (e.g. \"tymux\"); empty means no pin, falls through to the process-wide default."),
		field.String("tymux_session_id").
			Optional().
			Default("").
			Comment("tymuxd session id owned by this Instance; restore adopts it before any name match. Empty for old records."),
		field.Time("last_terminal_update").
			Optional().
			Nillable(),
		field.Time("last_meaningful_output").
			Optional().
			Nillable(),
		field.String("last_output_signature").
			Optional(),
		field.Time("last_added_to_queue").
			Optional().
			Nillable(),
		field.Time("last_viewed").
			Optional().
			Nillable(),
		field.Time("last_acknowledged").
			Optional().
			Nillable(),
		field.String("pi_session_id").
			Optional().
			Default("").
			Comment("pi coding-agent session id, passed as --session to resume. Empty for non-pi sessions."),
		field.Time("pi_last_attached").
			Optional().
			Nillable(),
		field.String("mcp_server_url").
			Optional(),
		field.String("initial_prompt").
			Optional().
			Comment("Prompt typed into the session terminal once the session reaches Ready state."),
		field.Time("initial_prompt_sent_at").
			Optional().
			Nillable().
			Comment("When InitialPrompt was actually typed into the terminal. Persisted so a service restart's fresh driver goroutine doesn't re-derive (and get wrong) whether it was already sent via fragile terminal-output/JSONL heuristics -- see outputShowsConversationStarted's doc comment."),
		field.Bool("one_shot").
			Default(false).
			Comment("When true, runs claude in -p mode; session exits after task completes."),
		field.String("conversation_cleared_uuid").
			Optional().
			Comment("Claude conversation the user last cleared; it must not be resumed or re-adopted."),
		field.Time("conversation_cleared_at").
			Optional().
			Nillable(),
		// Review-queue interaction state — persisted so these survive restarts.
		field.Time("last_user_response").
			Optional().
			Nillable(),
		field.Time("processing_grace_until").
			Optional().
			Nillable(),
		field.Time("last_prompt_detected").
			Optional().
			Nillable(),
		field.String("last_prompt_signature").
			Optional(),
		field.Bool("hidden").
			Default(false).
			Comment("When true, session is excluded from the default session list and review queue."),
		field.Bool("pinned").
			Default(false).
			Comment("When true, session surfaces in the dedicated Pinned section. Cleared automatically on archive."),
		field.String("pause_reason").
			Optional().
			Comment("Reason the session was paused: manual, auto:inactivity, auto:session_limit, auto:resource. Empty when never paused."),
		field.String("exit_reason").
			Optional().
			Comment("Reason the session's pane crashed (status == Crashed), e.g. 'signal SIGKILL (exit code 137)'. Empty when the session has never crashed."),
		field.String("remote_name").
			Optional().
			Comment("Saved remote (config.RemoteConfig.Name) hosting this session's tmux and worktree. Empty for a local session. Additive: absent on rows written before remote sessions persisted their target."),
		field.String("workflow_id").
			Optional().
			Comment("UUID of the Workflow that spawned this session, if any."),
		field.Time("archived_at").
			Optional().
			Nillable().
			Comment("Set when the session is archived; nil = not archived."),
		field.String("github_pr_url").
			Optional().
			Comment("Full URL to the GitHub PR associated with this session (e.g. https://github.com/owner/repo/pull/123)."),
		field.Int("github_pr_number").
			Optional().
			Default(0).
			Comment("GitHub PR number discovered by PRStatusPoller or extracted from push output. 0 = not yet discovered."),
		field.Bool("github_pr_status_terminal").
			Optional().
			Default(false).
			Comment("True once PRStatusPoller observes the PR merged/closed; polling then stops. Persisted so SessionRetentionSweeper's PR-safety check survives a restart instead of resetting to false and blocking deletion forever (session-retention-cleanup)."),
		field.String("github_owner").
			Optional().
			Comment("GitHub repository owner (user or org) associated with this session."),
		field.String("github_repo").
			Optional().
			Comment("GitHub repository name associated with this session."),
		field.String("github_host").
			Optional().
			Comment("GitHub Enterprise host owning github_owner/github_repo, or empty for github.com."),
		field.String("github_source_ref").
			Optional().
			Comment("GitHub URL or shorthand the session was created from, without query or credentials."),
		field.String("cloned_repo_path").
			Optional().
			Comment("Local clone of github_source_ref; empty while that URL has never resolved, so a creation retry resolves it again."),
		field.String("session_artifacts").
			Optional().
			Default("").
			Comment("JSON-encoded SessionArtifactsBlob: PRURLs, CommitSHAs, ExternalURLs, scan offset."),
		field.Text("note").
			Optional().
			Default("").
			MaxLen(10000).
			Comment("User-authored free-form markdown note attached to this session. Capped at 10,000 bytes — see session.MaxNoteLength cross-reference in session/instance.go."),
		field.Time("creation_progress_updated_at").
			Optional().
			Nillable().
			Comment("Last time the async creation pipeline's progress message was updated (session.Instance.creationProgressUpdatedAt). Lets the Stale-Creation Sweeper (Epic 4.1) judge a Creating row's actual progress after a restart, not just its Creating-onset time."),
		field.Uint64("creation_epoch").
			Optional().
			Default(0).
			Comment("Fencing counter bumped exactly once per cancel/retry of the async creation pipeline (session.Instance.creationEpoch, Epic 1.2/ADR-002). UpdateInstanceIfEpoch conditions its UPDATE on this column so a stale background writer can never win a terminal status transition."),
		field.String("failure_reason").
			Optional().
			Default("").
			Comment("Human-readable reason the async creation pipeline failed (session.Instance.failureReason, Epic 1.2). Meaningful only when status == Failed."),
		field.JSON("rule_tag_provenance", map[string]string{}).
			Optional().
			Default(map[string]string{}).
			Comment("session.Instance.RuleTagProvenance: tag value -> the TaggingRule.ID (or the \"llm\" sentinel) that most recently applied it (ADR-002)."),
		field.JSON("suppressed_rule_tags", []string{}).
			Optional().
			Default([]string{}).
			Comment("session.Instance.SuppressedRuleTags, persisted as a []string set (converted to/from map[string]bool in Go): tags a user explicitly removed while they had rule provenance (ADR-002)."),
	}
}

// Edges of the Session.
func (Session) Edges() []ent.Edge {
	return []ent.Edge{
		// One-to-one relationship with Worktree
		edge.To("worktree", Worktree.Type).
			Unique(),

		// One-to-one relationship with DiffStats
		edge.To("diff_stats", DiffStats.Type).
			Unique(),

		// Many-to-many relationship with Tags
		edge.To("tags", Tag.Type),

		// One-to-one relationship with ClaudeSession
		edge.To("claude_session", ClaudeSession.Type).
			Unique(),

		// Many-to-one relationship with Project (nullable FK)
		edge.From("project", Project.Type).
			Ref("sessions").
			Unique(),

		// Back-reference from BacklogItem many-to-many
		edge.From("backlog_items", BacklogItem.Type).
			Ref("sessions"),

		// One-to-many relationship with Shell (custom shell tabs)
		edge.To("shells", Shell.Type),
	}
}

// Indexes of the Session.
func (Session) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("title"),
		index.Fields("uuid"),
		index.Fields("status"),
		index.Fields("category"),
		index.Fields("last_meaningful_output"),
		index.Fields("last_acknowledged"),
		index.Fields("created_at"),
		index.Fields("workflow_id"),
		index.Fields("archived_at"),
	}
}
