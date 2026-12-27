package pisession

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// gateHost parks the first StatusRegistrar call, which Start makes mid-flight.
type gateHost struct {
	fakeHost
	once             sync.Once
	entered, release chan struct{}
}

func (h *gateHost) StatusRegistrar() Registrar {
	h.once.Do(func() {
		close(h.entered)
		<-h.release
	})
	return h.fakeHost.StatusRegistrar()
}

// Not parallel: it execs a script it just wrote.
func TestStop_should_LeaveNothingRunning_When_StartIsInFlight(t *testing.T) {
	program := filepath.Join(t.TempDir(), "pi")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\nexec sleep 100\n"), 0o755))
	host := &gateHost{
		fakeHost: fakeHost{program: program, manager: statusmgr.NewInstanceStatusManager()},
		entered:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	var state State
	var release sync.Once
	open := func() { release.Do(func() { close(host.release) }) }
	t.Cleanup(func() { state.Stop(host) })
	t.Cleanup(open)

	started := make(chan error, 1)
	go func() { started <- state.Start(host) }()
	<-host.entered
	assert.True(t, state.Running(), "an in-flight Start must be visible to whoever decides to Stop")

	stopped := make(chan struct{})
	go func() {
		state.Stop(host)
		close(stopped)
	}()
	// A Stop that waits for Start is still blocked here; one that does not has already returned.
	select {
	case <-stopped:
	case <-time.After(200 * time.Millisecond):
	}
	open()

	require.NoError(t, <-started)
	<-stopped
	assert.False(t, state.Running())
	_, registered := host.manager.GetPiStatusSource(host.Title())
	assert.False(t, registered)
}
