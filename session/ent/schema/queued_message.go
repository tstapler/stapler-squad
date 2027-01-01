package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// QueuedMessage is one message of a session's composer queue. Status changes are
// guarded UPDATEs in session/composerstore, which validates the string columns
// against the domain types.
type QueuedMessage struct {
	ent.Schema
}

// Fields of the QueuedMessage.
func (QueuedMessage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New),
		field.String("session_uuid").
			NotEmpty().
			Immutable().
			Comment("Loose string reference to the session; not an ent edge."),
		field.String("client_key").
			NotEmpty().
			Immutable().
			Comment("Chosen by the client; a retry with the same key returns this row."),
		field.String("text").
			Default("").
			Sensitive(),
		field.JSON("attachments", []string{}).
			Optional().
			Comment("Absolute paths of uploaded files delivered with the text."),
		field.String("mode").
			Comment("domain.ComposerMode."),
		field.String("state").
			Default("queued").
			Comment("domain.QueuedMessageState."),
		field.Int64("version").
			Default(1),
		field.Int64("position").
			Comment("Sort key within the session."),
		field.String("conversation_id").
			Default("").
			Comment("The agent conversation the message was written for."),
		field.String("detail").
			Default("").
			Comment("Why a failed or unconfirmed row ended that way."),
		field.Time("edit_held_until").
			Optional().
			Nillable(),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now),
		field.Time("expires_at"),
	}
}

// Indexes of the QueuedMessage.
func (QueuedMessage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("session_uuid", "client_key").Unique(),
		index.Fields("session_uuid", "state", "position"),
		index.Fields("state", "expires_at"),
	}
}
