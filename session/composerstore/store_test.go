package composerstore

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
)

var base = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newQueue(t *testing.T) *Queue {
	t.Helper()
	return New(entdbtest.NewClient(t))
}

func input(session, key, text string) domain.EnqueueMessageInput {
	return domain.EnqueueMessageInput{SessionUUID: session, ClientKey: key, Text: text, Mode: domain.ComposerModeQueue}
}

func enqueue(t *testing.T, q *Queue, in domain.EnqueueMessageInput) (uuid.UUID, *domain.QueuedMessageData) {
	t.Helper()
	d, duplicate, err := q.EnqueueMessage(context.Background(), in, base)
	require.NoError(t, err)
	require.False(t, duplicate)
	return uuid.MustParse(d.ID), d
}

func get(t *testing.T, q *Queue, id uuid.UUID) *domain.QueuedMessageData {
	t.Helper()
	d, err := q.GetQueuedMessage(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, d)
	return d
}

func order(t *testing.T, q *Queue, session string) []string {
	t.Helper()
	rows, err := q.ListQueuedMessages(context.Background(), session, base)
	require.NoError(t, err)
	texts := make([]string, 0, len(rows))
	for _, r := range rows {
		texts = append(texts, r.Text)
	}
	return texts
}

func TestStore_should_ReorderEditCancel_When_RowQueuedAtExpectedVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	first, _ := enqueue(t, q, input("s", "a", "one"))
	enqueue(t, q, input("s", "b", "two"))
	third, _ := enqueue(t, q, input("s", "c", "three"))

	ok, err := q.MoveQueuedMessage(ctx, third, 1, 0, base)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []string{"three", "one", "two"}, order(t, q, "s"))
	assert.Equal(t, int64(1), get(t, q, first).Version, "only the moved row changes version")
	ok, err = q.MoveQueuedMessage(ctx, third, 1, 2, base)
	require.NoError(t, err)
	assert.False(t, ok, "stale version")
	ok, err = q.MoveQueuedMessage(ctx, third, 2, 99, base)
	require.NoError(t, err)
	assert.True(t, ok, "an index past the end moves to the end")
	assert.Equal(t, []string{"one", "two", "three"}, order(t, q, "s"))

	ok, err = q.EditQueuedMessage(ctx, first, 1, "edited", []string{"/u/a.png"}, base)
	require.NoError(t, err)
	assert.True(t, ok)
	got := get(t, q, first)
	assert.Equal(t, "edited", got.Text)
	assert.Equal(t, []string{"/u/a.png"}, got.Attachments)
	assert.Equal(t, int64(2), got.Version)

	ok, err = q.CancelQueuedMessage(ctx, first, 1, base)
	require.NoError(t, err)
	assert.False(t, ok, "stale version")
	ok, err = q.CancelQueuedMessage(ctx, first, 2, base)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []string{"two", "three"}, order(t, q, "s"))
}

func TestStore_should_ReturnTheExistingRow_When_ClientKeyRepeats(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	id, _ := enqueue(t, q, input("s", "k", "one"))
	enqueue(t, q, input("other", "k", "same key, other session"))

	d, duplicate, err := q.EnqueueMessage(context.Background(), input("s", "k", "one"), base)
	require.NoError(t, err)
	assert.True(t, duplicate)
	assert.Equal(t, id.String(), d.ID)
}

func TestStore_should_RefuseTheKey_When_ContentDiffersOrTheRowWasCancelled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	id, _ := enqueue(t, q, input("s", "k", "one"))
	otherText, otherFiles, otherMode := input("s", "k", "two"), input("s", "k", "one"), input("s", "k", "one")
	otherFiles.Attachments = []string{"/u/a"}
	otherMode.Mode = domain.ComposerModeSendNow
	for _, in := range []domain.EnqueueMessageInput{otherText, otherFiles, otherMode} {
		d, _, err := q.EnqueueMessage(ctx, in, base)
		require.ErrorIs(t, err, domain.ErrComposerKeyReused)
		assert.Equal(t, id.String(), d.ID)
	}

	_, err := q.CancelQueuedMessage(ctx, id, 1, base)
	require.NoError(t, err)
	_, _, err = q.EnqueueMessage(ctx, input("s", "k", "one"), base)
	require.ErrorIs(t, err, domain.ErrComposerKeyReused)
}

