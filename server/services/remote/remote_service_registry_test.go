package remote

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// stubTransport records Close so the test can see the registry drain it.
type stubTransport struct {
	closed chan struct{}
	once   atomic.Bool
}

func (*stubTransport) Runner() tmux.CommandRunner            { return nil }
func (*stubTransport) Pty() tmux.RemotePtyFactory            { return nil }
func (*stubTransport) Approval() sshremote.UnixDialer        { return nil }
func (*stubTransport) Liveness() sshremote.LivenessTransport { return nil }
func (*stubTransport) Dial(context.Context) error            { return nil }
func (*stubTransport) Drain()                                {}
func (t *stubTransport) Close() error {
	if t.once.CompareAndSwap(false, true) {
		close(t.closed)
	}
	return nil
}

var _ io.Closer = (*stubTransport)(nil)

type stubFactory struct{ built []*stubTransport }

func (*stubFactory) Validate(*config.RemoteConfig) error { return nil }
func (f *stubFactory) Build(*config.RemoteConfig) (remoteregistry.Transport, error) {
	t := &stubTransport{closed: make(chan struct{})}
	f.built = append(f.built, t)
	return t, nil
}

// Not parallel: newTestRemoteService isolates process-wide state (HOME, keyring).
func TestRemoteService_should_EvictTransport_When_RemoteIsDeleted(t *testing.T) {
	cfg := &config.Config{Remotes: []config.RemoteConfig{{Name: "gone", Host: "h", User: "u", BasePath: "/w", IdentityRef: "gone"}}}
	svc, _, keyStore := newTestRemoteService(t, cfg)
	reg := remoteregistry.NewRegistry()
	f := &stubFactory{}
	require.NoError(t, reg.Register(remotespec.KindSSH, f))
	svc.registry = reg
	ctx := context.Background()
	_, err := keyStore.GenerateAndStoreIdentity(ctx, "gone")
	require.NoError(t, err)
	_, err = reg.TransportFor(&config.RemoteConfig{Name: "gone", Host: "h", User: "u", BasePath: "/w"})
	require.NoError(t, err)

	_, err = svc.DeleteRemote(ctx, connect.NewRequest(&sessionv1.DeleteRemoteRequest{Name: "gone"}))
	require.NoError(t, err)

	require.Len(t, f.built, 1)
	select {
	case <-f.built[0].closed:
	case <-time.After(5 * time.Second):
		t.Fatal("transport was not closed")
	}
	_, err = reg.Transport("gone")
	require.ErrorIs(t, err, remoteregistry.ErrUnknownRemote)
}
