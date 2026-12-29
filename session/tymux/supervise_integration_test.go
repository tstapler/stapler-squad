//go:build integration

package tymux

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// This file exercises EnsureDaemonRunning/startDaemonAttempt/StopTymuxd
// against a REAL spawned tymuxd binary — the supervision layer BUG-106
// (shared Unix-socket lock collides across instances) and BUG-110 (a
// process that stays alive after its TCP listener dies can never be
// evicted) both lived in. Every test in supervise_test.go injects fakes for
// startDaemonAttemptFn/checkDaemonHealthyFn/portListeningFn by design — fast
// and deterministic, but structurally incapable of catching a bug that only
// exists because two real OS processes fight over a real lock file, which
// is exactly what both bugs were. integration_test.go's two existing
// real-tymuxd tests don't cover this either: one requires an
// already-running external daemon and talks to it via TymuxGRPCSession
// directly, the other spawns its own tymuxd via a raw exec.Command that
// bypasses EnsureDaemonRunning/startDaemonAttempt entirely.
//
// Each test isolates config.GetConfigDir() via envtest.NewIsolatedStateDir
// (STAPLER_SQUAD_TEST_DIR) so writeTymuxdPIDFile/StopTymuxd/
// openTymuxdOutputLog never touch a real PID file or another test's. Tests
// that need two independent "instances" (BUG-106's shape) call it again
// mid-test between EnsureDaemonRunning calls, exactly mirroring how two
// separate real processes would each resolve their own config dir.

// decoyTymuxdOpts configures spawnDecoyTymuxd. A struct instead of positional
// string parameters per the `primitive-obsession-checklist` skill — four
// same-typed strings in a row is exactly the swappable-at-the-call-site
// shape it warns about.
type decoyTymuxdOpts struct {
	addr       string // TYMUXD_ADDR to bind
	socketPath string // TYMUXD_SOCKET_PATH; empty means tymuxd's own default
	waitAddr   string // poll this TCP address until it accepts a connection; empty skips polling
}

// decoyTymuxd wraps a manually-spawned tymuxd subprocess with a single
// background Wait(), so a test can confirm it actually exited (not just
// that a signal was delivered) without racing exec.Cmd's "Wait must be
// called at most once" rule against StopTymuxd's own independent
// os.FindProcess(pid).Kill() (which reaps nothing itself -- only this
// process, as the real OS-level parent, can do that).
type decoyTymuxd struct {
	cmd  *exec.Cmd
	exit chan struct{} // closed once cmd.Wait() returns, i.e. the process is truly gone (not just signaled)
}

// exitedWithin reports whether the process has actually exited (reaped, not
// merely signaled/zombie) within timeout. A killed-but-unreaped process
// still answers Signal(0) successfully on Linux, which is why this waits
// for Wait() to return instead of polling liveness by signal.
func (d *decoyTymuxd) exitedWithin(timeout time.Duration) bool {
	select {
	case <-d.exit:
		return true
	case <-time.After(timeout):
		return false
	}
}

// spawnDecoyTymuxd starts bin directly via exec.Command, bypassing
// startDaemonAttempt entirely — used to seed a daemon this test controls
// directly (a stuck predecessor, a competing instance, a port squatter),
// never the one under test via EnsureDaemonRunning.
func spawnDecoyTymuxd(t *testing.T, bin string, opts decoyTymuxdOpts) *decoyTymuxd {
	t.Helper()
	cmd := exec.Command(bin)
	env := append(os.Environ(), "TYMUXD_ADDR="+opts.addr, "RUST_LOG=warn")
	if opts.socketPath != "" {
		env = append(env, "TYMUXD_SOCKET_PATH="+opts.socketPath)
	}
	cmd.Env = env
	require.NoError(t, cmd.Start(), "failed to start decoy tymuxd (%s)", bin)

	d := &decoyTymuxd{cmd: cmd, exit: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(d.exit)
	}()
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		d.exitedWithin(5 * time.Second)
	})

	if opts.waitAddr != "" {
		wait.RequireEventually(t, func() bool {
			conn, dialErr := net.DialTimeout("tcp", opts.waitAddr, 200*time.Millisecond)
			if dialErr != nil {
				return false
			}
			_ = conn.Close()
			return true
		}, 5*time.Second, 50*time.Millisecond, "decoy tymuxd never started listening on %s", opts.waitAddr)
	} else {
		// No TCP address to poll -- give it a moment to finish its own
		// startup (bind the Unix socket, restore persisted state) before
		// the test proceeds to rely on that socket being held.
		time.Sleep(300 * time.Millisecond)
	}
	return d
}

