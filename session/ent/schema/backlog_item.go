package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// BacklogItem holds the schema definition for the BacklogItem entity.
type BacklogItem struct {
	ent.Schema
}

// Fields of the BacklogItem.
func (BacklogItem) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New),
		field.String("title").
			NotEmpty(),
		field.String("description").
			Optional(),
		field.String("acceptance_criteria").
			Optional().
			Comment("JSON []AcCriterion"),
		field.Int("priority").
			Default(3).
			Min(1).
			Max(5),
		field.String("status").
			Default("idea"),
		field.String("repo_path").
			Optional(),
		field.String("base_branch").
			Optional().
			Comment("Explicit opt-in override for the branch new worktrees (triage's isolated worktree, and the eventual work session) fork from. Empty means the default: origin's default branch tip (see git.ResolveWorktreeBaseCommit), NOT repo_path's own ambient HEAD — an agent's own in-progress worktree must never become the implicit base just because it filed the item."),
		field.Bool("skip_review_gate").
			Default(false),
		field.Bool("skip_planning").
			Default(false),
		field.Bool("auto_spawn_session").
			Default(false).
			Comment("When true, a work session is spawned automatically once the item reaches ready — no manual 'Spawn Session' click required."),
		field.Bool("auto_create_pr").
			Default(false).
			Comment("When true, a PR is created automatically (via the same one-shot prompt the manual Review Queue 'Create PR' button uses) once a work session for this item reaches TASK_COMPLETE — no manual click required."),
		field.Bool("auto_approve_plan").
			Default(false).
			Comment("When true, a plan produced by TriggerTriage is approved automatically (PlanApproved set true) once its artifacts exist on disk — no manual 'Approve Plan' click required. See ApprovePlan's precondition, mirrored at the auto-approve call site in TriggerTriage."),
		field.String("pipeline_mode").
			Default("").
			Comment("Slug of the PipelineMode this item uses to drive triage/work/review content. Empty string means the built-in default (today's fixed hardcoded pipeline)."),
		field.String("category").
			Default("").
			Comment("Coarse classification (bugfix/feature/chore/refactor) used by the frontend to pre-fill sane automation-toggle defaults at creation time. Empty string means uncategorized (today's behavior, preserved exactly). See session.IsValidBacklogCategory for the validated enum."),
		field.Bool("plan_approved").
			Default(false),
		field.Time("plan_approved_at").
			Optional().
			Nillable(),
		field.Time("queued_at").
			Optional().
			Nillable().
			Comment("Set when a fresh spawn hits the concurrency cap and the item is queued instead of rejected. Drives FIFO dequeue ordering."),
		field.Bool("queued_autonomous").
			Default(false).
			Comment("Preserves the Autonomous flag from the spawn request that got queued, so dequeue replays it faithfully."),
		field.String("plan_artifacts_path").
			Optional(),
		field.String("plan_rejection_reason").
			Optional().
			Comment("Free-text reason from the most recent RejectPlan call. Cleared on ApprovePlan, on the next TriggerTriage completion, and on backward transition to idea/refining. See project_plans/plan-approval-ux/decisions/ADR-001."),
		field.Time("plan_rejected_at").
			Optional().
			Nillable(),
		field.String("user_modified_fields").
			Optional().
			Comment("JSON set of field names modified by the user"),
		field.String("notes").
			Optional(),
		field.String("external_id").
			Optional(),
		field.String("external_url").
			Optional(),
		field.Strings("labels").
			Optional(),
		field.Time("user_modified_status_at").
			Optional().
			Nillable(),
		field.Time("archived_at").
			Optional().
			Nillable(),
		field.String("pr_url").
			Optional(),
		field.Int("pr_number").
			Optional().
			Default(0),
		field.String("shipped_check_conclusion").
			Optional().
			Comment("Durable GitHub CI-conclusion snapshot captured at ship time — genuine GitHub CI-conclusion values only, never a capture-failure sentinel. See shipped_snapshot_capture_failed."),
		field.Int("shipped_approved_count").
			Optional().
			Default(0).
			Comment("Durable review-approval-count snapshot captured at ship time."),
		field.Int("shipped_changes_req_count").
			Optional().
			Default(0).
			Comment("Durable \"changes requested\" review-count snapshot captured at ship time."),
		field.Time("shipped_snapshot_at").
			Optional().
			Nillable().
			Comment("Timestamp the durable ship snapshot was captured at."),
		field.Time("pr_feedback_addressed_at").
			Optional().
			Nillable().
			Comment("Per-item high-water mark: the newest substantive PR review-feedback timestamp a fix session has already been dispatched to address. GitHub never clears COMMENTED reviews/comments on push, so this watermark is what stops already-addressed feedback from re-triggering a fix session on every ReconcilePRPending tick."),
		field.Time("github_synced_issue_updated_at").
			Optional().
			Nillable().
			Comment("Per-item high-water mark: the GitHub issue updated_at value most recently synced from GitHub into this item. Stops a forward-sync write from GitHub from being re-observed and re-synced back to GitHub on the next poll (loop prevention)."),
		field.String("claiming_host_id").
			Optional().
			Comment("HostID of the host that created this item from an external issue (non-empty external_url); empty for locally-created items."),
		field.String("github_last_progress_comment_status").
			Optional().
			Comment("Last item status for which a GitHub progress comment was posted; stops a re-entered status from commenting twice."),
		field.String("workflow_suggestions").
			Optional().
			Comment("JSON []WorkflowSuggestion posted by a diagnose session's suggest_workflow_action; dismissed entries stay with dismissed=true."),
		field.String("shipped_file_stats").
			Optional().
			Comment("JSON []ShippedFileStat{Path,Status,Additions,Deletions} — per-file diff stats captured at ship time"),
		field.Bool("shipped_snapshot_capture_failed").
			Optional().
			Default(false).
			Comment("true when CaptureShipSnapshot's GitHub fetch or file-stats computation failed — distinct from shipped_check_conclusion, which holds only genuine CI-conclusion values"),
		field.Int("rework_cap_override").
			Optional().
			Nillable().
			Comment("Per-item override for the auto-rework cap (MaxAutoReworkIterationsOrDefault). Nil = use the global default. 0 = unlimited for this item. >0 = this item's own cap, replacing (not adding to) the global value."),
		field.Float("cost_budget_threshold_usd").
			Optional().
			Nillable().
			Comment("Per-item soft-budget-warning threshold in USD. Nil = no threshold configured, no warning ever fires for this item. Mirrors rework_cap_override's single-pointer-presence convention."),
		field.UUID("next_workflow_id", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("webhook-triggers pipeline chaining (FR10/AC5): the Workflow to fire when this item reaches BacklogStatusDone. Set at chain-configuration time, not computed reactively at completion."),
		field.Bool("chain_fired").
			Default(false).
			Comment("webhook-triggers pipeline chaining: true once the NextWorkflowID chain-fire has been attempted to a terminal outcome (fired, depth-capped, or expired) — never retried again once true. Crash-consistency marker: TriggerChainReconciler scans for status=done AND next_workflow_id != nil AND chain_fired=false."),
		field.Time("chained_at").
			Optional().
			Nillable().
			Comment("webhook-triggers pipeline chaining: set atomically with the terminal status transition (same UPDATE as the done transition) when NextWorkflowID is already configured — the eligibility timestamp TriggerChainReconciler's maxChainWaitDuration ceiling measures age against, independent of whether/when the fire itself later succeeds."),
		field.Int("triggered_by_chain_depth").
			Default(0).
			Comment("webhook-triggers pipeline chaining (Epic 6.3): how many chain hops produced this item, propagated session->session and hard-capped at maxChainDepth as a runaway-loop backstop independent of the WIP-limit gate."),
		field.Bool("is_integration_child").
			Default(false).
			Comment("epic-integration-child: true for the auto-created end-to-end check child that depends on every sibling of an epic."),
		field.UUID("integration_child_id", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("epic-integration-child: on an epic item, the ID of its integration child. Until that child has passed (done, or archived out of done) the epic's done transition is blocked (ErrIntegrationCheckPending). Doubles as the idempotency marker for integration-child creation."),
		field.Int("integration_fix_count").
			Default(0).
			Comment("epic-integration-child: how many fix children the epic's integration failures have spawned; capped by rework_cap_override."),
		field.String("item_type").
			Default("").
			Comment("epic-decomposition: \"\" = plain task, \"epic\" = parent that a planner session decomposes into child items (session/epicplan)."),
		field.String("item_subtype").
			Default("").
			Comment("epic-decomposition: on an epic child, one of contract, tracer_bullet, slice, integration (session/epicplan). Contract and tracer-bullet children dispatch first."),
		field.UUID("parent_id", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("epic-decomposition: on a child, the ID of its epic. Plain UUID (not an ent edge) like integration_child_id; indexed for the per-epic dispatch queries."),
		field.UUID("discovered_from_item_id", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("epic-decomposition: set on a child created by another child's session to record new work it discovered; triggers an epic re-plan."),
		field.Strings("file_boundaries").
			Optional().
			Comment("epic-decomposition: repo-relative files or directories this child may touch; advisory input to the dispatcher's file-overlap check."),
		field.Int("plan_version").
			Default(1).
			Comment("epic-decomposition: on an epic, starts at 1 and increments on every re-plan."),
		field.Int("plan_validated_version").
			Default(0).
			Comment("epic-decomposition: on an epic, the plan_version that passed validation after a successful planner run; 0 = none. Child dispatch and epic completion require it to equal plan_version."),
		field.String("plan_log").
			Optional().
			Comment("epic-decomposition: on an epic, append-only JSON array of {version, reason, changed_children, timestamp}, capped at 50 entries (epicplan.AppendLog)."),
		field.Bool("needs_split").
			Default(false).
			Comment("epic-decomposition: on a child, true once it failed review rework_count >= threshold without reaching done; the epic re-plans around it."),
		field.Int("epic_concurrency_cap").
			Default(0).
			Comment("epic-decomposition: on an epic, max children in progress at once; 0 = default (epicplan.DefaultConcurrencyCap)."),
		field.Int64("epic_budget_tokens").
			Default(0).
			Comment("epic-decomposition: on an epic, token budget across its children; 0 = unlimited. Exceeding it escalates to the owner."),
		field.Int64("token_budget_used").
			Default(0).
			Comment("epic-decomposition: on an epic, tokens its children's sessions have consumed so far, summed on each child session completion."),
		field.String("public_id").
			Optional().
			Unique().
			Comment("Type-prefixed sortable public ID (\"bl_<ULID>\", see backlogdto.BacklogItemID). " +
				"Deliberately NOT .Nillable(): .Nillable() only changes the generated Go field " +
				"from string to *string — it does not affect SQL column nullability. .Optional() " +
				"alone already makes the underlying column NULLable (confirmed in " +
				"session/ent/migrate/schema.go: Nullable: true), so every row created before the " +
				"Story 1.4 backfill runs stores a real SQL NULL here, not \"\". Standard SQL UNIQUE " +
				"semantics treat NULL as distinct from every other NULL, so any number of NULL rows " +
				"coexist under .Unique() without collision — verified empirically: two rows created " +
				"back-to-back with public_id unset both saved successfully, while two rows given the " +
				"same explicit non-empty value correctly failed the unique constraint. Query for " +
				"\"unset\" using the generated backlogitem.PublicIDIsNil() predicate (available " +
				"despite the absence of .Nillable(), since ent derives it from column nullability), " +
				"never PublicIDEQ(\"\") — that would never match a NULL column value."),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		// updated_at is stored/compared in UTC, not time.Now's default Local
		// zone. The SQLite driver (modernc.org/sqlite) binds time.Time by
		// formatting it as TEXT in the value's own Location (absent a
		// _time_format DSN override, via time.Time.String()), so two
		// time.Time values representing the identical instant but with
		// different Locations (e.g. Local "-0700" vs UTC "+0000") serialize to
		// different bytes and fail a `WHERE updated_at = ?` CAS comparison
		// even though they're semantically equal (confirmed: time.Now() and
		// time.Now().UTC() satisfy .Equal() but format to different
		// strings). Every value that arrives via a protobuf Timestamp
		// (google.golang.org/protobuf/types/known/timestamppb's AsTime()
		// always returns UTC) — e.g. TransitionBacklogItemStatusRequest's
		// expected_updated_at, round-tripped from any RPC client — could
		// therefore never match a Local-zoned stored value, making that CAS
		// precondition unconditionally fail. Storing in UTC here makes the
		// column consistent with what every protobuf-sourced comparison
		// value already is.
		field.Time("updated_at").
			Default(func() time.Time { return time.Now().UTC() }).
			UpdateDefault(func() time.Time { return time.Now().UTC() }),
	}
}

// Edges of the BacklogItem.
func (BacklogItem) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("item_sessions", ItemSession.Type),
		edge.To("sessions", Session.Type),
		edge.To("status_events", BacklogStatusEvent.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("stuck_states", BacklogStuckState.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("progress_notes", BacklogProgressNote.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("activity_notes", BacklogActivityNote.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.From("source", ItemSource.Type).
			Ref("backlog_items").
			Unique(),
		// Cascade is deliberate, not an oversight: hard-deleting a
		// BacklogItem (in either the blocker or blocked role) removes
		// its BacklogItemDependency rows along with it. For a deleted
		// blocker specifically, this means any dependent it was
		// blocking becomes eligible for dequeue on the next pass — the
		// same "resolved" outcome as an archived blocker
		// (UnresolvedBlockerItemIDs's StatusNotIn(Done, Archived)
		// query), just reached via row removal instead of a status
		// value. A hard-deleted item can never transition to `done`,
		// so leaving the dependency row in place would permanently
		// strand the dependent with no way to resolve it — the same
		// rationale that treats an archived blocker as resolved.
		// Covered by
		// TestAddBacklogItemDependency_should_UnblockDependent_When_BlockerIsHardDeleted
		// in session/ent_repository_backlog_test.go.
		edge.To("blocking_dependencies", BacklogItemDependency.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("blocked_by_dependencies", BacklogItemDependency.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		// Deliberately NOT cascade, unlike every other child edge above:
		// BacklogItem supports genuine hard deletion (DeleteBacklogItem), and
		// a cascade here would let a hard delete silently destroy a pending OR
		// answered-but-undelivered GuidanceRequest row with no trace —
		// contradicting the "no answer is ever silently lost" bar. A
		// hard-deleted item's still-open rows go stale instead, and are
		// caught by Phase 8's self-heal sweep. See
		// project_plans/durable-guidance-request/implementation/plan.md
		// Task 1.1.1b.
		edge.To("guidance_requests", GuidanceRequest.Type),
	}
}

// Indexes of the BacklogItem. public_id does not need its own
// index.Fields("public_id") entry — its Unique() field definition above
// already makes ent generate a unique index over that column; an explicit
// entry here would be a second, redundant, non-unique index over the same
// column (same convention as session/ent/schema/session_summary.go's
// session_id).
func (BacklogItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("priority", "updated_at"),
		index.Fields("status", "priority"),
		index.Fields("status", "updated_at"),
		index.Fields("status", "queued_at"),
		index.Fields("external_id"),
		index.Fields("external_url"),
		index.Fields("status"),
		index.Fields("status", "chain_fired"),
		index.Fields("parent_id", "status"),
	}
}
