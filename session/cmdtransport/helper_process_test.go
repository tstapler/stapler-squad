package cmdtransport

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const helperEnvKey = "CMDTRANSPORT_HELPER"

// helperArgv returns the argv that re-executes this test binary as a fake wrapper in mode.
func helperArgv(t testing.TB, mode string, args ...string) []string {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	return append([]string{exe, mode}, args...)
}

// helperEnv is the explicit child environment (no t.Setenv, no inherited variables).
func helperEnv() []string {
	env := []string{helperEnvKey + "=1"}
	if helperCoverDir != "" {
		env = append(env, "GOCOVERDIR="+helperCoverDir)
	}
	return env
}

func helperOpts() Options { return Options{Env: helperEnv()} }

// noisePattern is the deterministic byte stream the stderr-noise mode writes.
func noisePattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('a' + i%23)
	}
	return b
}

// runHelper emulates a wrapper. Modes:
//
//	echo                stdin -> stdout
//	banner              prints a banner on stdout, then echoes
//	lossy-exit          writes one stderr line and exits 1 (a wrapper flattening the remote status)
//	stderr-noise N      writes N bytes of noisePattern to stderr, exits 1
//	orphan              starts a grandchild that holds stdout open, prints "grandchild=<pid>", blocks
//	sleep               blocks forever (killed by signal)
//	silent              reads stdin to EOF and never writes
//	relay ADDR          copies stdio to and from a TCP address
//
// blockUntilKilled parks the helper until a signal kills it; the signal goroutine also keeps the
// runtime's all-goroutines-asleep detector from aborting a bare channel receive.
func blockUntilKilled() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
}

func runHelper(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "echo":
		_, _ = io.Copy(os.Stdout, os.Stdin)
	case "banner":
		_, _ = os.Stdout.WriteString("WELCOME TO THE WRAPPER\n")
		_, _ = io.Copy(os.Stdout, os.Stdin)
	case "lossy-exit":
		_, _ = os.Stderr.WriteString("wrapper: remote command failed\n")
		return 1
	case "stderr-noise":
		n, _ := strconv.Atoi(args[1])
		_, _ = os.Stderr.Write(noisePattern(n))
		return 1
	case "orphan":
		exe, _ := os.Executable()
		gc := exec.Command(exe, "sleep") //nolint:norawexec test helper deliberately leaks an orphan grandchild; no ctx owns it
		gc.Env = helperEnv()
		gc.Stdout = os.Stdout
		if err := gc.Start(); err != nil {
			return 3
		}
		_, _ = os.Stdout.WriteString("grandchild=" + strconv.Itoa(gc.Process.Pid) + "\n")
		blockUntilKilled()
	case "sleep":
		blockUntilKilled()
	case "silent":
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "relay":
		c, err := net.Dial("tcp", args[1])
		if err != nil {
			return 4
		}
		go func() { _, _ = io.Copy(c, os.Stdin); _ = c.(*net.TCPConn).CloseWrite() }()
		_, _ = io.Copy(os.Stdout, c)
	default:
		return 2
	}
	return 0
}

func TestHelperWrapper_should_EmulateLossyExitStderrNoiseOrphanAndBanner_When_ModeSelected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	p, err := Start(ctx, helperArgv(t, "lossy-exit"), helperOpts())
	require.NoError(t, err)
	var exitErr *exec.ExitError
	require.ErrorAs(t, p.Wait(), &exitErr)
	assert.Equal(t, 1, exitErr.ExitCode())
	assert.Equal(t, "wrapper: remote command failed\n", string(p.StderrTail()))
	require.NoError(t, p.Close())

	p, err = Start(ctx, helperArgv(t, "stderr-noise", "100"), helperOpts())
	require.NoError(t, err)
	_ = p.Wait()
	assert.Equal(t, noisePattern(100), p.StderrTail())
	require.NoError(t, p.Close())

	p, err = Start(ctx, helperArgv(t, "banner"), helperOpts())
	require.NoError(t, err)
	br := bufio.NewReader(p.Stdout)
	line, err := br.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "WELCOME TO THE WRAPPER\n", line)
	require.NoError(t, p.Close())

	p, err = Start(ctx, helperArgv(t, "orphan"), helperOpts())
	require.NoError(t, err)
	line, err = bufio.NewReader(p.Stdout).ReadString('\n')
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix([]byte(line), []byte("grandchild=")), line)
	require.NoError(t, p.Close())
}