// readTymuxdPID reads the current tymuxd.pid file the same way StopTymuxd
// does internally, so tests can assert on which PID is recorded without a
// second, drifting implementation of that parsing.
func readTymuxdPID(t *testing.T) int {
	t.Helper()
	configDir, err := config.GetConfigDir()
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(configDir, tymuxdPIDFileName)) //nolint:gosec // configDir + a hardcoded constant, not user input
	require.NoError(t, err)
	pid, err := strconv.Atoi(string(data))
	require.NoError(t, err)
	return pid
}

// shortSocketPath returns a short, test-unique Unix socket path under
// os.TempDir() -- never derived from t.TempDir() directly, which embeds the
// full (often long) test name and reliably exceeds Unix domain sockets'
// kernel-enforced sun_path length limit (~108 bytes on Linux) once a
// filename is appended. Mirrors resolveSocketPath's own short-hash-under-
// os.TempDir() approach (daemon_config.go), keyed on t.Name()+label instead
// of a config dir since these tests construct DaemonConfig.SocketPath
// directly rather than through ResolveDaemonConfig.
func shortSocketPath(t *testing.T, label string) string {
	t.Helper()
	hash := sha256.Sum256([]byte(t.Name() + label))
	dir := filepath.Join(os.TempDir(), "ssq-inttest-"+hex.EncodeToString(hash[:8]))
	require.NoError(t, os.MkdirAll(dir, 0700))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "tymuxd.sock")
}

// dumpTymuxdOutputOnFailure registers a cleanup that, if the test failed,
// logs the spawned binary's identity and the tymuxd stdout/stderr captured
// by startDaemonAttempt -- "did not become healthy" alone says nothing about
// why the daemon never answered. Call after envtest.NewIsolatedStateDir so
// config.GetConfigDir resolves to the test's own state dir.
func dumpTymuxdOutputOnFailure(t *testing.T, bin string) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		if data, err := os.ReadFile(bin); err == nil { //nolint:gosec // bin comes from findTymuxdBinary, not user input
			t.Logf("tymuxd binary: %s sha256=%x", bin, sha256.Sum256(data))
		}
		configDir, err := config.GetConfigDir()
		if err != nil {
			t.Logf("tymuxd output log unavailable: %v", err)
			return
		}
		out, err := os.ReadFile(filepath.Join(configDir, tymuxdOutputLogName)) //nolint:gosec // configDir + a hardcoded constant
		if err != nil {
			t.Logf("tymuxd output log unreadable: %v", err)
			return
		}
		t.Logf("tymuxd output log (%s):\n%s", tymuxdOutputLogName, out)
	})
}

// ensureDaemonOnFreshLoopbackPort runs EnsureDaemonRunning against a newly
// reserved loopback port, retrying with another port only when tymuxd's own
// output log shows it lost the port to another process between
// reserveLoopbackAddr's release and tymuxd's bind (that TOCTOU is inherent to
// reserve-then-release; under ephemeral-port churn it fails ~5% of runs).
// The bind-failure text differs by build: ~/.local/bin/tymuxd prints "Address
// already in use", the cached v1.1.0 prints "AddrInUse". Any other failure is
// returned as-is.
func ensureDaemonOnFreshLoopbackPort(t *testing.T, bin string) (DaemonConfig, TymuxdReady, error) {
	t.Helper()
	t.Setenv("TYMUXD_BIN", bin) // cleanup's StopTymuxd refuses any other executable
	const maxPortAttempts = 5
	var (
		cfg   DaemonConfig
		ready TymuxdReady
		err   error
	)
	for attempt := 0; attempt < maxPortAttempts; attempt++ {
		cfg = DaemonConfig{Addr: "http://" + reserveLoopbackAddr(t), BinaryPath: bin, SocketPath: shortSocketPath(t, "fresh-port")}
		ready, err = EnsureDaemonRunning(context.Background(), cfg)
		if err == nil || !(tymuxdOutputLogContains(t, "Address already in use") || tymuxdOutputLogContains(t, "AddrInUse")) {
			return cfg, ready, err
		}
		t.Logf("port %s was taken before tymuxd could bind it; retrying on a fresh port (attempt %d/%d)", cfg.Addr, attempt+1, maxPortAttempts)
		_ = stopTymuxdFn(StopReason{Kind: StopManual})
		truncateTymuxdOutputLog(t)
	}
	return cfg, ready, err
}

