package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// GuidanceRequest is a durable record of a single question an agent (a
// backlog session, automated triage, or a background workflow) asks the
// human, awaiting or holding an answer. See ADR-001
// (project_plans/durable-guidance-request/decisions/ADR-001-standalone-
// guidance-request-entity.md) for why this is a standalone entity rather than
// a StuckReason: two of its three scopes (session, standalone) have no
// BacklogItem to attach to, and it carries a typed answer/options payload
// StuckReason has no room for.
//
// Status is derived, not stored: pending (answered_at AND cancelled_at both
// NULL), cancelled (cancelled_at set — terminal, dominates even if
// answered_at is also set), otherwise answered. See GuidanceRequestData.Status
// in session/guidancestore/guidance.go.
type GuidanceRequest struct {
	ent.Schema
}

// Fields of the GuidanceRequest.
func (GuidanceRequest) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New),
		field.String("scope").
			Comment("Validated in Go by domain.RequestScope.IsValid(); one of backlog-item/session/standalone."),
		field.UUID("item_id", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("Set only for scope=backlog-item."),
		field.String("session_uuid").
			Optional().
			Comment("Set only for scope=session. A loose string reference to ItemSession.session_uuid, NOT an ent edge — mirrors that field's cross-package-cycle-avoidance convention."),
		field.String("scope_key").
			Default("").
			Comment("Always-non-null derived dedup/cap key: item_id's string form for scope=backlog-item, session_uuid for scope=session, \"\" for scope=standalone. NOT nullable, unlike item_id/session_uuid themselves — deliberately: SQLite (and standard SQL) treats every NULL as distinct from every other NULL even inside a composite UNIQUE index, so a dedup index built directly from the nullable item_id/session_uuid columns would never actually collide for two identical requests (verified empirically: two rows with matching non-null columns but both-NULL item_id inserted without conflict). scope_key exists purely to give the dedup index and the cap-check COUNT(*) query a concrete, comparable value in every row."),
		field.String("question_text"),
		field.String("question_type").
			Comment("Validated in Go by domain.QuestionType.IsValid(); one of yes-no/multiple-choice/short-answer."),
		field.String("options").
			Optional().
			Comment("JSON-encoded []string of choice values; only meaningful for question_type=multiple-choice."),
		field.String("answer").
			Optional().
			Comment("Set exactly once, by the answered_at-guarded conditional UPDATE in AnswerGuidanceRequest."),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("notified_at").
			Optional().
			Nillable().
			Comment("When the asker was actually notified of the answer. NULL = not yet delivered."),
		field.Time("answered_at").
			Optional().
			Nillable().
			Comment("When the human answered. NULL = still pending (unless cancelled)."),
		field.Time("cancelled_at").
			Optional().
			Nillable().
			Comment("When this request was cancelled (e.g. its owning item/session went away before being answered). Terminal — dominates answered_at if somehow both are set."),
		// Additive columns for live-question mirroring and peer help (ADR-003). Every
		// one has a default so rows written before they existed stay valid under
		// auto-migration; validation lives in domain.NewGuidanceRequest.
		field.String("source").
			Default("agent_mcp").
			Comment("domain.QuestionSource: agent_mcp / ask_user_question_hook / peer. Selects the pending-cap class and the coalescing key."),
		field.String("asker_session_uuid").
			Optional().
			Comment("The session waiting on the answer. Loose string reference, not an ent edge."),
		field.String("answerer_kind").
			Default("human").
			Comment("domain.AnswererKind: human / session."),
		field.String("answerer_session_uuid").
			Optional().
			Comment("The named peer session; set only when answerer_kind=session."),
		field.Bool("multi_select").
			Default(false).
			Comment("Checkbox variant of the question."),
		field.String("questions_json").
			Optional().
			Comment("Canonical domain.QuestionPayload (1-4 questions). question_text/options keep carrying question 1 for old readers."),
		field.String("delivery_route").
			Optional().
			Comment("domain.DeliveryRoute: hook_reply / live_keystroke / resume / read_only; empty until routed."),
		field.String("delivery_state").
			Optional().
			Comment("domain.DeliveryState; empty until a delivery is tracked. Separate from answered_at: answered is not delivered."),
		field.Int("delivery_attempts").
			Default(0).
			Comment("Bounded retry accounting for delivery."),
		field.Time("expires_at").
			Optional().
			Nillable().
			Comment("When an open peer-help row lapses (created_at + domain.PeerHelpTTL); NULL for rows that do not expire."),
		field.String("cancel_reason").
			Optional().
			Comment("domain.CancelReason of a cancelled row; empty for rows cancelled before the column existed."),
		field.String("hook_call_id").
			Optional().
			Comment("The Claude tool_use_id of the hook invocation; with asker_session_uuid it is the coalescing key for hook rows."),
		// Batched asks (ask_owner). Defaults keep legacy rows valid without a backfill.
		field.Int("ask_version").
			Default(0).
			Comment("0 = legacy single question; domain.AskSpecVersion for a batched ask."),
		field.String("ask_spec_json").
			Optional().
			Comment("domain.AskSpec without its context."),
		field.String("ask_spec_hash").
			Optional().
			Comment("domain.AskSpec.Hash of the row."),
		field.String("ask_answers_json").
			Optional().
			Comment("JSON list of domain.AskAnswer."),
		field.String("ask_effects_json").
			Optional().
			Comment("JSON list of domain.AskEffectResult, one per question."),
		field.Time("ask_followed_up_at").
			Optional().
			Nillable().
			Comment("When an answered ask's note, waiver resume and wake ran; NULL = the next start finishes it."),
		field.String("context_json").
			Optional().
			Comment("Redacted domain.AskContext."),
	}
}

