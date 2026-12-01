package tmux

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRemoteRunner is a remote CommandRunner whose Start hands back in-memory pipes
// and counts calls to the returned wait func (the pool-reference release).
type fakeRemoteRunner struct {
	stdoutW *io.PipeWriter
	waits   atomic.Int32
}

func (f *fakeRemoteRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	return nil, nil
}
func (f *fakeRemoteRunner) IsRemote() bool { return true }
func (f *fakeRemoteRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	stdoutR, stdoutW := io.Pipe()
	stdinR, stdinW := io.Pipe()
	go func() { _, _ = io.Copy(io.Discard, stdinR) }()
	f.stdoutW = stdoutW
	return stdinW, stdoutR, func() error { f.waits.Add(1); return nil }, nil
}

func newRemoteExitTestSession(t *testing.T) (*TmuxSession, *fakeRemoteRunner) {
	t.Helper()
	runner := &fakeRemoteRunner{}
	sess := &TmuxSession{
		sanitizedName:          "remote_exit_reap",
		runner:                 runner,
		controlModeSubscribers: make(map[string]*controlModeSubscriber),
	}
	if err := sess.StartControlMode(); err != nil {
		t.Fatalf("StartControlMode: %v", err)
	}
	return sess, runner
}

func requireWaitCalledOnce(t *testing.T, runner *fakeRemoteRunner) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if runner.waits.Load() >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := runner.waits.Load(); got != 1 {
		t.Fatalf("wait() called %d times after the remote control mode exited on its own, want exactly 1", got)
	}
}

func TestRemoteControlMode_should_ReapProc_When_RemoteSendsExit(t *testing.T) {
	_, runner := newRemoteExitTestSession(t)
	_, _ = runner.stdoutW.Write([]byte("%exit\n"))
	_ = runner.stdoutW.Close()
	requireWaitCalledOnce(t, runner)
}

func TestRemoteControlMode_should_WaitOnce_When_UnilateralExitThenStop(t *testing.T) {
	sess, runner := newRemoteExitTestSession(t)
	_, _ = runner.stdoutW.Write([]byte("%exit\n"))
	_ = runner.stdoutW.Close()
	requireWaitCalledOnce(t, runner)

	_ = sess.StopControlMode()
	time.Sleep(150 * time.Millisecond)
	if got := runner.waits.Load(); got != 1 {
		t.Fatalf("wait() called %d times after exit then Stop, want exactly 1", got)
	}
}

func TestRemoteControlMode_should_WaitOnce_When_StopThenStdoutCloses(t *testing.T) {
	sess, runner := newRemoteExitTestSession(t)
	_ = sess.StopControlMode()
	_ = runner.stdoutW.Close()
	time.Sleep(150 * time.Millisecond)
	if got := runner.waits.Load(); got != 1 {
		t.Fatalf("wait() called %d times after Stop then stdout close, want exactly 1", got)
	}
}

func TestRemoteControlMode_should_ReapProc_When_StdoutHitsEOF(t *testing.T) {
	sess, runner := newRemoteExitTestSession(t)
	_ = sess
	_ = runner.stdoutW.Close()
	requireWaitCalledOnce(t, runner)
}