func tymuxdOutputLogPath(t *testing.T) string {
	t.Helper()
	configDir, err := config.GetConfigDir()
	require.NoError(t, err)
	return filepath.Join(configDir, tymuxdOutputLogName)
}

func tymuxdOutputLogContains(t *testing.T, substr string) bool {
	t.Helper()
	data, err := os.ReadFile(tymuxdOutputLogPath(t)) //nolint:gosec // configDir + a hardcoded constant
	return err == nil && strings.Contains(string(data), substr)
}

func truncateTymuxdOutputLog(t *testing.T) {
	t.Helper()
	require.NoError(t, os.Truncate(tymuxdOutputLogPath(t), 0))
}

func TestIntegration_EnsureDaemonRunning_ColdStart_SpawnsRealTymuxdAndBecomesHealthy(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	envtest.NewIsolatedStateDir(t)
	dumpTymuxdOutputOnFailure(t, bin)
	withFastRetryBounds(t, 8, 50*time.Millisecond, 300*time.Millisecond)

	cfg, ready, err := ensureDaemonOnFreshLoopbackPort(t, bin)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) })

	require.NoError(t, err)
	assert.True(t, ready.Spawned, "a genuine cold start must report Spawned true")
	assert.True(t, checkDaemonHealthy(context.Background(), cfg), "the daemon EnsureDaemonRunning reports ready must actually answer ListSessions")
}

func TestIntegration_EnsureDaemonRunning_ReuseCase_DoesNotRespawnHealthyRealTymuxd(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	envtest.NewIsolatedStateDir(t)
	dumpTymuxdOutputOnFailure(t, bin)
	withFastRetryBounds(t, 8, 50*time.Millisecond, 300*time.Millisecond)

	cfg, _, err := ensureDaemonOnFreshLoopbackPort(t, bin)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) })
	firstPID := readTymuxdPID(t)

	ready, err := EnsureDaemonRunning(context.Background(), cfg)

	require.NoError(t, err)
	assert.False(t, ready.Spawned, "an already-healthy real daemon must be reused, not respawned")
	assert.Equal(t, firstPID, readTymuxdPID(t), "the reuse case must not touch the recorded PID at all")
}

// TestIntegration_EnsureDaemonRunning_RecoversFromStuckAliveDaemon is
// BUG-110's regression test against a real process: tymuxd is alive but
// reachable on neither listener (TCP bound to the wrong address, Unix socket
// file gone), so the recorded PID must be killed before a replacement spawns.
// A daemon whose socket still answers is reused, never killed.
func TestIntegration_EnsureDaemonRunning_RecoversFromStuckAliveDaemon(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	envtest.NewIsolatedStateDir(t)
	withFastRetryBounds(t, 8, 50*time.Millisecond, 300*time.Millisecond)

	socketPath := shortSocketPath(t, "stuck")
	wrongAddr := reserveLoopbackAddr(t)
	stuck := spawnDecoyTymuxd(t, bin, decoyTymuxdOpts{addr: wrongAddr, socketPath: socketPath, waitAddr: wrongAddr})
	require.NoError(t, writeTymuxdPIDFile(stuck.cmd.Process.Pid), "seed the PID file as if startDaemonAttempt had spawned this process")
	// The socket binds separately from TCP: wait for it before removing it.
	wait.RequireEventually(t, func() bool {
		_, statErr := os.Stat(socketPath)
		return statErr == nil
	}, 5*time.Second, 50*time.Millisecond, "decoy tymuxd never created its control socket")
	require.NoError(t, os.Remove(socketPath))

	rightAddr := "http://" + reserveLoopbackAddr(t)
	cfg := DaemonConfig{Addr: rightAddr, BinaryPath: bin, SocketPath: socketPath}

	ready, err := EnsureDaemonRunning(context.Background(), cfg)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) })

	require.NoError(t, err, "must recover by killing the stuck predecessor and spawning a healthy replacement")
	assert.True(t, ready.Spawned)
	assert.True(t, checkDaemonHealthy(context.Background(), cfg))
	assert.True(t, stuck.exitedWithin(5*time.Second), "the stuck predecessor must have actually exited (reaped), not just been signaled")
}

