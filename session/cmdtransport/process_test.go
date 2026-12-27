package cmdtransport

import (
	"bufio"
	"context"
	"io"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStart_should_KillGroupAndReturnFromWait_When_CtxCancelledWithGrandchildHoldingStdout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, err := Start(ctx, helperArgv(t, "orphan"), helperOpts())
	require.NoError(t, err)
	br := bufio.NewReader(p.Stdout)
	_, err = br.ReadString('\n')
	require.NoError(t, err, "child reports its grandchild")

	cancel()
	// EOF only arrives once every holder of the stdout pipe, grandchild included, is gone.
	_, err = io.ReadAll(br)
	require.NoError(t, err)
	assert.Error(t, p.Wait(), "terminated by signal")
	require.NoError(t, p.Close())
}

func TestStart_should_LeaveZeroZombies_When_CtxCancelledWithoutCallerWait(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, err := Start(ctx, helperArgv(t, "sleep"), helperOpts())
	require.NoError(t, err)
	pid := p.cmdPid()

	cancel()
	<-p.Done() // the reaper alone waited; the test never calls Wait
	assert.ErrorIs(t, syscall.Kill(pid, 0), syscall.ESRCH, "a zombie would still answer signal 0")
	require.NoError(t, p.Close())
}

func TestStart_should_CloseStdinThenTerminateGroup_When_CloseCalledOnDetachedHandle(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	p, err := Start(ctx, helperArgv(t, "sleep"), Options{Env: helperEnv(), Detached: true})
	require.NoError(t, err)
	cancel() // a detached handle ignores the caller ctx
	select {
	case <-p.Done():
		t.Fatal("detached process died with the caller ctx")
	default:
	}
	require.NoError(t, p.Close())
	<-p.Done()
	_, err = p.Stdin.Write([]byte("x"))
	assert.Error(t, err, "stdin is closed")
	require.NoError(t, p.Close(), "Close is idempotent")
}

func TestStart_should_ExitOnItsOwnAndStayReadable_When_StdinClosedAndNoCancel(t *testing.T) {
	t.Parallel()
	p, err := Start(context.Background(), helperArgv(t, "echo"), helperOpts())
	require.NoError(t, err)
	_, err = p.Stdin.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, p.Stdin.Close())
	require.NoError(t, p.Wait())
	got, err := io.ReadAll(p.Stdout) // reaped, yet buffered output is intact
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
	require.NoError(t, p.Close())
}

func TestStart_should_RejectRelativeArgv0AndMissingBinary_When_StartFails(t *testing.T) {
	t.Parallel()
	_, err := Start(context.Background(), []string{"sh"}, Options{})
	assert.Error(t, err)
	_, err = Start(context.Background(), nil, Options{})
	assert.Error(t, err)
	_, err = Start(context.Background(), []string{"/nonexistent/wrapper"}, Options{})
	assert.Error(t, err)
}