// Edges of the GuidanceRequest.
func (GuidanceRequest) Edges() []ent.Edge {
	return []ent.Edge{
		// Deliberately NOT .Required() (unlike BacklogStuckState's item edge):
		// 2 of 3 scopes have no BacklogItem at all. Deliberately NOT
		// OnDelete(Cascade) either — see backlog_item.go's guidance_requests
		// edge comment for why a hard delete must not silently destroy a
		// pending/answered-but-undelivered GuidanceRequest row.
		edge.From("item", BacklogItem.Type).
			Ref("guidance_requests").
			Field("item_id").
			Unique(),
	}
}

// Indexes of the GuidanceRequest.
func (GuidanceRequest) Indexes() []ent.Index {
	return []ent.Index{
		// Lookup key for the dedup/coalesce query, built from scope_key (see
		// its field comment) rather than the raw nullable item_id/session_uuid
		// columns. Deliberately NOT .Unique(): the "don't create two identical
		// OPEN asks" guarantee only applies to open (answered_at AND
		// cancelled_at both NULL) rows, and a plain SQL unique index has no way
		// to express that partial condition — a DB-level unique constraint
		// across ALL rows would instead make a resolved (answered/cancelled)
		// row permanently block re-asking the identical question, which is
		// wrong. The dedup guarantee is enforced in Go instead, inside
		// upsertGuidanceRequest's single serialized transaction (see
		// session/ent_repository.go's SetMaxOpenConns(1), which removes any
		// cross-transaction race this would otherwise need to guard against).
		// This index still exists for lookup/COUNT(*) query performance.
		index.Fields("scope", "scope_key", "question_text"),
		// Supports ListAllPendingGuidanceRequests' WHERE answered_at IS NULL
		// AND cancelled_at IS NULL scan, which otherwise has no index to use
		// and full-table-scans a table that's never pruned.
		index.Fields("answered_at", "cancelled_at"),
		// FK lookup/cascade support for item_id, matching every other
		// FK-bearing table in this schema — without it, a backlog-item
		// hard-delete's OnDelete:SetNull full-table-scans this table.
		index.Fields("item_id"),
		// Lookup for the (asker_session_uuid, hook_call_id) dedup of non-agent_mcp
		// sources. Not unique: a nullable column is distinct per row in SQLite and
		// legacy rows carry empty values (ADR-003 rule 1).
		index.Fields("asker_session_uuid", "hook_call_id"),
	}
}
