package record

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Stop must wait for the actor goroutine: while a command is still running it cannot return.
func TestMailbox_should_NotReturnFromStop_WhileACommandIsRunning(t *testing.T) {
	t.Parallel()
	var r Record
	m := NewMailbox()
	Attach(&r, m)
	started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	Send(m, func() {
		close(started)
		<-release
	})
	<-started

	go func() {
		m.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
		t.Fatal("Stop returned while a command was still running")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop never returned after the command finished")
	}
}

func TestMailbox_should_ReturnTheContextError_When_StoppedOrCancelled(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*Mailbox){"stop": (*Mailbox).Stop, "cancel": (*Mailbox).Cancel} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var r Record
			m := NewMailbox()
			Attach(&r, m)
			end(m)

			var ran atomic.Bool
			v, err := Call(context.Background(), m, func() (int, error) { ran.Store(true); return 7, nil })
			assert.ErrorIs(t, err, context.Canceled)
			assert.Zero(t, v)
			assert.ErrorIs(t, SendSync(m, func() { ran.Store(true) }), context.Canceled)
			assert.ErrorIs(t, m.Err(), context.Canceled)
			assert.False(t, ran.Load(), "a command sent to a stopped actor must not run")
		})
	}
}

// A command enqueued before Attach waits in the buffer, and Attach then runs it on the actor.
func TestMailbox_should_QueueCommandsSentBeforeAttach(t *testing.T) {
	t.Parallel()
	var r Record
	m := NewMailbox()
	t.Cleanup(m.Stop)
	var ran atomic.Bool
	Send(m, func() { ran.Store(true) })

	require.Eventually(t, func() bool { return m.Pending() == 1 }, 5*time.Second, time.Millisecond)
	assert.False(t, ran.Load(), "nothing may run before Attach")

	Attach(&r, m)
	require.Eventually(t, ran.Load, 5*time.Second, time.Millisecond)
}

// The snapshot is republished after every command, so a command that follows another sees the first
// one's write in the published snapshot.
func TestMailbox_should_PublishTheSnapshotAfterEachCommand(t *testing.T) {
	t.Parallel()
	var r Record
	m := NewMailbox()
	Attach(&r, m)
	t.Cleanup(m.Stop)

	_, err := Call(context.Background(), m, func() (struct{}, error) { r.Title = "renamed"; return struct{}{}, nil })
	require.NoError(t, err)
	title, err := Call(context.Background(), m, func() (string, error) { return Snapshot(&r).Title, nil })

	require.NoError(t, err)
	assert.Equal(t, "renamed", title)
}

func TestSnapshot_should_BuildOnceLazily_When_NothingPublishedYet(t *testing.T) {
	t.Parallel()
	var r Record
	r.Title = "lazy"

	first := Snapshot(&r)

	assert.Equal(t, "lazy", first.Title)
	assert.Same(t, first, Snapshot(&r), "later calls return the stored snapshot")
}
