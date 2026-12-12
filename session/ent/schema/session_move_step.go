package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SessionMoveStep is the idempotency ledger of the move protocol: one stored
// response per (move_id, step), modelled on WebhookRequestLedger.
type SessionMoveStep struct{ ent.Schema }

// Fields of the SessionMoveStep.
func (SessionMoveStep) Fields() []ent.Field {
	return []ent.Field{
		field.String("move_id").NotEmpty().Immutable(),
		field.String("step").NotEmpty().Immutable(),
		field.String("request_sha256").NotEmpty().Immutable().
			Comment("Hash of the request that first produced this step; a different hash under the same key is a conflict."),
		field.Int("response_status").Immutable(),
		field.Bytes("response_body").Optional().Immutable(),
		field.Time("created_at").Immutable(),
	}
}

// Indexes of the SessionMoveStep.
func (SessionMoveStep) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("move_id", "step").Unique(),
	}
}
