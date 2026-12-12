package sshremote

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/tmux"
)

// fakeLivenessTransport implements only the LivenessTransport port: no Disconnects, no Close.
type fakeLivenessTransport struct {
	reconnects chan struct{}
	mu         sync.Mutex
	runErr     error
}

func (f *fakeLivenessTransport) Run(context.Context, string, string, ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return nil, f.runErr
}

func (f *fakeLivenessTransport) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("fake: unsupported")
}

func (f *fakeLivenessTransport) IsRemote() bool              { return true }
func (f *fakeLivenessTransport) Reconnects() <-chan struct{} { return f.reconnects }
func (f *fakeLivenessTransport) setRunErr(err error) {
	f.mu.Lock()
	f.runErr = err
	f.mu.Unlock()
}

var (
	_ LivenessTransport  = (*fakeLivenessTransport)(nil)
	_ tmux.CommandRunner = (*fakeLivenessTransport)(nil)
)

func TestProber_should_DriveStateFromFakeLivenessTransport_When_OnlyRunnerAndReconnectsExist(t *testing.T) {
	t.Parallel()
	transport := &fakeLivenessTransport{reconnects: make(chan struct{}, 1)}
	publisher := newFakeHealthPublisher()
	prober, err := NewRemoteHealthProber(transport, "fake", publisher, withLivenessCheckInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	prober.Start(context.Background())
	defer prober.Stop()

	transport.reconnects <- struct{}{}
	publisher.waitForState(t, RemoteConnectionStateConnected, 5*time.Second)

	transport.setRunErr(errors.New("fake: unreachable"))
	prober.checkLiveness() // the tick, driven directly: no real timer
	publisher.waitForState(t, RemoteConnectionStateReconnecting, 5*time.Second)

	transport.setRunErr(nil)
	prober.checkLiveness()
	publisher.waitForState(t, RemoteConnectionStateConnected, 5*time.Second)
}

// notifyingTransport adds the optional push disconnect signal.
type notifyingTransport struct {
	*fakeLivenessTransport
	disconnects chan struct{}
}

func (n *notifyingTransport) Disconnects() <-chan struct{} { return n.disconnects }

func TestProber_should_PublishDisconnected_When_TransportSignalsDisconnect(t *testing.T) {
	t.Parallel()
	transport := &notifyingTransport{
		fakeLivenessTransport: &fakeLivenessTransport{reconnects: make(chan struct{}, 1)},
		disconnects:           make(chan struct{}, 1),
	}
	publisher := newFakeHealthPublisher()
	prober, err := NewRemoteHealthProber(transport, "fake", publisher, withLivenessCheckInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	prober.Start(context.Background())
	defer prober.Stop()

	transport.reconnects <- struct{}{}
	publisher.waitForState(t, RemoteConnectionStateConnected, 5*time.Second)
	transport.disconnects <- struct{}{}
	publisher.waitForState(t, RemoteConnectionStateDisconnected, 5*time.Second)
}
