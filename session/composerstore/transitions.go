package composerstore

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/composerhold"
	"github.com/tstapler/stapler-squad/session/ent/queuedmessage"
)

// Every change is a compare-and-set on state and version, so of two callers that read
// the same row exactly one applies. applied=false means the row is missing or moved on.

// updateQueued applies set only while the row is still queued at version.
func (q *Queue) updateQueued(ctx context.Context, what string, id uuid.UUID, version int64, now time.Time, set func(*ent.QueuedMessageUpdate)) (bool, error) {
	u := q.client.QueuedMessage.Update().
		Where(queuedmessage.ID(id), queuedmessage.Version(version), queuedmessage.State(string(domain.QueuedMessageQueued))).
		SetVersion(version + 1).SetUpdatedAt(now.UTC())
	set(u)
	n, err := u.Save(ctx)
	if err != nil {
		return false, fmt.Errorf("%s %s: %w", what, id, err)
	}
	return n > 0, nil
}

// EditQueuedMessage replaces a queued message's content and ends any edit lease.
func (q *Queue) EditQueuedMessage(ctx context.Context, id uuid.UUID, version int64, text string, attachments []string, now time.Time) (bool, error) {
	if err := validateContent(text, attachments); err != nil {
		return false, err
	}
	return q.updateQueued(ctx, "edit queued message", id, version, now, func(u *ent.QueuedMessageUpdate) {
		u.SetText(text).SetAttachments(attachments).ClearEditHeldUntil()
	})
}

// HoldQueuedMessageForEdit keeps a message from being delivered for the edit lease.
func (q *Queue) HoldQueuedMessageForEdit(ctx context.Context, id uuid.UUID, version int64, now time.Time) (bool, error) {
	return q.updateQueued(ctx, "hold queued message", id, version, now, func(u *ent.QueuedMessageUpdate) {
		u.SetEditHeldUntil(now.UTC().Add(domain.QueuedMessageEditLease))
	})
}

// ReleaseQueuedMessageEdit ends an edit lease without changing the message.
func (q *Queue) ReleaseQueuedMessageEdit(ctx context.Context, id uuid.UUID, version int64, now time.Time) (bool, error) {
	return q.updateQueued(ctx, "release queued message", id, version, now, func(u *ent.QueuedMessageUpdate) {
		u.ClearEditHeldUntil()
	})
}

// CancelQueuedMessage withdraws a message that has not started delivery.
func (q *Queue) CancelQueuedMessage(ctx context.Context, id uuid.UUID, version int64, now time.Time) (bool, error) {
	return q.updateQueued(ctx, "cancel queued message", id, version, now, func(u *ent.QueuedMessageUpdate) {
		u.SetState(string(domain.QueuedMessageCancelled)).ClearEditHeldUntil()
	})
}

// DiscardQueuedMessages cancels everything still queued for a session and removes its
// hold. A message already being delivered is left to finish.
func (q *Queue) DiscardQueuedMessages(ctx context.Context, sessionUUID string, now time.Time) (int, error) {
	discarded := 0
	err := q.inTx(ctx, "discard composer queue", func(tx *ent.Tx) error {
		n, err := tx.QueuedMessage.Update().
			Where(queuedmessage.SessionUUID(sessionUUID), queuedmessage.State(string(domain.QueuedMessageQueued))).
			SetState(string(domain.QueuedMessageCancelled)).ClearEditHeldUntil().
			AddVersion(1).SetUpdatedAt(now.UTC()).Save(ctx)
		if err != nil {
			return err
		}
		discarded = n
		_, err = tx.ComposerHold.Delete().Where(composerhold.SessionUUID(sessionUUID)).Exec(ctx)
		return err
	})
	return discarded, err
}

// MoveQueuedMessage puts a queued message at index (0 = next) among the session's
// queued messages. Only the moved message's version changes, so edits of the others
// still apply.
func (q *Queue) MoveQueuedMessage(ctx context.Context, id uuid.UUID, version int64, index int, now time.Time) (bool, error) {
	applied := false
	err := q.inTx(ctx, "move queued message", func(tx *ent.Tx) error {
		moved, err := tx.QueuedMessage.Get(ctx, id)
		if ent.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if moved.Version != version || moved.State != string(domain.QueuedMessageQueued) {
			return nil
		}
		rows, err := tx.QueuedMessage.Query().
			Where(queuedmessage.SessionUUID(moved.SessionUUID), queuedmessage.State(string(domain.QueuedMessageQueued))).
			Order(ent.Asc(queuedmessage.FieldPosition)).All(ctx)
		if err != nil {
			return err
		}
		applied = true
		return reposition(ctx, tx, rows, id, index, now.UTC())
	})
	return applied && err == nil, err
}