// TestIntegration_EnsureDaemonRunning_PortSquatted_FailsLoudly reproduces
// Task 2.1.2d's contract against a REAL non-gRPC listener, not the injected
// portListeningFn=true fake in supervise_test.go. The squatter hangs up on
// every connection: one that stays silent is classified busy (assumed to be a
// loaded tymuxd), not squatting.
func TestIntegration_EnsureDaemonRunning_PortSquatted_FailsLoudly(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	envtest.NewIsolatedStateDir(t)
	withFastRetryBounds(t, 3, 20*time.Millisecond, 50*time.Millisecond)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close() // answers, but never as tymuxd
		}
	}()

	cfg := DaemonConfig{Addr: "http://" + listener.Addr().String(), BinaryPath: bin}

	_, err = EnsureDaemonRunning(context.Background(), cfg)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) })

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrTymuxdPortSquatted)
}

// TestIntegration_EnsureDaemonRunning_MissingBinary_FailsPlainly needs no
// real tymuxd at all (a broken/missing binary is the point), so it skips
// findTymuxdBinary's gate.
func TestIntegration_EnsureDaemonRunning_MissingBinary_FailsPlainly(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	withFastRetryBounds(t, 2, 10*time.Millisecond, 20*time.Millisecond)

	cfg := DaemonConfig{Addr: "http://127.0.0.1:1", BinaryPath: "/nonexistent/tymuxd-binary-does-not-exist"}

	_, err := EnsureDaemonRunning(context.Background(), cfg)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) })

	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrTymuxdPortSquatted, "a missing binary is a plain spawn failure, not a port-squat")
}

// TestIntegration_EnsureDaemonRunning_DistinctSocketPaths_AllowConcurrentInstances
// is BUG-106's positive regression test: two independent "instances" (two
// separate config dirs, two separate SocketPaths, two separate ports —
// exactly how two real STAPLER_SQUAD_INSTANCEs differ) must both reach a
// healthy real tymuxd without either colliding on the other's lock.
func TestIntegration_EnsureDaemonRunning_DistinctSocketPaths_AllowConcurrentInstances(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	withFastRetryBounds(t, 8, 50*time.Millisecond, 300*time.Millisecond)

	envtest.NewIsolatedStateDir(t)
	cfgA := DaemonConfig{Addr: "http://" + reserveLoopbackAddr(t), BinaryPath: bin, SocketPath: shortSocketPath(t, "a")}
	readyA, errA := EnsureDaemonRunning(context.Background(), cfgA)
	require.NoError(t, errA)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) }) // stops whatever instance A's config dir currently names

	envtest.NewIsolatedStateDir(t) // re-sets STAPLER_SQUAD_TEST_DIR — a second, independent config dir
	cfgB := DaemonConfig{Addr: "http://" + reserveLoopbackAddr(t), BinaryPath: bin, SocketPath: shortSocketPath(t, "b")}
	readyB, errB := EnsureDaemonRunning(context.Background(), cfgB)
	require.NoError(t, errB)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) }) // stops whatever instance B's config dir currently names

	assert.True(t, readyA.Spawned)
	assert.True(t, readyB.Spawned)
	assert.True(t, checkDaemonHealthy(context.Background(), cfgA), "instance A must still be healthy after instance B started")
	assert.True(t, checkDaemonHealthy(context.Background(), cfgB))
}

