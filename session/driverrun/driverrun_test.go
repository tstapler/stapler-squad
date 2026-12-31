package driverrun

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
)

type fakeHost struct{ join time.Duration }

func (fakeHost) Title() string                { return "fake" }
func (h fakeHost) JoinTimeout() time.Duration { return h.join }

func newDriver() Driver {
	var s State
	return s.View(fakeHost{join: 5 * time.Second})
}

// Stop must not return while a retry continuation spawned after the stop signal is still
// running: a per-run "done" channel closed by the original goroutine once let it, so the
// continuation outlived the session. The interleaving is the one the driver produces: the
// continuation registers before the original goroutine's own Finish.
func TestStop_should_WaitForContinuation_When_RegisteredAfterStopSignal(t *testing.T) {
	baseline := goleak.IgnoreCurrent()
	t.Cleanup(func() { goleak.VerifyNone(t, baseline) })
	d := newDriver()
	stop, err := d.Begin()
	require.NoError(t, err)

	retryStarted, retryFinish := make(chan struct{}), make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(retryFinish)
		}
	}
	t.Cleanup(release)
	go func() {
		defer d.Finish()
		<-stop
		// Stop already marked the slot destroyed, so RegisterContinuation would refuse;
		// join the WaitGroup directly to model a continuation registered just before it.
		d.state.wg.Add(1)
		go func() {
			defer d.state.wg.Done()
			close(retryStarted)
			<-retryFinish
		}()
	}()

	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		d.Stop()
	}()

	select {
	case <-retryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("simulated retry goroutine never started")
	}
	select {
	case <-stopDone:
		t.Fatal("Stop returned before the continuation goroutine finished")
	case <-time.After(200 * time.Millisecond):
	}
	release()
	select {
	case <-stopDone:
	case <-time.After(StopTimeout + 2*time.Second):
		t.Fatal("Stop did not return after the continuation finished")
	}
}

func TestBegin_should_Refuse_When_RunningOrDestroyed(t *testing.T) {
	t.Parallel()
	d := newDriver()
	_, err := d.Begin()
	require.NoError(t, err)
	_, err = d.Begin()
	require.ErrorIs(t, err, ErrRunning)
	d.Finish()
	assert.False(t, d.Running())

	d.Stop()
	_, err = d.Begin()
	require.ErrorIs(t, err, ErrDestroyed)
	_, ok := d.RegisterContinuation(nil)
	assert.False(t, ok)
}

func TestRunning_should_StayTrue_When_ContinuationOutlivesOriginal(t *testing.T) {
	t.Parallel()
	d := newDriver()
	stop, err := d.Begin()
	require.NoError(t, err)
	got, ok := d.RegisterContinuation(nil)
	require.True(t, ok)
	assert.Equal(t, stop, got, "a nil stop reuses the current run's channel")
	assert.Equal(t, 2, d.Goroutines())

	d.Finish()
	assert.True(t, d.Running())
	d.Finish()
	assert.False(t, d.Running())
	assert.Zero(t, d.Goroutines())
}

func TestStop_should_CloseStopChannelOnce_When_CalledTwice(t *testing.T) {
	t.Parallel()
	d := newDriver()
	stop, err := d.Begin()
	require.NoError(t, err)
	d.Finish()

	d.Stop()
	d.Stop()

	select {
	case <-stop:
	default:
		t.Fatal("stop channel not closed")
	}
}