func TestStore_should_HoldTheSession_When_DeliveryDoesNotSucceed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	for _, tc := range []struct {
		session string
		end     domain.QueuedMessageState
		stopped bool
		want    domain.ComposerHoldReason
	}{
		{"ok", domain.QueuedMessageDelivered, false, ""},
		{"unsure", domain.QueuedMessageUnconfirmed, false, domain.ComposerHoldUnconfirmed},
		{"bad", domain.QueuedMessageFailed, false, domain.ComposerHoldDeliveryFailed},
		{"stop", domain.QueuedMessageUnconfirmed, true, domain.ComposerHoldStopped},
	} {
		head, _ := enqueue(t, q, input(tc.session, "a", "x"))
		next, _ := enqueue(t, q, input(tc.session, "b", "y"))
		ok, err := q.ClaimQueuedMessage(ctx, head, 1, base)
		require.NoError(t, err)
		require.True(t, ok)
		if tc.stopped {
			require.NoError(t, q.HoldComposerQueue(ctx, tc.session, domain.ComposerHoldStopped, base))
		}
		ok, err = q.FinishQueuedMessage(ctx, head, tc.end, "", base)
		require.NoError(t, err)
		require.True(t, ok)

		reason, _, err := q.GetComposerHold(ctx, tc.session)
		require.NoError(t, err)
		assert.Equal(t, tc.want, reason, tc.session)
		ok, err = q.ClaimQueuedMessage(ctx, next, 1, base)
		require.NoError(t, err)
		assert.Equal(t, tc.want == "", ok, tc.session)
	}
}

func TestStore_should_KeepTheStopReason_When_RecoveringADelivery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	id, _ := enqueue(t, q, input("s", "a", "x"))
	_, err := q.ClaimQueuedMessage(ctx, id, 1, base)
	require.NoError(t, err)
	require.NoError(t, q.HoldComposerQueue(ctx, "s", domain.ComposerHoldStopped, base))

	n, err := q.RecoverDeliveringMessages(ctx, base)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	reason, _, err := q.GetComposerHold(ctx, "s")
	require.NoError(t, err)
	assert.Equal(t, domain.ComposerHoldStopped, reason)
}

func TestStore_should_RefuseTheRow_When_CapsOrContentAreExceeded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	for i := range domain.MaxQueuedMessagesPerSession {
		enqueue(t, q, input("s", fmt.Sprint(i), "x"))
	}
	_, _, err := q.EnqueueMessage(ctx, input("s", "21st", "x"), base)
	require.ErrorIs(t, err, domain.ErrComposerQueueFull)
	_, duplicate, err := q.EnqueueMessage(ctx, input("s", "0", "x"), base)
	require.NoError(t, err, "a retry is answered even when the queue is full")
	assert.True(t, duplicate)

	enqueue(t, q, input("t", "max", strings.Repeat("a", domain.MaxQueuedMessageBytes)))
	_, _, err = q.EnqueueMessage(ctx, input("t", "over", strings.Repeat("a", domain.MaxQueuedMessageBytes+1)), base)
	require.ErrorIs(t, err, domain.ErrComposerMessageSize)
	_, _, err = q.EnqueueMessage(ctx, input("t", "empty", " \n"), base)
	require.ErrorIs(t, err, domain.ErrComposerInput)
	_, _, err = q.EnqueueMessage(ctx, input("t", "", "x"), base)
	require.ErrorIs(t, err, domain.ErrComposerInput)

	files := input("t", "files", "")
	files.Attachments = []string{"/u/a"}
	enqueue(t, q, files)
	files.ClientKey, files.Attachments = "many", make([]string, domain.MaxQueuedAttachments+1)
	_, _, err = q.EnqueueMessage(ctx, files, base)
	require.ErrorIs(t, err, domain.ErrComposerInput)
}

func TestStore_should_LetExactlyOneWin_When_EditRacesDeliveryOrCancel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	for i := range 20 {
		session := fmt.Sprint("s", i)
		id, _ := enqueue(t, q, input(session, "k", "x"))
		var wg sync.WaitGroup
		wins := make(chan bool, 3)
		for _, op := range []func() (bool, error){
			func() (bool, error) { return q.EditQueuedMessage(ctx, id, 1, "y", nil, base) },
			func() (bool, error) { return q.ClaimQueuedMessage(ctx, id, 1, base) },
			func() (bool, error) { return q.CancelQueuedMessage(ctx, id, 1, base) },
		} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := op()
				assert.NoError(t, err)
				wins <- ok
			}()
		}
		wg.Wait()
		close(wins)
		won := 0
		for ok := range wins {
			if ok {
				won++
			}
		}
		assert.Equal(t, 1, won, "round %d", i)
	}
}

