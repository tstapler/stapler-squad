package prewarm

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) Now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}

func newClocked() (*Coordinator, *fakeClock) {
	fc := &fakeClock{t: time.Unix(1_000_000, 0)}
	return &Coordinator{now: fc.Now}, fc
}

func TestRegister_should_RefuseSecondPrewarmForSameSession_And_AllowAfterRelease(t *testing.T) {
	t.Parallel()
	c, _ := newClocked()
	release, ok := c.Register("s", func() {})
	require.True(t, ok)
	_, ok = c.Register("s", func() {})
	assert.False(t, ok)
	_, ok = c.Register("other", func() {})
	assert.True(t, ok, "another session is independent")

	release()
	release() // idempotent
	_, ok = c.Register("s", func() {})
	assert.True(t, ok)
}

func TestRelease_should_NotRemoveALaterRegistration(t *testing.T) {
	t.Parallel()
	c, _ := newClocked()
	first, ok := c.Register("s", func() {})
	require.True(t, ok)
	first()
	_, ok = c.Register("s", func() {})
	require.True(t, ok)
	first() // stale release after the slot was re-claimed
	_, ok = c.Register("s", func() {})
	assert.False(t, ok, "the stale release must not free the new owner's claim")
}

func TestNoteAttach_should_CancelRunningPrewarm_And_BeNoOpWithout(t *testing.T) {
	t.Parallel()
	c, _ := newClocked()
	c.NoteAttach("no-such-session")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, ok := c.Register("cancel-me", cancel)
	require.True(t, ok)

	c.NoteAttach("cancel-me")

	assert.Error(t, ctx.Err())
}

func TestRegister_should_BackOffAfterAttach_Until_BackoffExpires(t *testing.T) {
	t.Parallel()
	c, fc := newClocked()
	c.NoteAttach("s")
	_, ok := c.Register("s", func() {})
	assert.False(t, ok, "a prewarm racing a fresh attach must not start")

	fc.Advance(AttachBackoff - time.Millisecond)
	_, ok = c.Register("s", func() {})
	assert.False(t, ok, "still inside the back-off")

	fc.Advance(2 * time.Millisecond)
	_, ok = c.Register("s", func() {})
	assert.True(t, ok, "the back-off expires")
}

func TestNoteAttach_should_PruneExpiredStamps(t *testing.T) {
	t.Parallel()
	c, fc := newClocked()
	for i := 0; i < 100; i++ {
		c.NoteAttach(fmt.Sprintf("s-%d", i))
	}
	require.Equal(t, 100, c.Tracked())

	fc.Advance(AttachBackoff + time.Second)
	c.NoteAttach("fresh")

	assert.Equal(t, 1, c.Tracked(), "only the fresh stamp survives")
}

func TestRegister_should_KeepAFreshStamp_When_ItReplacesAnExpiredOne(t *testing.T) {
	t.Parallel()
	c, fc := newClocked()
	c.NoteAttach("s")
	fc.Advance(2 * AttachBackoff)
	release, ok := c.Register("s", func() {})
	require.True(t, ok)
	release()
	c.NoteAttach("s")
	_, ok = c.Register("s", func() {})
	assert.False(t, ok, "a stamp written after the expired one was dropped must still back off")
}

// Whatever the interleaving, a prewarm that Register accepted is cancelled by an attach that ran
// concurrently with it: never both "registered" and "never cancelled".
func TestRegisterVersusNoteAttach_should_NeverLeaveARegisteredPrewarmUncancelled(t *testing.T) {
	t.Parallel()
	for i := 0; i < 500; i++ {
		c := &Coordinator{}
		var cancelled atomic.Bool
		var registered atomic.Bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, ok := c.Register("s", func() { cancelled.Store(true) })
			registered.Store(ok)
		}()
		go func() { defer wg.Done(); c.NoteAttach("s") }()
		wg.Wait()
		if registered.Load() && !cancelled.Load() {
			// Register won the lock first and NoteAttach ran after: it must have cancelled.
			t.Fatalf("iteration %d: registered prewarm left uncancelled after a concurrent attach", i)
		}
	}
}

func TestTryAcquireSlot_should_CapAtMaxSlots_And_ReleaseOnce(t *testing.T) {
	t.Parallel()
	var c Coordinator
	var releases []func()
	for i := 0; i < MaxSlots; i++ {
		r, ok := c.TryAcquireSlot()
		require.True(t, ok)
		releases = append(releases, r)
	}
	_, ok := c.TryAcquireSlot()
	assert.False(t, ok)

	releases[0]()
	releases[0]() // double release must not free a second slot
	_, ok = c.TryAcquireSlot()
	assert.True(t, ok)
	_, ok = c.TryAcquireSlot()
	assert.False(t, ok)
}