// reposition reorders rows and hands them the same position values in the new order.
func reposition(ctx context.Context, tx *ent.Tx, rows []*ent.QueuedMessage, id uuid.UUID, index int, now time.Time) error {
	positions := make([]int64, len(rows))
	from := 0
	for i, row := range rows {
		positions[i] = row.Position
		if row.ID == id {
			from = i
		}
	}
	moved := rows[from]
	rows = slices.Delete(rows, from, from+1)
	rows = slices.Insert(rows, max(0, min(index, len(rows))), moved)
	for i, row := range rows {
		u := tx.QueuedMessage.UpdateOneID(row.ID).SetPosition(positions[i])
		if row.ID == id {
			u.AddVersion(1).SetUpdatedAt(now)
		}
		if err := u.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ClaimQueuedMessage moves a message to delivering. It must be committed before the
// first byte is written. It loses while the message is leased for editing or expired,
// while another message of the session is being delivered, and, for mode queue, while
// the session is held. Queue order is the caller's to pick.
func (q *Queue) ClaimQueuedMessage(ctx context.Context, id uuid.UUID, version int64, now time.Time) (bool, error) {
	applied := false
	err := q.inTx(ctx, "claim queued message", func(tx *ent.Tx) error {
		row, err := tx.QueuedMessage.Get(ctx, id)
		if ent.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		ok, err := claimable(ctx, tx, row, version, now)
		if err != nil || !ok {
			return err
		}
		n, err := tx.QueuedMessage.Update().
			Where(queuedmessage.ID(id), queuedmessage.Version(version), queuedmessage.State(string(domain.QueuedMessageQueued))).
			SetState(string(domain.QueuedMessageDelivering)).ClearEditHeldUntil().
			SetVersion(version + 1).SetUpdatedAt(now.UTC()).Save(ctx)
		applied = n > 0
		return err
	})
	return applied && err == nil, err
}

func claimable(ctx context.Context, tx *ent.Tx, row *ent.QueuedMessage, version int64, now time.Time) (bool, error) {
	leased := row.EditHeldUntil != nil && row.EditHeldUntil.After(now)
	if row.Version != version || row.State != string(domain.QueuedMessageQueued) || leased || !row.ExpiresAt.After(now) {
		return false, nil
	}
	busy, err := tx.QueuedMessage.Query().Where(
		queuedmessage.SessionUUID(row.SessionUUID),
		queuedmessage.State(string(domain.QueuedMessageDelivering)),
	).Exist(ctx)
	if err != nil || busy {
		return false, err
	}
	if row.Mode != string(domain.ComposerModeQueue) {
		return true, nil
	}
	held, err := tx.ComposerHold.Query().Where(composerhold.SessionUUID(row.SessionUUID)).Exist(ctx)
	return !held && err == nil, err
}

// holdAfterFailure holds a session whose delivery did not succeed. A stop the owner asked
// for stays the recorded reason.
func holdAfterFailure(ctx context.Context, tx *ent.Tx, sessionUUID string, reason domain.ComposerHoldReason, now time.Time) error {
	stopped, err := tx.ComposerHold.Query().Where(
		composerhold.SessionUUID(sessionUUID),
		composerhold.Reason(string(domain.ComposerHoldStopped)),
	).Exist(ctx)
	if err != nil || stopped {
		return err
	}
	return hold(ctx, tx, sessionUUID, reason, now)
}

// FinishQueuedMessage records the end of a delivery: delivered, unconfirmed or failed.
// Any end but delivered holds the session in the same transaction.
func (q *Queue) FinishQueuedMessage(ctx context.Context, id uuid.UUID, to domain.QueuedMessageState, detail string, now time.Time) (bool, error) {
	if !domain.QueuedMessageDelivering.CanTransitionTo(to) {
		return false, fmt.Errorf("%w: a delivery cannot end as %q", domain.ErrComposerInput, to)
	}
	applied := false
	err := q.inTx(ctx, "finish queued message", func(tx *ent.Tx) error {
		row, err := tx.QueuedMessage.Get(ctx, id)
		if ent.IsNotFound(err) {
			return nil
		}
		if err != nil || row.State != string(domain.QueuedMessageDelivering) {
			return err
		}
		n, err := tx.QueuedMessage.Update().
			Where(queuedmessage.ID(id), queuedmessage.State(string(domain.QueuedMessageDelivering))).
			SetState(string(to)).SetDetail(detail).AddVersion(1).SetUpdatedAt(now.UTC()).Save(ctx)
		if err != nil || n == 0 {
			return err
		}
		applied = true
		reason, failed := holdReasonAfter(to)
		if !failed {
			return nil
		}
		return holdAfterFailure(ctx, tx, row.SessionUUID, reason, now.UTC())
	})
	return applied && err == nil, err
}

func holdReasonAfter(end domain.QueuedMessageState) (domain.ComposerHoldReason, bool) {
	switch end {
	case domain.QueuedMessageUnconfirmed:
		return domain.ComposerHoldUnconfirmed, true
	case domain.QueuedMessageFailed:
		return domain.ComposerHoldDeliveryFailed, true
	default:
		return "", false
	}
}

// RecoverDeliveringMessages is for startup, before anything delivers: a message left
// delivering becomes unconfirmed and its session is held. Queued messages of other
// sessions are untouched.
func (q *Queue) RecoverDeliveringMessages(ctx context.Context, now time.Time) (int, error) {
	recovered := 0
	err := q.inTx(ctx, "recover deliveries", func(tx *ent.Tx) error {
		stuck := queuedmessage.State(string(domain.QueuedMessageDelivering))
		rows, err := tx.QueuedMessage.Query().Where(stuck).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := holdAfterFailure(ctx, tx, row.SessionUUID, domain.ComposerHoldUnconfirmed, now.UTC()); err != nil {
				return err
			}
		}
		recovered, err = tx.QueuedMessage.Update().Where(stuck).
			SetState(string(domain.QueuedMessageUnconfirmed)).SetDetail(domain.QueuedMessageInterrupted).
			AddVersion(1).SetUpdatedAt(now.UTC()).Save(ctx)
		return err
	})
	return recovered, err
}

// ExpireQueuedMessages fails every queued message past its expiry, so it is shown as
// not sent rather than dropped.
func (q *Queue) ExpireQueuedMessages(ctx context.Context, now time.Time) (int, error) {
	n, err := q.client.QueuedMessage.Update().
		Where(queuedmessage.State(string(domain.QueuedMessageQueued)), queuedmessage.ExpiresAtLTE(now.UTC())).
		SetState(string(domain.QueuedMessageFailed)).SetDetail(domain.QueuedMessageExpired).ClearEditHeldUntil().
		AddVersion(1).SetUpdatedAt(now.UTC()).Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("expire queued messages: %w", err)
	}
	return n, nil
}
