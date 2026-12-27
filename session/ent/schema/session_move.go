package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SessionMove is one host's durable record of one session move (ADR-003). Both the
// source and the target persist a row with the same move_id. Phase values are
// validated in Go by session/domain/movespec; the schema stores strings, and carries
// no edge to Session so the row survives the session being archived or deleted.
type SessionMove struct{ ent.Schema }

// Fields of the SessionMove.
func (SessionMove) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique().NotEmpty().Immutable().
			Comment("move_id: a ULID minted on the source."),
		field.String("session_uuid").NotEmpty().Immutable(),
		field.String("role").NotEmpty().Immutable().
			Comment("movespec.MoveRole: source or target."),
		field.String("peer_host_id").NotEmpty().Immutable(),
		field.String("phase").NotEmpty().
			Comment("movespec.MovePhase for a source row, movespec.TargetPhase for a target row."),
		field.String("sub_state").Optional().Default("").
			Comment("movespec.SubState flag carried on the phase; empty for none."),
		field.Bool("terminal").Default(false).
			Comment("Derived from role and phase by the store; backs the one-non-terminal-move-per-session check."),
		field.Uint64("epoch").Default(0),
		field.String("bundle_sha256").Optional().Default(""),
		field.Int64("bundle_bytes").Default(0),
		field.String("fallback_reason").Optional().Default("").
			Comment("movespec.FallbackReason; empty when the transcript was carried."),
		field.String("transcript_mode").Optional().Default("").
			Comment("movespec.TranscriptMode reported at activation."),
		field.String("last_error_class").Optional().Default(""),
		field.String("last_error_step").Optional().Default("").
			Comment("The step that last failed while driving the move; empty when none failed."),
		field.String("last_error").Optional().Default("").
			Comment("Bounded text of the last step failure, for the operator."),
		field.Time("intent_at"),
		field.Time("deadline_at").Optional().Nillable(),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}
}

// Indexes of the SessionMove.
func (SessionMove) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("session_uuid", "terminal"),
	}
}
