package sshtransport

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/executor/safeexec"

	"github.com/tstapler/stapler-squad/session/tmux"
)

// startCountingRunner counts piped Start calls: control mode on a remote
// session must go through the runner, not a local subprocess.
type startCountingRunner struct {
	tmux.CommandRunner
	starts atomic.Int32
}

func (r *startCountingRunner) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	r.starts.Add(1)
	return r.CommandRunner.Start(ctx, dir, name, args...)
}

// TestStartRemoteControlMode_TerminalRoundTrip is Task 4.4.1g's integration
// test: a client (SendInputViaControlMode, standing in for a browser client
// typing a character over StreamTerminal/streamViaControlMode) sends a byte
// through a REMOTE tmux control-mode connection (real in-process test sshd +
// real tmux server, per this package's remote_session_test.go
// pattern), and the resulting output is verified two independent ways:
//
//  1. It arrives back over the SAME control-mode connection's subscriber
//     channel as the tmux %output notification streamViaControlMode's output
//     goroutine forwards to the client as a TerminalData message -- the same
//     round-trip shape a local session produces (Story 4.4.1's acceptance
//     criterion).
//  2. It is independently visible via "tmux capture-pane" run over a SECOND,
//     separate SSH dial (a fresh SSHRunner/pool, not the one under test) --
//     proving the byte really reached the remote tmux pane, not just this
//     process's own in-memory bookkeeping.
func TestStartRemoteControlMode_TerminalRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available, skipping real tmux test")
	}
	f := newRoundTripFixture(t)

	// Bounded: a control-mode command gets no reply if the tmux client dies, and an
	// unbounded wait outlives the CI job budget, so no stack dump is printed.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	f.startSharedControlMode(ctx, t)

	subscriberID, updateCh := f.sess.SubscribeToControlModeUpdates()
	defer f.sess.UnsubscribeFromControlModeUpdates(subscriberID)

	const marker = "Q"
	if err := f.sess.SendInputViaControlMode(ctx, []byte(marker)); err != nil {
		t.Fatalf("SendInputViaControlMode() error = %v", err)
	}

	// 1. The byte comes back over the control-mode connection's own subscriber channel.
	waitForEcho(t, updateCh, marker)
	// 2. It really reached the remote pane, seen over a second, independent SSH dial.
	f.waitForPaneContent(ctx, t, marker)
	f.stopBothAndCheckRefs(t)
}

type roundTripFixture struct {
	srv      *testSSHServer
	cfg      ssh.ClientConfig
	pool     *SSHClientPool
	recorder *startCountingRunner
	socket   string
	sess     *tmux.TmuxSession
}

func newRoundTripFixture(t *testing.T) *roundTripFixture {
	t.Helper()
	srv := startRealExecTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	runner := newTestSSHRunner(t, "cm-roundtrip", srv.Addr, cfg, WithSSHClientPool(pool))

	socket := fmt.Sprintf("test_cm_roundtrip_%d_%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = safeexec.CommandContext(ctx, tmux.Binary(), "-L", socket, "kill-server").Run()
	})

	// "cat" echoes its stdin back to the pane, so a byte sent via SendInputViaControlMode
	// produces visible output without depending on a shell's line editing.
	recorder := &startCountingRunner{CommandRunner: runner}
	sess := tmux.NewTmuxSessionWithServerSocket("cm-roundtrip-session", "cat", tmux.TmuxPrefix, socket, tmux.WithCommandRunner(recorder), tmux.WithRegistry(nil))
	return &roundTripFixture{srv: srv, cfg: cfg, pool: pool, recorder: recorder, socket: socket, sess: sess}
}

// startSharedControlMode creates the remote session and starts control mode twice.
func (f *roundTripFixture) startSharedControlMode(ctx context.Context, t *testing.T) {
	t.Helper()
	if err := f.sess.EnsureRemoteSession(ctx, t.TempDir()); err != nil {
		t.Fatalf("EnsureRemoteSession() error = %v", err)
	}
	if err := f.sess.StartControlMode(); err != nil {
		t.Fatalf("StartControlMode() error = %v", err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			_ = f.sess.StopControlMode()
			_ = f.sess.StopControlMode()
		}
	})

	// A second caller shares the running channel; a second piped Start would mean the
	// session did not keep the remote process it has to stop later.
	if err := f.sess.StartControlMode(); err != nil {
		t.Fatalf("second StartControlMode() error = %v", err)
	}
	if got := f.recorder.starts.Load(); got != 1 {
		t.Fatalf("two StartControlMode() calls started %d piped commands on the remote runner, want 1", got)
	}
}

func waitForEcho(t *testing.T, updateCh <-chan []byte, marker string) {
	t.Helper()
	var seen strings.Builder
	deadline := time.After(10 * time.Second)
	for !strings.Contains(seen.String(), marker) {
		select {
		case data, ok := <-updateCh:
			if !ok {
				t.Fatal("control mode update channel closed before the echoed byte arrived")
			}
			seen.Write(data)
		case <-deadline:
			t.Fatalf("timed out waiting for %q to echo back over the control-mode connection; saw: %q", marker, seen.String())
		}
	}
}

// waitForPaneContent polls "tmux capture-pane" through its own pool and connection,
// not the ones under test.
func (f *roundTripFixture) waitForPaneContent(ctx context.Context, t *testing.T, marker string) {
	t.Helper()
	verifyPool := NewSSHClientPool()
	t.Cleanup(func() {
		if client, ok := verifyPool.Peek("cm-roundtrip-verify"); ok {
			_ = client.Close()
		}
	})
	verifyRunner := newTestSSHRunner(t, "cm-roundtrip-verify", f.srv.Addr, f.cfg, WithSSHClientPool(verifyPool))

	captureArgs := tmux.Socket(f.socket).Args("capture-pane", "-p", "-t", f.sess.GetSanitizedName())
	captureName, captureArgs := tmux.WrapRemoteCommand(tmux.Binary(), captureArgs)

	deadline := time.Now().Add(10 * time.Second)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var paneContent string
	for {
		out, err := verifyRunner.Run(ctx, "", captureName, captureArgs...)
		if err == nil {
			paneContent = string(out)
			if strings.Contains(paneContent, marker) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q to appear in remote tmux capture-pane (over a second, independent SSH dial); last content: %q, last err: %v", marker, paneContent, err)
		}
		<-tick.C
	}
}

// stopBothAndCheckRefs: only the last of the two paired stops closes the channel
// and returns its pool reference.
func (f *roundTripFixture) stopBothAndCheckRefs(t *testing.T) {
	t.Helper()
	if err := f.sess.StopControlMode(); err != nil {
		t.Fatalf("first StopControlMode() error = %v", err)
	}
	if got := f.pool.RefCount("cm-roundtrip"); got != 1 {
		t.Fatalf("pool refs after one of two stops = %d, want 1 (channel still shared)", got)
	}
	if err := f.sess.StopControlMode(); err != nil {
		t.Fatalf("second StopControlMode() error = %v", err)
	}
	if got := f.pool.RefCount("cm-roundtrip"); got != 0 {
		t.Fatalf("pool refs after both stops = %d, want 0 (SSH channel leaked)", got)
	}
}
