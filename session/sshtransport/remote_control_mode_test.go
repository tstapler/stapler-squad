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

	// "cat" as the pane's program: it echoes anything written to its stdin
	// straight back out to its stdout (the pane), so a byte sent via
	// SendInputViaControlMode is guaranteed to produce visible pane output,
	// independent of any real shell's own line-editing/echo behavior.
	recorder := &startCountingRunner{CommandRunner: runner}
	sess := tmux.NewTmuxSessionWithServerSocket("cm-roundtrip-session", "cat", tmux.TmuxPrefix, socket, tmux.WithCommandRunner(recorder), tmux.WithRegistry(nil))

	// Bounded: a control-mode command gets no reply if the tmux client dies, and an
	// unbounded wait outlives the CI job budget, so no stack dump is printed.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	workDir := t.TempDir()
	if err := sess.EnsureRemoteSession(ctx, workDir); err != nil {
		t.Fatalf("EnsureRemoteSession() error = %v", err)
	}

	if err := sess.StartControlMode(); err != nil {
		t.Fatalf("StartControlMode() error = %v", err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			_ = sess.StopControlMode()
			_ = sess.StopControlMode()
		}
	})

	// A second caller shares the running channel; a second piped Start would mean the
	// session did not keep the remote process it has to stop later.
	if err := sess.StartControlMode(); err != nil {
		t.Fatalf("second StartControlMode() error = %v", err)
	}
	if got := recorder.starts.Load(); got != 1 {
		t.Fatalf("two StartControlMode() calls started %d piped commands on the remote runner, want 1", got)
	}

	subscriberID, updateCh := sess.SubscribeToControlModeUpdates()
	defer sess.UnsubscribeFromControlModeUpdates(subscriberID)

	const marker = "Q"
	if err := sess.SendInputViaControlMode(ctx, []byte(marker)); err != nil {
		t.Fatalf("SendInputViaControlMode() error = %v", err)
	}

	// 1. Verify the byte comes back over the control-mode connection's own
	// subscriber channel -- the same path streamViaControlMode's output
	// goroutine forwards to a real client as a TerminalData message.
	var seen strings.Builder
	deadline := time.After(10 * time.Second)
waitForEcho:
	for {
		select {
		case data, ok := <-updateCh:
			if !ok {
				t.Fatal("control mode update channel closed before the echoed byte arrived")
			}
			seen.Write(data)
			if strings.Contains(seen.String(), marker) {
				break waitForEcho
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q to echo back over the control-mode connection; saw: %q", marker, seen.String())
		}
	}

	// 2. Independently verify via "tmux capture-pane" over a SECOND, separate
	// SSH dial (its own pool, its own connection) -- not the connection under
	// test -- that the byte really reached the remote tmux pane.
	verifyPool := NewSSHClientPool()
	t.Cleanup(func() {
		if client, ok := verifyPool.Peek("cm-roundtrip-verify"); ok {
			_ = client.Close()
		}
	})
	verifyRunner := newTestSSHRunner(t, "cm-roundtrip-verify", srv.Addr, cfg, WithSSHClientPool(verifyPool))

	captureArgs := tmux.Socket(socket).Args("capture-pane", "-p", "-t", sess.GetSanitizedName())
	captureName, captureArgs := tmux.WrapRemoteCommand(tmux.Binary(), captureArgs)

	deadlineCapture := time.Now().Add(10 * time.Second)
	captureTick := time.NewTicker(50 * time.Millisecond)
	defer captureTick.Stop()
	var paneContent string
	for {
		out, err := verifyRunner.Run(ctx, "", captureName, captureArgs...)
		if err == nil {
			paneContent = string(out)
			if strings.Contains(paneContent, marker) {
				break
			}
		}
		if time.Now().After(deadlineCapture) {
			t.Fatalf("timed out waiting for %q to appear in remote tmux capture-pane (over a second, independent SSH dial); last content: %q, last err: %v", marker, paneContent, err)
		}
		<-captureTick.C
	}

	// The last of the two paired stops closes the channel and returns its pool reference.
	if err := sess.StopControlMode(); err != nil {
		t.Fatalf("first StopControlMode() error = %v", err)
	}
	if got := pool.RefCount("cm-roundtrip"); got != 1 {
		t.Fatalf("pool refs after one of two stops = %d, want 1 (channel still shared)", got)
	}
	if err := sess.StopControlMode(); err != nil {
		t.Fatalf("second StopControlMode() error = %v", err)
	}
	if got := pool.RefCount("cm-roundtrip"); got != 0 {
		t.Fatalf("pool refs after both stops = %d, want 0 (SSH channel leaked)", got)
	}
}
