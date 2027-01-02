// Package composerstore persists each session's composer queue.
// session.EntRepository embeds *Queue.
package composerstore

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/composerhold"
	"github.com/tstapler/stapler-squad/session/ent/queuedmessage"
)

// Queue owns the queued_messages and composer_holds tables. Methods take the current
// time as a parameter instead of reading the clock.
type Queue struct {
	client *ent.Client
}

// New returns Queue over client, which must already hold the migrated schema.
func New(client *ent.Client) *Queue {
	return &Queue{client: client}
}

// EnqueueMessage appends a message to its session's queue. A client_key the session
// already used returns that row with duplicate=true, even when the queue is full; if
// that row was cancelled or differs in content, the error is ErrComposerKeyReused.
// The duplicate lookup, the cap count and the insert share one transaction.
func (q *Queue) EnqueueMessage(ctx context.Context, in domain.EnqueueMessageInput, now time.Time) (data *domain.QueuedMessageData, duplicate bool, err error) {
	if err := validateEnqueue(in); err != nil {
		return nil, false, err
	}
	err = q.inTx(ctx, "enqueue message", func(tx *ent.Tx) error {
		existing, err := tx.QueuedMessage.Query().
			Where(queuedmessage.SessionUUID(in.SessionUUID), queuedmessage.ClientKey(in.ClientKey)).Only(ctx)
		if err == nil {
			data, duplicate = rowToData(existing), true
			if !sameMessage(existing, in) {
				return domain.ErrComposerKeyReused
			}
			return nil
		}
		if !ent.IsNotFound(err) {
			return fmt.Errorf("look up client key: %w", err)
		}
		row, err := insertAtTail(ctx, tx, in, now.UTC())
		if err != nil {
			return err
		}
		data = rowToData(row)
		return nil
	})
	return data, duplicate, err
}

// sameMessage reports whether in is a retry of the request that created row.
func sameMessage(row *ent.QueuedMessage, in domain.EnqueueMessageInput) bool {
	return row.State != string(domain.QueuedMessageCancelled) && row.Text == in.Text &&
		row.Mode == string(in.Mode) && slices.Equal(row.Attachments, in.Attachments)
}

func validateEnqueue(in domain.EnqueueMessageInput) error {
	if in.SessionUUID == "" || in.ClientKey == "" || !in.Mode.IsValid() {
		return fmt.Errorf("%w: session, client key and a known mode are required", domain.ErrComposerInput)
	}
	return validateContent(in.Text, in.Attachments)
}

func validateContent(text string, attachments []string) error {
	if strings.TrimSpace(text) == "" && len(attachments) == 0 {
		return fmt.Errorf("%w: nothing to send", domain.ErrComposerInput)
	}
	if len(text) > domain.MaxQueuedMessageBytes {
		return fmt.Errorf("%w: %d bytes, limit %d", domain.ErrComposerMessageSize, len(text), domain.MaxQueuedMessageBytes)
	}
	if len(attachments) > domain.MaxQueuedAttachments {
		return fmt.Errorf("%w: %d attachments, limit %d", domain.ErrComposerInput, len(attachments), domain.MaxQueuedAttachments)
	}
	return nil
}

func insertAtTail(ctx context.Context, tx *ent.Tx, in domain.EnqueueMessageInput, now time.Time) (*ent.QueuedMessage, error) {
	waiting, err := tx.QueuedMessage.Query().Where(
		queuedmessage.SessionUUID(in.SessionUUID),
		queuedmessage.StateIn(string(domain.QueuedMessageQueued), string(domain.QueuedMessageDelivering)),
	).Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count queue: %w", err)
	}
	if waiting >= domain.MaxQueuedMessagesPerSession {
		return nil, domain.ErrComposerQueueFull
	}
	position := int64(1)
	last, err := tx.QueuedMessage.Query().Where(queuedmessage.SessionUUID(in.SessionUUID)).
		Order(ent.Desc(queuedmessage.FieldPosition)).First(ctx)
	switch {
	case err == nil:
		position = last.Position + 1
	case !ent.IsNotFound(err):
		return nil, fmt.Errorf("read tail position: %w", err)
	}
	return tx.QueuedMessage.Create().
		SetSessionUUID(in.SessionUUID).
		SetClientKey(in.ClientKey).
		SetText(in.Text).
		SetAttachments(in.Attachments).
		SetMode(string(in.Mode)).
		SetConversationID(in.ConversationID).
		SetPosition(position).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetExpiresAt(now.Add(domain.QueuedMessageTTL)).
		Save(ctx)
}

