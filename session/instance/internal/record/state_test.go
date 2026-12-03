package record

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// The legacy writers take the lock and publish the snapshot in the same section, so a reader of the
// snapshot sees the write as soon as the method returns.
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

	r.MarkAcknowledged()
	assert.False(t, Snapshot(&r).LastAcknowledged.IsZero(), "MarkAcknowledged")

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
