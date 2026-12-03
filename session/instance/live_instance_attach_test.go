package instance

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// A sender that sees the LiveInstance back-pointer must queue on the mailbox, not run its command
// inline on its own goroutine, even before the actor goroutine has started; and a command that
// runs on the actor must see LiveInstance().
func TestNewLiveInstance_should_QueueCommandsSentBetweenTheBackPointerAndTheActorStart(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "attach-window"})
	FinishInstanceConstruction(inst)

	var ran, sawLive atomic.Bool
	sent := make(chan error, 1)
	var queued bool

	li := newLiveInstance(inst, func(li *LiveInstance) {
		go func() {
			sent <- inst.sendSyncErr(func(s *instanceState) error {
				sawLive.Store(s.inst.liveInstance.Load() != nil)
				ran.Store(true)
				return nil
			})
		}()
		queued = assert.Eventually(t, func() bool { return li.mb.Pending() == 1 }, 5*time.Second, time.Millisecond)
		require.False(t, ran.Load(), "the command ran before the actor started: it was executed inline")
	})
	t.Cleanup(li.Stop)

	require.True(t, queued, "the command must be waiting in the mailbox while the actor is not running")
	select {
	case err := <-sent:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the queued command never ran after the actor started")
	}
	require.True(t, ran.Load())
	require.True(t, sawLive.Load(), "a command on the actor must see LiveInstance()")
}
