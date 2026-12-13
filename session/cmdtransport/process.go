package cmdtransport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

// Options configures Start.
type Options struct {
	// Dir is the working directory; empty means a neutral directory (os.TempDir).
	Dir string
	// Env is the complete child environment (build it with AllowedEnv). Nil means no variables.
	Env []string
	// Detached makes the process outlive ctx: ctx bounds only startup and the
	// handle's Close is the sole stop. When false, cancelling ctx kills the group.
	Detached bool
}

// Process is a started wrapper. Stdin and Stdout are pipes owned by the
// caller; Stdout reads to EOF even after the child has been reaped, because
// the pipe is not tied to cmd.Wait. Exactly one goroutine waits on the child,
// so no zombie remains even if the caller never calls Wait.
type Process struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser

	stderr *StderrRing
	cancel context.CancelFunc
	done   chan struct{}

	pid       int
	closeOnce sync.Once
	waitErr   error
}

// Start launches argv (argv[0] must be an absolute path, see ResolveBinary)
// in its own process group with an allow-listed environment.
func Start(ctx context.Context, argv []string, opts Options) (*Process, error) {
	if len(argv) == 0 || !filepath.IsAbs(argv[0]) {
		return nil, errors.New("cmdtransport: argv[0] must be an absolute path")
	}
	runCtx := ctx
	if opts.Detached {
		runCtx = context.WithoutCancel(ctx)
	}
	runCtx, cancel := context.WithCancel(runCtx)

	cmd := safeexec.CommandContextPG(runCtx, argv[0], argv[1:]...)
	cmd.Dir = opts.Dir
	if cmd.Dir == "" {
		cmd.Dir = os.TempDir()
	}
	cmd.Env = append([]string{}, opts.Env...)
	ring := NewStderrRing(StderrLimit)
	cmd.Stderr = ring

	// Raw os pipes keep stdout readable after the reaper's Wait returns.
	inR, inW, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("cmdtransport: stdin pipe: %w", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = inR.Close()
		_ = inW.Close()
		return nil, fmt.Errorf("cmdtransport: stdout pipe: %w", err)
	}
	cmd.Stdin = inR
	cmd.Stdout = outW

	err = cmd.Start()
	_ = inR.Close()
	_ = outW.Close()
	if err != nil {
		cancel()
		_ = inW.Close()
		_ = outR.Close()
		return nil, fmt.Errorf("cmdtransport: start %s: %w", filepath.Base(argv[0]), err)
	}

	p := &Process{Stdin: inW, Stdout: outR, stderr: ring, cancel: cancel, done: make(chan struct{}), pid: cmd.Process.Pid}
	go func() {
		p.waitErr = cmd.Wait()
		cancel()
		close(p.done)
	}()
	return p, nil
}

// Done is closed once the child has been reaped.
func (p *Process) Done() <-chan struct{} { return p.done }

// Wait blocks until the child is reaped and returns its exit error. It may be called any number of times.
func (p *Process) Wait() error {
	<-p.done
	return p.waitErr
}

// StderrTail returns the last StderrLimit bytes the child wrote to stderr.
func (p *Process) StderrTail() []byte { return p.stderr.Bytes() }

// Close closes stdin, signals the process group (SIGTERM, then SIGKILL after
// safeexec's grace), waits for the reaper and closes stdout. Safe to call repeatedly.
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		_ = p.Stdin.Close()
		p.cancel()
		<-p.done
		_ = p.Stdout.Close()
	})
	return nil
}

// cmdPid is the child's pid, for tests that assert it was reaped.
func (p *Process) cmdPid() int { return p.pid }
