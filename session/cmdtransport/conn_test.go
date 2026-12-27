package cmdtransport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// fakeClock fires AfterFunc callbacks synchronously when Advance passes their due time.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	due     time.Time
	f       func()
	stopped bool
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1_000_000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{due: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		was := !t.stopped
		t.stopped = true
		return was
	}
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var fire []func()
	for _, t := range c.timers {
		if !t.stopped && !t.due.After(c.now) {
			t.stopped = true
			fire = append(fire, t.f)
		}
	}
	c.mu.Unlock()
	for _, f := range fire {
		f()
	}
}

func TestProcessConn_should_EchoThenCloseGroupAndReportClosed_When_WrittenAndClosed(t *testing.T) {
	t.Parallel()
	c, err := StartProcessConn(context.Background(), helperArgv(t, "echo"), ConnOptions{Options: helperOpts()})
	require.NoError(t, err)

	_, err = c.Write([]byte("abc"))
	require.NoError(t, err)
	buf := make([]byte, 3)
	_, err = io.ReadFull(c, buf)
	require.NoError(t, err)
	assert.Equal(t, "abc", string(buf))

	require.NoError(t, c.Close())
	<-c.Process().Done()
	_, err = c.Read(buf)
	assert.True(t, errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF), "got %v", err)
	_, err = c.Write([]byte("x"))
	assert.Error(t, err)
	assert.Equal(t, "process", c.RemoteAddr().String())
}

func TestProcessConnRead_should_ReturnTimeoutNetError_When_ReadDeadlinePassesOnFakeClock(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	c, err := StartProcessConn(context.Background(), helperArgv(t, "silent"), ConnOptions{Options: helperOpts(), Clock: clock})
	require.NoError(t, err)
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SetReadDeadline(clock.Now().Add(50*time.Millisecond)))
	errc := make(chan error, 1)
	go func() {
		_, err := c.Read(make([]byte, 1))
		errc <- err
	}()
	clock.Advance(50 * time.Millisecond)

	err = <-errc
	var ne net.Error
	require.ErrorAs(t, err, &ne)
	assert.True(t, ne.Timeout())
}

func TestProcessConnRead_should_SucceedAfterDeadlineCleared_When_DeadlineResetToZero(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	c, err := StartProcessConn(context.Background(), helperArgv(t, "echo"), ConnOptions{Options: helperOpts(), Clock: clock})
	require.NoError(t, err)
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SetDeadline(clock.Now().Add(time.Second)))
	require.NoError(t, c.SetDeadline(time.Time{}))
	clock.Advance(time.Hour) // the cancelled timer must not fire

	_, err = c.Write([]byte("ok"))
	require.NoError(t, err)
	buf := make([]byte, 2)
	_, err = io.ReadFull(c, buf)
	require.NoError(t, err)
	assert.Equal(t, "ok", string(buf))

	require.NoError(t, c.SetReadDeadline(clock.Now().Add(-time.Second)))
	_, err = c.Read(buf)
	var ne net.Error
	require.ErrorAs(t, err, &ne, "a deadline in the past times out at once")
	assert.True(t, ne.Timeout())
}

// serveSSH accepts one TCP connection and answers "exec exit 7" with status 7.
func serveSSH(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan struct{})
	t.Cleanup(func() { _ = ln.Close(); <-done })
	go func() {
		defer close(done)
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for nch := range chans {
			ch, chReqs, err := nch.Accept()
			if err != nil {
				return
			}
			for req := range chReqs {
				if req.Type == "exec" {
					_ = req.Reply(true, nil)
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
					_ = ch.Close()
					continue
				}
				_ = req.Reply(false, nil)
			}
		}
		_ = sconn.Wait()
	}()
	return ln.Addr().String()
}

func TestProcessConnHandshake_should_ReportExit7_When_InProcessSshServerRelayedByHelper(t *testing.T) {
	t.Parallel()
	addr := serveSSH(t)
	conn, err := StartProcessConn(context.Background(), helperArgv(t, "relay", addr), ConnOptions{Options: helperOpts()})
	require.NoError(t, err)

	cc, chans, reqs, err := ssh.NewClientConn(conn, "stdio.test.invalid:22", &ssh.ClientConfig{
		User:            "u",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // #nosec G106 -- test-only in-process server
	})
	require.NoError(t, err)
	client := ssh.NewClient(cc, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	require.NoError(t, err)
	err = sess.Run("exit 7")
	var exit *ssh.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 7, exit.ExitStatus())
}
