package proccontract

// remote_lazy.go rebuilds a remote session's ExecutionTarget after a restart. The persisted
// record carries only the remote's name; the transport behind it is looked up on every command,
// so a record loaded before the transport registry is wired, or after the remote's config was
// edited, still reaches the right host. A lookup failure fails the command. It never falls back
// to a local run, which would act on this machine's tmux and filesystem instead of the remote's.

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/creack/pty"

	"github.com/tstapler/stapler-squad/session/tmux"
)

// RemoteTransport is the part of a remote transport a session needs: shell commands and raw PTYs.
type RemoteTransport interface {
	Runner() tmux.CommandRunner
	Pty() tmux.RemotePtyFactory
}

// RemoteTransportResolver finds the live transport for a saved remote name.
type RemoteTransportResolver func(name string) (RemoteTransport, error)

// ErrRemoteResolverNotWired is returned by a lazy remote command issued before the host installed
// a RemoteTransportResolver.
var ErrRemoteResolverNotWired = errors.New("remote transport resolver is not wired")

// NewLazyRemoteExecutionTarget returns a remote target for the saved remote name whose runner and
// PTY factory resolve the transport on every call. Only Name is known until a command runs.
func NewLazyRemoteExecutionTarget(name string, resolve RemoteTransportResolver) RemoteExecutionTarget {
	l := lazyRemote{name: name, resolve: resolve}
	return NewRemoteExecutionTarget(RemoteTarget{Name: name}, lazyRunner{l}, lazyPty{l})
}

type lazyRemote struct {
	name    string
	resolve RemoteTransportResolver
}

func (l lazyRemote) transport() (RemoteTransport, error) {
	if l.resolve == nil {
		return nil, fmt.Errorf("remote %q: %w", l.name, ErrRemoteResolverNotWired)
	}
	tr, err := l.resolve(l.name)
	if err != nil {
		return nil, fmt.Errorf("remote %q unavailable: %w", l.name, err)
	}
	return tr, nil
}

type lazyRunner struct{ lazyRemote }

func (r lazyRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	tr, err := r.transport()
	if err != nil {
		return nil, err
	}
	return tr.Runner().Run(ctx, dir, name, args...)
}

func (r lazyRunner) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	tr, err := r.transport()
	if err != nil {
		return nil, nil, nil, err
	}
	return tr.Runner().Start(ctx, dir, name, args...)
}

func (lazyRunner) IsRemote() bool { return true }

type lazyPty struct{ lazyRemote }

func (p lazyPty) StartPty(ctx context.Context, ws *pty.Winsize, dir, name string, args ...string) (tmux.PtySession, error) {
	tr, err := p.transport()
	if err != nil {
		return nil, err
	}
	return tr.Pty().StartPty(ctx, ws, dir, name, args...)
}