// GetQueuedMessage returns one message, or domain.ErrComposerNotFound.
func (q *Queue) GetQueuedMessage(ctx context.Context, id uuid.UUID) (*domain.QueuedMessageData, error) {
	row, err := q.client.QueuedMessage.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, domain.ErrComposerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get queued message %s: %w", id, err)
	}
	return rowToData(row), nil
}

// ListQueuedMessages returns a session's waiting and in-flight messages, plus those
// that ended at or after endedSince (cancelled ones excepted), in queue order.
func (q *Queue) ListQueuedMessages(ctx context.Context, sessionUUID string, endedSince time.Time) ([]*domain.QueuedMessageData, error) {
	rows, err := q.client.QueuedMessage.Query().Where(
		queuedmessage.SessionUUID(sessionUUID),
		queuedmessage.Or(
			queuedmessage.StateIn(string(domain.QueuedMessageQueued), string(domain.QueuedMessageDelivering)),
			queuedmessage.And(
				queuedmessage.StateNEQ(string(domain.QueuedMessageCancelled)),
				queuedmessage.UpdatedAtGTE(endedSince.UTC()),
			),
		),
	).Order(ent.Asc(queuedmessage.FieldPosition)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list queued messages: %w", err)
	}
	out := make([]*domain.QueuedMessageData, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToData(row))
	}
	return out, nil
}

// ListSessionsWithQueuedMessages returns the sessions that have something waiting.
func (q *Queue) ListSessionsWithQueuedMessages(ctx context.Context) ([]string, error) {
	sessions, err := q.client.QueuedMessage.Query().
		Where(queuedmessage.State(string(domain.QueuedMessageQueued))).
		Unique(true).Select(queuedmessage.FieldSessionUUID).Strings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sessions with queued messages: %w", err)
	}
	return sessions, nil
}

// HoldComposerQueue stops a session's queue from releasing. A session already held
// takes the newer reason.
func (q *Queue) HoldComposerQueue(ctx context.Context, sessionUUID string, reason domain.ComposerHoldReason, now time.Time) error {
	if sessionUUID == "" || !reason.IsValid() {
		return fmt.Errorf("%w: a session and a known hold reason are required", domain.ErrComposerInput)
	}
	return q.inTx(ctx, "hold composer queue", func(tx *ent.Tx) error {
		return hold(ctx, tx, sessionUUID, reason, now.UTC())
	})
}

func hold(ctx context.Context, tx *ent.Tx, sessionUUID string, reason domain.ComposerHoldReason, now time.Time) error {
	return tx.ComposerHold.Create().SetSessionUUID(sessionUUID).SetReason(string(reason)).SetCreatedAt(now).
		OnConflictColumns(composerhold.FieldSessionUUID).UpdateNewValues().Exec(ctx)
}

// GetComposerHold returns why a session's queue is held, and false when it is not.
func (q *Queue) GetComposerHold(ctx context.Context, sessionUUID string) (domain.ComposerHoldReason, bool, error) {
	row, err := q.client.ComposerHold.Query().Where(composerhold.SessionUUID(sessionUUID)).Only(ctx)
	if ent.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get composer hold: %w", err)
	}
	return domain.ComposerHoldReason(row.Reason), true, nil
}

// ResumeComposerQueue removes a session's hold.
func (q *Queue) ResumeComposerQueue(ctx context.Context, sessionUUID string) error {
	if _, err := q.client.ComposerHold.Delete().Where(composerhold.SessionUUID(sessionUUID)).Exec(ctx); err != nil {
		return fmt.Errorf("resume composer queue: %w", err)
	}
	return nil
}

func (q *Queue) inTx(ctx context.Context, what string, fn func(*ent.Tx) error) error {
	tx, err := q.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("%s: begin transaction: %w", what, err)
	}
	defer tx.Rollback() //nolint:errcheck
	if err := fn(tx); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", what, err)
	}
	return nil
}

func rowToData(row *ent.QueuedMessage) *domain.QueuedMessageData {
	return &domain.QueuedMessageData{
		ID:             row.ID.String(),
		SessionUUID:    row.SessionUUID,
		ClientKey:      row.ClientKey,
		Text:           row.Text,
		Attachments:    row.Attachments,
		Mode:           domain.ComposerMode(row.Mode),
		State:          domain.QueuedMessageState(row.State),
		Version:        row.Version,
		Position:       row.Position,
		ConversationID: row.ConversationID,
		Detail:         row.Detail,
		EditHeldUntil:  row.EditHeldUntil,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		ExpiresAt:      row.ExpiresAt,
	}
}
