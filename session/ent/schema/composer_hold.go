package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// ComposerHold marks a session whose composer queue releases nothing until the
// owner resumes it. There is at most one row per session.
type ComposerHold struct {
	ent.Schema
}

// Fields of the ComposerHold.
func (ComposerHold) Fields() []ent.Field {
	return []ent.Field{
		field.String("session_uuid").
			NotEmpty().
			Immutable().
			Unique(),
		field.String("reason").
			Comment("domain.ComposerHoldReason."),
		field.Time("created_at").
			Default(time.Now),
	}
}