func TestStore_should_NotClaim_When_LeasedHeldBusyOrExpired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	claim := func(id uuid.UUID, version int64, at time.Time) bool {
		ok, err := q.ClaimQueuedMessage(ctx, id, version, at)
		require.NoError(t, err)
		return ok
	}

	leased, _ := enqueue(t, q, input("lease", "a", "x"))
	ok, err := q.HoldQueuedMessageForEdit(ctx, leased, 1, base)
	require.NoError(t, err)
	require.True(t, ok)
	assert.False(t, claim(leased, 2, base.Add(time.Minute)))
	assert.True(t, claim(leased, 2, base.Add(domain.QueuedMessageEditLease)), "the lease ran out")

	released, _ := enqueue(t, q, input("release", "a", "x"))
	_, err = q.HoldQueuedMessageForEdit(ctx, released, 1, base)
	require.NoError(t, err)
	ok, err = q.ReleaseQueuedMessageEdit(ctx, released, 2, base)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, claim(released, 3, base))

	head, _ := enqueue(t, q, input("busy", "a", "x"))
	next, _ := enqueue(t, q, input("busy", "b", "y"))
	require.True(t, claim(head, 1, base))
	assert.False(t, claim(next, 1, base), "one delivery per session")

	require.NoError(t, q.HoldComposerQueue(ctx, "held", domain.ComposerHoldStopped, base))
	queued, _ := enqueue(t, q, input("held", "a", "x"))
	now := input("held", "b", "y")
	now.Mode = domain.ComposerModeInterrupt
	interrupt, _ := enqueue(t, q, now)
	assert.False(t, claim(queued, 1, base))
	assert.True(t, claim(interrupt, 1, base), "a hold stops queued releases only")
	require.NoError(t, q.ResumeComposerQueue(ctx, "held"))
	_, held, err := q.GetComposerHold(ctx, "held")
	require.NoError(t, err)
	assert.False(t, held)

	old, _ := enqueue(t, q, input("old", "a", "x"))
	assert.False(t, claim(old, 1, base.Add(domain.QueuedMessageTTL)))
}

func TestStore_should_ShowNotSent_When_MessageExpires(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	id, _ := enqueue(t, q, input("s", "a", "x"))
	n, err := q.ExpireQueuedMessages(context.Background(), base.Add(domain.QueuedMessageTTL-time.Second))
	require.NoError(t, err)
	assert.Zero(t, n)
	n, err = q.ExpireQueuedMessages(context.Background(), base.Add(domain.QueuedMessageTTL))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	got := get(t, q, id)
	assert.Equal(t, domain.QueuedMessageFailed, got.State)
	assert.Equal(t, domain.QueuedMessageExpired, got.Detail)
	assert.Equal(t, []string{"x"}, order(t, q, "s"), "still listed")
}

func TestStore_should_FinishOnlyADelivery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	id, _ := enqueue(t, q, input("s", "a", "x"))
	ok, err := q.FinishQueuedMessage(ctx, id, domain.QueuedMessageDelivered, "", base)
	require.NoError(t, err)
	assert.False(t, ok, "not delivering yet")
	_, err = q.FinishQueuedMessage(ctx, id, domain.QueuedMessageQueued, "", base)
	require.ErrorIs(t, err, domain.ErrComposerInput)

	_, err = q.ClaimQueuedMessage(ctx, id, 1, base)
	require.NoError(t, err)
	ok, err = q.FinishQueuedMessage(ctx, id, domain.QueuedMessageDelivered, "", base)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = q.FinishQueuedMessage(ctx, id, domain.QueuedMessageFailed, "late", base)
	require.NoError(t, err)
	assert.False(t, ok, "an ended message stays ended")
}

func TestStore_should_CancelTheQueueAndLiftTheHold_When_Discarded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	q := newQueue(t)
	sending, _ := enqueue(t, q, input("s", "a", "x"))
	enqueue(t, q, input("s", "b", "y"))
	_, err := q.ClaimQueuedMessage(ctx, sending, 1, base)
	require.NoError(t, err)
	require.NoError(t, q.HoldComposerQueue(ctx, "s", domain.ComposerHoldStopped, base))
	require.NoError(t, q.HoldComposerQueue(ctx, "s", domain.ComposerHoldDeliveryFailed, base))
	reason, held, err := q.GetComposerHold(ctx, "s")
	require.NoError(t, err)
	assert.True(t, held)
	assert.Equal(t, domain.ComposerHoldDeliveryFailed, reason)

	n, err := q.DiscardQueuedMessages(ctx, "s", base)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, held, err = q.GetComposerHold(ctx, "s")
	require.NoError(t, err)
	assert.False(t, held)
	assert.Equal(t, domain.QueuedMessageDelivering, get(t, q, sending).State)
	sessions, err := q.ListSessionsWithQueuedMessages(ctx)
	require.NoError(t, err)
	assert.Empty(t, sessions)
}
