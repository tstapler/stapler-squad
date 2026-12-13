package sshremote

import (
	"context"
	"net"

	"github.com/tstapler/stapler-squad/session/tmux"
)

// UnixDialer dials a Unix socket on the remote host; RemoteApprovalRelay consumes it. The
// reconnect channel carries no payload so the relay package never sees a transport client type.
type UnixDialer interface {
	// DialUnix opens a stream to socketPath on the remote, or fails while the remote is
	// unreachable. It must honor ctx cancellation.
	DialUnix(ctx context.Context, socketPath string) (net.Conn, error)
	// Reconnects receives a value each time a fresh connection becomes available, including
	// one that already exists when the consumer starts. It is lossy (capacity one) and has a
	// single reader.
	Reconnects() <-chan struct{}
}

// LivenessTransport is what RemoteHealthProber needs: run a trivial command and learn about
// reconnects. It has no Reset: the transport owns evicting a dead connection and redialing on
// the next Run, and fires Reconnects once the new connection is up.
type LivenessTransport interface {
	tmux.CommandRunner
	Reconnects() <-chan struct{}
}

// disconnectNotifier is an optional LivenessTransport capability: a push signal that the live
// connection died, so the prober reports disconnected without waiting for the next liveness
// tick. A transport without it is probed by ticks alone.
type disconnectNotifier interface {
	Disconnects() <-chan struct{}
}
