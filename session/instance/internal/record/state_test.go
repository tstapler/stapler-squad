package record

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// The legacy writers publish the snapshot before they return, so a reader of the snapshot sees the
// write at once. Their locking is covered by the concurrency test below.
func TestRecordWriters_should_PublishTheSnapshot_When_TheyReturn(t *testing.T) {
	t.Parallel()
	var r Record
	publish(&r) // an initial snapshot, so a writer that forgets to publish leaves a stale one

	r.MarkViewed()
	assert.False(t, Snapshot(&r).LastViewed.IsZero(), "MarkViewed")

	at := time.Unix(1700000000, 0)
	r.SetLastMeaningfulOutput(at)
	assert.Equal(t, at, Snapshot(&r).LastMeaningfulOutput, "SetLastMeaningfulOutput")

	got := r.MarkUserResponded()
	assert.Equal(t, got, Snapshot(&r).LastUserResponse, "MarkUserResponded")

	r.LastMeaningfulOutput = time.Now().Add(-time.Hour)
	r.SyncAtomicTimestamps()
	r.MarkAcknowledged()
	assert.False(t, Snapshot(&r).LastAcknowledged.IsZero(), "MarkAcknowledged")
	assert.True(t, r.IsAcknowledgedAfterOutput(), "the lock-free acknowledged shadow must be stored")

	r.SetRetryProgress(func(rs *domain.RetryState) { rs.RetryAttempt = 3 })
	assert.Equal(t, 3, Snapshot(&r).Retry.RetryAttempt, "SetRetryProgress")
}

func TestRecordReads_should_FollowTheStatusAndStartedFlag(t *testing.T) {
	t.Parallel()
	var r Record
	r.Status = domain.Paused
	publish(&r)

	assert.True(t, r.Paused())
	assert.True(t, r.IsPaused())
	assert.False(t, r.IsActive())
	assert.Equal(t, domain.Paused, r.GetLifecycleStatus())
	assert.Equal(t, int(domain.Paused), r.GetStatus())

	require.False(t, r.Started())
	r.MarkStarted()
	assert.True(t, r.Started())
}

func TestGetStableID_should_FallBackToTheTitle_When_ThereIsNoUUID(t *testing.T) {
	t.Parallel()
	var r Record
	r.Title = "t"
	assert.Equal(t, "t", r.GetStableID())
	r.UUID = "u"
	assert.Equal(t, "u", r.GetStableID())
}

func TestRetrySnapshot_should_ReturnACopyOfTheHistory(t *testing.T) {
	t.Parallel()
	var r Record
	r.RetryHistory = []domain.RetryAttemptRecord{{Attempt: 1, Reason: "first"}}

	snap := r.RetrySnapshot()
	snap.RetryHistory[0].Reason = "mutated by the reader"

	assert.Equal(t, "first", r.RetrySnapshot().RetryHistory[0].Reason)
}

func TestRecordStatusPredicates_should_MatchTheirOwnStatusOnly(t *testing.T) {
	t.Parallel()
	statuses := []domain.Status{
		domain.Creating, domain.Active, domain.Paused, domain.Stopped, domain.Hibernated,
		domain.Restoring, domain.Crashed, domain.PermanentlyFailed, domain.Failed,
	}
	for _, st := range statuses {
		t.Run(fmt.Sprint(st), func(t *testing.T) {
			t.Parallel()
			var r Record
			r.Status = st
			publish(&r)

			assert.Equal(t, st == domain.Creating, r.IsCreating(), "IsCreating")
			assert.Equal(t, st == domain.Active, r.IsActive(), "IsActive")
			assert.Equal(t, st == domain.Paused, r.IsPaused(), "IsPaused")
			assert.Equal(t, st == domain.Paused, r.Paused(), "Paused")
			assert.Equal(t, st == domain.Stopped, r.IsStopped(), "IsStopped")
			assert.Equal(t, st == domain.Hibernated, r.IsHibernated(), "IsHibernated")
			assert.Equal(t, st == domain.Hibernated, r.Hibernated(), "Hibernated")
			assert.Equal(t, st, r.GetLifecycleStatus(), "GetLifecycleStatus")
			assert.Equal(t, int(st), r.GetStatus(), "GetStatus")
			recoverable := st == domain.Stopped || st == domain.PermanentlyFailed || st == domain.Failed
			assert.Equal(t, recoverable, r.IsHotRestoreRecoverable(), "IsHotRestoreRecoverable")
			assert.False(t, r.IsArchived(), "no ArchivedAt")
		})
	}
}

func TestIsArchived_should_FollowArchivedAt(t *testing.T) {
	t.Parallel()
	var r Record
	at := time.Unix(1700000000, 0)
	r.ArchivedAt = &at
	publish(&r)

	assert.True(t, r.IsArchived())
}

// Run under -race: the writers and RetrySnapshot must all go through the instance lock, since a
// writer's snapshot build reads every field the other writer mutates.
func TestRecordWriters_should_NotRace_When_CalledConcurrently(t *testing.T) {
	t.Parallel()
	var r Record
	publish(&r)
	const rounds = 200
	var wg sync.WaitGroup
	for _, work := range []func(){
		r.MarkViewed,
		func() { r.SetRetryProgress(func(rs *domain.RetryState) { rs.RetryAttempt++ }) },
		func() { _ = r.RetrySnapshot() },
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range rounds {
				work()
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, rounds, r.RetrySnapshot().RetryAttempt)
}
