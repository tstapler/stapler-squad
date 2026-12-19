package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// SessionOwnership is the per-session fence read: which host owns a session at
// which epoch (ADR-003). The row is written by the movestore commit-point
// transaction; it holds no edge to Session.
type SessionOwnership struct{ ent.Schema }

// Fields of the SessionOwnership.
func (SessionOwnership) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique().NotEmpty().Immutable().
			Comment("session_uuid."),
		field.String("owner_host_id").NotEmpty(),
		field.Uint64("epoch").Default(0).
			Comment("Monotone; bumped only at the commit point and by a forced takeover."),
		field.String("state").NotEmpty().
			Comment("movespec.OwnershipState."),
		field.String("moved_to_host_id").Optional().Default(""),
		field.Time("tombstone_at").Optional().Nillable(),
		field.String("retention_hold").Optional().Default("").
			Comment("Non-empty while sessionretention must not delete the session; the value is the reason."),
		field.Time("updated_at"),
	}
}