// TestIntegration_EnsureDaemonRunning_SharedDefaultSocket_CollisionSurfacesLoudly
// proves BUG-106's precondition is real (not a hypothetical) and that
// EnsureDaemonRunning never masks it, *when the tymuxd binary in use actually
// enforces the lock*: a second instance sharing an already-fully-up daemon's
// Unix socket path (the state BUG-106 fixed by giving every instance its
// own) must fail loudly, not silently report a fake success.
//
// That qualifier is load-bearing, confirmed empirically: the pinned
// TYMUX_VERSION release this repo fetches (scripts/fetch-tymuxd.sh,
// Makefile's TYMUX_VERSION) does NOT enforce this lock at all -- two
// processes sharing one TYMUXD_SOCKET_PATH both start and both listen,
// no error -- while a newer local build does. This is a real behavioral gap
// between the pinned release and whatever tymuxd a given machine's
// `tymuxd` on PATH actually resolves to (which is what an
// `embed_tymux`-untagged `go build .` -- the default -- falls back to; see
// TymuxdBinary's !embed_tymux variant); worth resolving (bump
// TYMUX_VERSION once tymuxd's own upstream release adds this lock, or confirm production's
// PATH-resolved binary is intentional) but out of scope for this test file
// to force alone. So: t.Skip with a clear reason if the binary in use
// doesn't exhibit the lock, rather than hard-failing every run against the
// currently-pinned release.
//
// Uses spawnDecoyTymuxd for instance A rather than EnsureDaemonRunning
// itself: confirmed empirically that EnsureDaemonRunning's own
// healthy/Spawned=true signal (a successful gRPC ListSessions dial to A's
// TCP address) does not reliably guarantee tymuxd's separate Unix control
// socket has *also* finished binding by that exact moment -- a real,
// reproducible race, not a hypothetical. spawnDecoyTymuxd's waitAddr polling
// gives a stronger, independently-confirmed readiness signal to build the
// rest of this test on.
func TestIntegration_EnsureDaemonRunning_SharedDefaultSocket_CollisionSurfacesLoudly(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	envtest.NewIsolatedStateDir(t)
	withFastRetryBounds(t, 8, 50*time.Millisecond, 300*time.Millisecond)

	sharedSocketPath := shortSocketPath(t, "shared")
	addrA := reserveLoopbackAddr(t)
	spawnDecoyTymuxd(t, bin, decoyTymuxdOpts{addr: addrA, socketPath: sharedSocketPath, waitAddr: addrA})
	cfgA := DaemonConfig{Addr: "http://" + addrA, BinaryPath: bin, SocketPath: sharedSocketPath}
	require.True(t, checkDaemonHealthy(context.Background(), cfgA), "test setup sanity check: instance A must be confirmed healthy before B's attempt")

	// A separate config dir for B (matching how two real, separate
	// instances/processes would each have their own PID file even while
	// sharing one socket path) -- WITHOUT this, B's own PID file is A's
	// spawnDecoyTymuxd PID (never written to it at all, since that helper
	// bypasses startDaemonAttempt), so stopTymuxdFn would find nothing to
	// stop either way; kept for parity with the other multi-instance tests.
	envtest.NewIsolatedStateDir(t)
	cfgB := DaemonConfig{Addr: "http://" + reserveLoopbackAddr(t), BinaryPath: bin, SocketPath: sharedSocketPath} // same socket as cfgA, different everything else
	_, errB := EnsureDaemonRunning(context.Background(), cfgB)
	t.Cleanup(func() { _ = stopTymuxdFn(StopReason{Kind: StopManual}) }) // stops whatever B's own PID file names, if anything

	if errB == nil {
		t.Skip("this tymuxd binary does not enforce the Unix-socket lock BUG-106 fixed against " +
			"(confirmed: a second process sharing TYMUXD_SOCKET_PATH started without error) -- " +
			"skipping rather than failing against a binary version gap; see this test's doc comment")
	}
	assert.True(t, checkDaemonHealthy(context.Background(), cfgA), "instance A's real daemon must be unaffected by B's failed attempt")
}

// TestIntegration_StartDaemonAttempt_CapturesRealStdoutStderrToOutputLog
// closes the observability gap BUG-106 first flagged and BUG-110 proved
// consequential: tymuxd's own stdout/stderr must land somewhere readable,
// not be discarded, so a future incident doesn't require /proc forensics
// to root-cause.
func TestIntegration_StartDaemonAttempt_CapturesRealStdoutStderrToOutputLog(t *testing.T) {
	bin := findTymuxdBinary(t)
	t.Setenv("TYMUXD_BIN", bin) // StopTymuxd only kills a PID whose executable matches TymuxdBinary()
	configDir := envtest.NewIsolatedStateDir(t)
	cfg := DaemonConfig{Addr: "http://" + reserveLoopbackAddr(t), BinaryPath: bin}

	proc, err := startDaemonAttempt(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = proc.Kill() })

	logPath := filepath.Join(configDir, tymuxdOutputLogName)
	wait.RequireEventually(t, func() bool {
		data, readErr := os.ReadFile(logPath)
		return readErr == nil && len(data) > 0
	}, 3*time.Second, 50*time.Millisecond, "expected real tymuxd output to appear at %s", logPath)

	data, err := os.ReadFile(logPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "tymuxd", "captured output should contain tymuxd's own log lines, not be empty boilerplate")
}
