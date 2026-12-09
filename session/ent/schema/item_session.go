package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// ItemSession holds the schema definition for the ItemSession entity.
type ItemSession struct {
	ent.Schema
}

// Fields of the ItemSession.
func (ItemSession) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New),
		field.String("session_uuid").
			Comment("Loose FK to Session; not an ent edge"),
		field.String("session_role").
			Comment("One of: work, triage, review"),
		field.String("conversation_uuid").
			Optional().
			Default("").
			Comment("Claude conversation UUID (transcript JSONL name). Outlives the session row so Insights can still attribute a deleted session's transcript to this item/role."),
		field.String("branch_name").
			Optional().
			Default("").
			Comment("The work session's git branch, stamped once at spawn time from the worktree it was given. Outlives the session row for the same reason conversation_uuid does: ReconcilePRPending's post-merge branch-verification guard (backlog_lifecycle_pr.go) needs a tracked branch to re-check a merged PR's head branch against, but the Session/Worktree rows it used to read that from are gone once the session ends and is deleted (see EntRepository.Delete) — this left the guard permanently unable to verify, and therefore permanently unable to auto-complete, any item whose work session had already been deleted by the time its PR merged. Empty for rows created before this field existed."),
		field.Time("started_at").
			Optional().
			Nillable(),
		field.Time("ended_at").
			Optional().
			Nillable(),
		field.String("end_reason").
			Optional().
			Default("").
			Comment("Set alongside ended_at on every session exit, any role: one of clean, crash, killed, turn_cap, idle_timeout, unknown, or a producer-specific value (pool_saturated, shutdown, parse_error, dispatch_failed, ...). A new write never leaves it blank (unknown when no cause is known; rows ended before this may be blank) and keeps the first specific reason. A failed headless (triage/review) call records classifyHeadlessCallError's bucket (\"shutdown\", \"timeout\", \"subprocess_start_error\", \"claude_not_found\", \"other\"); a successful one records clean. Lets orphan-recovery sweeps distinguish a call killed by our own graceful shutdown (retry immediately, no penalty) from a call that actually failed on its own merits (apply the normal backoff)."),
		field.String("error_detail").
			Optional().
			Default("").
			Comment("For end_reason \"other\": the Go error chain text (err.Error(), truncated to 500 runes) from classifyHeadlessCallError's catch-all, so a post-incident DB query recovers it after log rotation. Never holds raw subprocess output (that is failure_capture_path). Empty for every other end_reason and for successful sessions."),
		field.String("failure_capture_path").
			Optional().
			Default("").
			Comment("Absolute path to a durable file (see session.WriteHeadlessFailureCapture, under ~/.stapler-squad/headless-failures/) holding the size-capped raw stdout of a headless triage/review call that errored or whose result failed to parse. Set alongside end_reason on a call error, or on a successful call whose output was unparseable JSON. Exists because the log preview previously logged on parse failure is truncated to ~200 chars and the log file itself rotates out within a few hours — this file survives both, so diagnosing a failure doesn't require racing log rotation."),
		field.String("ac_snapshot").
			Optional().
			Comment("JSON []AcCriterion at spawn time"),
		field.String("pipeline_mode_snapshot").
			Default("").
			Comment("The PipelineMode slug resolved and in effect when this session first started — snapshotted so later edits to the item's live pipeline_mode don't retroactively change what this session is shown to have run. Mirrors ac_snapshot's discipline."),
		field.String("pipeline_mode_snapshot_hash").
			Default("").
			Comment("SHA-256 (hex, truncated to 16 chars) of the resolved mode's 9 raw content-template field values, concatenated in fixed order, computed at the moment this session started. Empty for the default mode (code-backed, can't drift) or an already-unresolved slug. Compared against the live mode's current hash by the \"what ran\" UI (Story 3.4.1) to detect the referenced mode's content having been edited since — the slug alone cannot detect this."),
		field.String("resolved_program").
			Optional().
			Default("").
			Comment("The program actually used for this stage's execution, resolved via PipelineEngine.ExecutorFor at spawn time. Empty means the pool/session default program (typically Claude) was used. Independent of pipeline_mode_snapshot_hash, which covers only the 9 content-template fields, not execution config — see executor_snapshot_hash."),
		field.String("resolved_model").
			Optional().
			Default("").
			Comment("The model actually used for this stage's execution (post-ResolveModel family-alias resolution), resolved via PipelineEngine.ExecutorFor at spawn time. Empty means the program's default model was used."),
		field.String("executor_snapshot_hash").
			Optional().
			Default("").
			Comment("SHA-256 (hex, truncated to 16 chars) of ComputeExecutorHash(program, model) for the raw, pre-ResolveModel (program, model) pair this stage was configured with at spawn time — see ComputeExecutorHash's doc comment for why the pre-resolution pair is mandatory. Independent of pipeline_mode_snapshot_hash (content only). Lets a \"what ran\" UI detect a PipelineMode's executor config having changed since a given session started."),
		field.String("configured_program").
			Optional().
			Default("").
			Comment("The program this stage was actually configured for (e.g. \"gemini\"), before any call-time availability fallback. Empty unless resolveHeadlessCaller fell back to a different program than configured — see executor_fallback_reason."),
		field.String("executor_fallback_reason").
			Optional().
			Default("").
			Comment("Non-empty only when resolveHeadlessCaller fell back away from configured_program at call time, e.g. \"gemini_unavailable\" or \"unsupported_program\". Empty means the configured program (if any) ran as configured, with no substitution."),
		field.Bool("cost_priced").
			Default(true).
			Comment("False when the most recent cost-contributing headless call could not produce a trustworthy dollar figure (e.g. an unpriced Gemini model family) — see headless.CostSink's priced signal. Default true so pre-existing Claude-only rows read as priced, matching their actual (always-priced) history."),
		field.String("triage_result").
			Optional().
			Comment("JSON triage suggestions"),
		field.String("diagnose_result").
			Optional().
			Comment("JSON {outcome,summary,filed_item_id,diagnosed_at} written by submit_diagnosis_result for a session_role=diagnose row, so the UI need not parse the activity-note text. Empty for older diagnose rows and every other role."),
		field.String("verification_notes").
			Optional().
			Comment("Freeform verification evidence reported via request_review (commands run, manual checks performed) — not visible in the diff"),
		field.String("base_commit_sha").
			Optional().
			Default("").
			Comment("The worktree's pre-work HEAD SHA, captured once when this session spawns. This is the BASE of the review gate's base..HEAD diff — by construction always an ancestor of main. It is NOT evidence of anything having shipped: any \"is this session's work on main?\" check must read last_commit_sha (live-refreshed), never this. Splitting the two is the fix for BUG-047's collateral damage, where the spawn-time base SHA was written into last_commit_sha and made IsCommitOnMain trivially true, causing closeIfSupersededByMain to close a real, unmerged PR as \"superseded\"."),
		field.Bool("diff_truncated").
			Default(false).
			Comment("Set at review-session spawn: true when the diff handed to the reviewer was truncated to fit the context budget. Copied onto the review verdict by submit_review_verdict."),
		field.String("last_commit_sha").
			Optional().
			Comment("The work session's CURRENT tip commit, re-read from the session's worktree HEAD on every reconciliation tick by refreshWorkSessionGitActivity (session/backlog_lifecycle.go) for as long as the session is active. Safe to treat as \"the latest commit this session authored\". For the pre-work baseline, use base_commit_sha."),
		field.Time("last_commit_at").
			Optional().
			Nillable(),
		field.String("last_commit_message").
			Optional(),
		field.Int("commit_count_since_spawn").
			Default(0).
			Comment("Number of commits reachable from last_commit_sha but not from base_commit_sha, recomputed alongside last_commit_sha on each refresh tick."),
		field.Time("last_file_touch_at").
			Optional().
			Nillable(),
		field.Time("last_progress_at").
			Optional().
			Nillable(),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Float("estimated_cost_usd").
			Default(0).
			Optional().
			Comment("Cost in USD; populated for headless sessions from claude -p output"),
		field.String("claimant_host_id").
			Optional().
			Default("").
			Comment("Identifies the physical stapler-squad process/host that claimed this item (SpawnSessionFromItem) or attached this session (AttachSessionToItem, using the attaching process's own identity). A random UUID generated once and persisted via Config.GetOrCreateClaimantHostID, stable across restarts of the same process/config dir. Not STAPLER_SQUAD_INSTANCE (namespaces state on one machine) and not session/contexts.go's CloudContext.InstanceID (a cloud provider instance id, unpopulated locally). Purely descriptive; empty for rows created before this field existed."),
		field.Time("diagnose_nudge_attempted_at").
			Optional().
			Nillable().
			Comment("Set exactly once, atomically (EntRepository.ClaimDiagnoseNudgeAttempt's WHERE diagnose_nudge_attempted_at IS NULL), the moment a session_role=diagnose ItemSession's dispatched agent first attempts a diagnose_nudge_session write. Independent of the item-level diagnose_nudge_count/diagnose_next_eligible_at cap on BacklogStuckState (session/diagnose_nudge.go) — that bounds total nudges per item across many dispatches, this stops a SINGLE dispatch from writing twice if its own LLM retries after an ambiguous MCP tool response. Always empty for every other session_role."),
	}
}

// Edges of the ItemSession.
func (ItemSession) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("backlog_item", BacklogItem.Type).
			Ref("item_sessions").
			Unique().
			Required(),
		edge.To("review_verdict", ReviewVerdict.Type).
			Unique(),
	}
}

// Indexes of the ItemSession.
func (ItemSession) Indexes() []ent.Index {
	return []ent.Index{
		// CRITICAL: O(1) lookup on every EventExited hook
		index.Fields("session_uuid"),
		index.Fields("conversation_uuid"),
		// Composite index for "all sessions for an item ordered by time" queries.
		index.Fields("created_at").Edges("backlog_item"),
		// Leading-column lookup by item: the composite above leads with created_at, so
		// "WHERE backlog_item_item_sessions = ?" (ListItemSessions, ListBacklogItems'
		// correlated subqueries, FK checks on item delete) cannot seek into it and
		// scanned all of item_sessions.
		index.Edges("backlog_item"),
	}
}
