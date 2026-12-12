package sshtransport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// DialOverConn performs the SSH handshake against config over an already
// established conn and returns the resulting client. identity is the string
// passed as the address argument of ssh.NewClientConn, which the known-hosts
// callback keys on (it ignores net.Addr), so it is the host-key identity of
// the final destination, e.g. "[stdio.dev-1.invalid]:22".
//
// golang.org/x/crypto/ssh has no native context support, so ctx is raced
// against the handshake in a goroutine. DialOverConn owns conn: it closes it
// on handshake failure and on ctx expiry (closing is what unblocks the
// handshake and kills a wrapper process behind the conn); on success the conn
// lives and dies with the returned client. config is used as given; callers
// apply wrapHostKeyCallback and pinModernAlgorithms first.
//
// A deadline expiry returns an error containing "handshake timeout" that still
// wraps ctx.Err(); a plain cancellation wraps ctx.Err() only.
func DialOverConn(ctx context.Context, conn net.Conn, identity string, config *ssh.ClientConfig) (*ssh.Client, error) {
	conn = &closeOnceConn{Conn: conn}
	type handshakeResult struct {
		client *ssh.Client
		err    error
	}
	resCh := make(chan handshakeResult, 1)
	go func() {
		sshConn, chans, reqs, err := ssh.NewClientConn(conn, identity, config)
		if err != nil {
			resCh <- handshakeResult{err: err}
			return
		}
		resCh <- handshakeResult{client: ssh.NewClient(sshConn, chans, reqs)}
	}()

	select {
	case res := <-resCh:
		if res.err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ssh: handshake %s: %w", identity, res.err)
		}
		return res.client, nil
	case <-ctx.Done():
		_ = conn.Close() // force-close to unblock the handshake goroutine
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("ssh: dial %s: handshake timeout: %w", identity, ctx.Err())
		}
		return nil, fmt.Errorf("ssh: dial %s: %w", identity, ctx.Err())
	}
}

// closeOnceConn forwards Close to the wrapped conn exactly once. ssh.NewClientConn
// also closes the conn when the handshake fails, which would otherwise double
// with our own force-close on ctx expiry.
type closeOnceConn struct {
	net.Conn
	once sync.Once
	err  error
}

func (c *closeOnceConn) Close() error {
	c.once.Do(func() { c.err = c.Conn.Close() })
	return c.err
}
