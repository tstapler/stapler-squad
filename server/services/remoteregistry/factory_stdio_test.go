package remoteregistry

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

func (h *stdioHarness) trustServerKey(t *testing.T) {
	t.Helper()
	h.trust(t, h.sshd.HostKey)
}

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func stepOf(t *testing.T, r remotespec.ProbeReport, id remotespec.ProbeStepID) remotespec.ProbeStep {
	t.Helper()
	s, ok := r.Step(id)
	require.True(t, ok, "step %s missing from %+v", id, r.Steps)
	return s
}

func TestStdioFactory_should_RunCommandsAndPreserveExitStatus_When_HostKeyTrusted(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	out, err := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo hello")
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(out))

	_, err = tr.Runner().Run(ctxT(t), "/", "sh", "-c", "exit 128")
	var exitErr *ssh.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, 128, exitErr.ExitStatus(), "the real remote status survives the wrapper")
}

func TestStdioFactory_should_ReuseOnePooledConnection_When_DialedTwice(t *testing.T) {
	t.Parallel()
	pidfile := filepath.Join(t.TempDir(), "pid")
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay", pidfile)
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	require.NoError(t, tr.Dial(ctxT(t)))
	first, ok := h.pool.Peek("dev-1")
	require.True(t, ok)
	require.NoError(t, tr.Dial(ctxT(t)))
	second, _ := h.pool.Peek("dev-1")

	assert.Same(t, first, second, "the second dial reuses the pooled client instead of starting another wrapper")
}

func TestStdioFactory_should_RefuseWithUnknownHostKeyAndWriteNothing_When_NotTrusted(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	err = tr.Dial(ctxT(t))

	var unknown *sshtransport.ErrUnknownHostKey
	require.ErrorAs(t, err, &unknown)
	assert.Equal(t, sshremote.HostKeyFingerprint(h.sshd.HostKey), unknown.Fingerprint)
	assert.Equal(t, h.identity(), unknown.Host, "the callback is keyed on the stdio identity, never the real address")
	trusted, err := h.known.IsHostTrusted(h.identity())
	require.NoError(t, err)
	assert.False(t, trusted, "nothing is written until the operator trusts the key")
}

func TestStdioFactory_should_NotTrustKeyPinnedForAnotherIdentity_When_NamesDiffer(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	require.NoError(t, h.known.Trust("[stdio.other.invalid]:22", h.sshd.HostKey))
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	err = tr.Dial(ctxT(t))

	var unknown *sshtransport.ErrUnknownHostKey
	require.ErrorAs(t, err, &unknown)
}

func TestStdioFactory_should_KillWrapperProcess_When_PooledClientCloses(t *testing.T) {
	t.Parallel()
	pidfile := filepath.Join(t.TempDir(), "pid")
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay", pidfile)
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	_, err = tr.Runner().Run(ctxT(t), "/", "sh", "-c", "true")
	require.NoError(t, err)
	raw, err := os.ReadFile(pidfile)
	require.NoError(t, err)
	pid, err := strconv.Atoi(string(raw))
	require.NoError(t, err)
	require.NoError(t, syscall.Kill(pid, 0), "the wrapper is alive while the client is pooled")

	require.NoError(t, h.pool.Remove("dev-1"))

	require.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
		10*time.Second, 10*time.Millisecond, "closing the SSH client closes the conn, which kills the wrapper process group")
}

func TestStdioFactory_should_PresentHostKeyWithoutTrustingOrPooling_When_Asked(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	key, err := tr.(HostKeyPresenter).PresentHostKey(ctxT(t))

	require.NoError(t, err)
	assert.Equal(t, h.sshd.HostKey.Marshal(), key.Marshal())
	trusted, err := h.known.IsHostTrusted(h.identity())
	require.NoError(t, err)
	assert.False(t, trusted)
	_, pooled := h.pool.Peek("dev-1")
	assert.False(t, pooled, "an accept-all handshake must never be pooled under the remote's name")
}

func TestStdioFactory_should_ReturnWrapperFailure_When_PresentingFromCrashingWrapper(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "crash")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	_, err = tr.(HostKeyPresenter).PresentHostKey(ctxT(t))

	require.Error(t, err)
}

func TestStdioProbe_should_PassEveryStdioStepInOrder_When_Trusted(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	ids := make([]remotespec.ProbeStepID, 0, 6)
	for _, s := range report.Steps[:6] {
		ids = append(ids, s.ID)
		assert.Equal(t, remotespec.OutcomePass, s.Outcome, "%s: %s", s.ID, s.Cause)
	}
	assert.Equal(t, []remotespec.ProbeStepID{
		remotespec.StepWrapperFound, remotespec.StepSSHBanner, remotespec.StepHostKey,
		remotespec.StepSSHAuth, remotespec.StepCommandRan, remotespec.StepExitRoundtrip,
	}, ids)
	assert.Equal(t, remotespec.OutcomePass, stepOf(t, report, remotespec.StepBasePath).Outcome)
	assert.Equal(t, remotespec.OutcomePass, stepOf(t, report, remotespec.StepApprovals).Outcome, "streamlocal is permitted")
	assert.NotEmpty(t, report.ResolvedPath)
	assert.Empty(t, report.HostKeyFingerprint)
}

func TestStdioProbe_should_FailHostKeyWithFingerprintAndSkipAuth_When_NotTrusted(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	assert.Equal(t, remotespec.OutcomePass, stepOf(t, report, remotespec.StepSSHBanner).Outcome)
	hk := stepOf(t, report, remotespec.StepHostKey)
	assert.Equal(t, remotespec.OutcomeFail, hk.Outcome)
	assert.Contains(t, hk.Cause, sshremote.HostKeyFingerprint(h.sshd.HostKey))
	assert.Contains(t, hk.Cause, "remote trust dev-1")
	assert.Equal(t, sshremote.HostKeyFingerprint(h.sshd.HostKey), report.HostKeyFingerprint)
	assert.Equal(t, remotespec.OutcomeSkipped, stepOf(t, report, remotespec.StepSSHAuth).Outcome)
}

func TestStdioProbe_should_FailHostKeyAsChanged_When_KeyDiffersFromPinned(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	other, err := ssh.NewPublicKey(otherPub)
	require.NoError(t, err)
	h.trust(t, other)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	hk := stepOf(t, report, remotespec.StepHostKey)
	assert.Equal(t, remotespec.OutcomeFail, hk.Outcome)
	assert.Contains(t, hk.Cause, "changed")
	assert.Empty(t, report.HostKeyFingerprint, "a changed key is never offered for one-click trust")
}

func TestStdioProbe_should_ReportBannerFailure_When_WrapperWritesGarbageOrCrashes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ mode, cause string }{
		{"garbage", "other than an SSH banner"},
		{"crash", "exited before"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), tc.mode)
			tr, err := h.reg.Transport("dev-1")
			require.NoError(t, err)

			report, err := tr.(Prober).Probe(ctxT(t), "/")

			require.NoError(t, err)
			banner := stepOf(t, report, remotespec.StepSSHBanner)
			assert.Equal(t, remotespec.OutcomeFail, banner.Outcome)
			assert.Contains(t, banner.Cause, tc.cause)
			assert.Equal(t, remotespec.OutcomeSkipped, stepOf(t, report, remotespec.StepHostKey).Outcome)
			if tc.mode == "crash" {
				assert.Contains(t, report.StderrTail, "workspace not running")
			}
		})
	}
}

func TestStdioProbe_should_FailWrapperFound_When_BinaryMissing(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.rc.Command = []string{"/nonexistent/wrapper", "ssh", "--stdio", "{target}"}
	h.rc.Target = "dev-1"
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	assert.Equal(t, remotespec.OutcomeFail, stepOf(t, report, remotespec.StepWrapperFound).Outcome)
	assert.Equal(t, remotespec.OutcomeSkipped, stepOf(t, report, remotespec.StepSSHBanner).Outcome)
}

// stepClock is a cmdtransport.Clock whose timers fire only when the test advances it.
type stepClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*stepTimer
}

type stepTimer struct {
	at      time.Time
	f       func()
	stopped bool
}

func (c *stepClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *stepClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	tm := &stepTimer{at: c.now.Add(d), f: f}
	c.timers = append(c.timers, tm)
	return func() bool { c.mu.Lock(); defer c.mu.Unlock(); was := !tm.stopped; tm.stopped = true; return was }
}

func (c *stepClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, tm := range c.timers {
		if !tm.stopped {
			n++
		}
	}
	return n
}

func (c *stepClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*stepTimer
	for _, tm := range c.timers {
		if !tm.stopped && !tm.at.After(c.now) {
			tm.stopped = true
			due = append(due, tm)
		}
	}
	c.mu.Unlock()
	for _, tm := range due {
		tm.f()
	}
}

func TestStdioProbe_should_ReportSilentWrapper_When_NoBannerBeforeTimeout(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "silent")
	clock := &stepClock{now: time.Unix(1_000_000, 0)}
	h.factory.clock = clock
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	type result struct {
		report remotespec.ProbeReport
		err    error
	}
	done := make(chan result, 1)
	go func() {
		r, e := tr.(Prober).Probe(ctxT(t), "/")
		done <- result{r, e}
	}()

	require.Eventually(t, func() bool { return clock.pending() > 0 }, 10*time.Second, time.Millisecond, "the banner read armed a deadline")
	clock.Advance(BannerTimeout + time.Second)
	res := <-done

	require.NoError(t, res.err)
	banner := stepOf(t, res.report, remotespec.StepSSHBanner)
	assert.Equal(t, remotespec.OutcomeFail, banner.Outcome)
	assert.Contains(t, banner.Cause, "did not respond")
}

func TestStdioProbe_should_WarnApprovalsUnavailable_When_StreamlocalProhibited(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{DenyStreamlocal: true}), "relay")
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	approvals := stepOf(t, report, remotespec.StepApprovals)
	assert.Equal(t, remotespec.OutcomeWarn, approvals.Outcome)
	assert.Contains(t, approvals.Cause, "streamlocal")
}

func TestStdioAuth_should_AuthenticateThroughAgent_When_SSHAuthSockSet(t *testing.T) {
	t.Parallel()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{AcceptKey: signer.PublicKey()}), "relay")
	h.trustServerKey(t)
	h.env["SSH_AUTH_SOCK"] = startAgent(t, priv)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	out, err := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo via-agent")

	require.NoError(t, err)
	assert.Equal(t, "via-agent\n", string(out))
}

func TestStdioAuth_should_NameMissingAgentAsCause_When_ServerNeedsKeyAndAgentUnset(t *testing.T) {
	t.Parallel()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	want, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{AcceptKey: want}), "relay")
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err, "a missing agent is a named cause, not an error")
	auth := stepOf(t, report, remotespec.StepSSHAuth)
	assert.Equal(t, remotespec.OutcomeFail, auth.Outcome)
	assert.Contains(t, auth.Cause, "SSH_AUTH_SOCK")
	assert.Equal(t, remotespec.OutcomePass, stepOf(t, report, remotespec.StepHostKey).Outcome)
}

func TestStdioApprovals_should_RoundTripOverStreamlocal_When_RelayDialsHookSocket(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)
	dir, err := os.MkdirTemp("", "hk")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "hook.sock")
	ln, err := net.Listen("unix", sock)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		line, _ := bufio.NewReader(c).ReadString('\n')
		_, _ = c.Write([]byte("decision:" + line))
	}()
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	require.NoError(t, tr.Dial(ctxT(t)))
	dialer := tr.Approval()

	conn, err := dialer.DialUnix(ctxT(t), sock)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.Write([]byte("approve?\n"))
	require.NoError(t, err)
	reply, err := bufio.NewReader(conn).ReadString('\n')

	require.NoError(t, err)
	assert.Equal(t, "decision:approve?\n", reply)
}

func TestStdioFactory_should_RejectConfig_When_CommandMissingOrPlaceholderBad(t *testing.T) {
	t.Parallel()
	f := newStdioFactory(BuiltinDeps{}, sshtransport.NewSSHClientPool())

	require.Error(t, f.Validate(&config.RemoteConfig{Name: "dev-1", Kind: "stdio"}), "no command")
	require.Error(t, f.Validate(&config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/w", "{target}"}, Target: "a b"}), "target with a space")
	require.NoError(t, f.Validate(&config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/w", "ssh", "--stdio", "{target}"}, Target: "dev-1"}))
}

func TestStdioFactory_should_ErrorAtBuild_When_StoresNotConfigured(t *testing.T) {
	t.Parallel()
	f := newStdioFactory(BuiltinDeps{}, sshtransport.NewSSHClientPool())

	_, err := f.Build(&config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/w"}})

	require.ErrorContains(t, err, "not configured")
}

func TestMergeApprovalsStep_should_KeepPrerequisiteWarning_When_StreamlocalPasses(t *testing.T) {
	t.Parallel()
	prereq := remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomeWarn, Cause: "approvals unavailable, not found on the remote: socat"}
	streamlocal := remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomePass}

	assert.Equal(t, prereq, mergeApprovalsStep(prereq, streamlocal), "a passing streamlocal check must not hide a missing hook tool")
	assert.Equal(t, streamlocal, mergeApprovalsStep(streamlocal, streamlocal))
	prohibited := remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomeWarn, Cause: "streamlocal"}
	assert.Equal(t, prohibited, mergeApprovalsStep(streamlocal, prohibited))
}

// A key trusted for one command must not vouch for another, however the config changed (a hand edit
// of config.json never passes through UpdateRemote).
func TestStdioDial_should_ForgetTheTrustedKey_When_TheCommandChangedByAnyRoute(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.trustServerKey(t)

	_, _, err := h.factory.dialResolver(h.rc, h.known, nil)(ctxT(t))
	require.NoError(t, err)
	trusted, err := h.known.IsHostTrusted(h.identity())
	require.NoError(t, err)
	require.True(t, trusted, "an unchanged command keeps its key")

	h.rc.Command = append(append([]string{}, h.rc.Command...), "--other")
	_, _, err = h.factory.dialResolver(h.rc, h.known, nil)(ctxT(t))
	require.NoError(t, err)
	trusted, err = h.known.IsHostTrusted(h.identity())
	require.NoError(t, err)
	assert.False(t, trusted, "a changed command must send the remote back to needs-trust")
}

func TestStdioProbe_should_ReturnPromptlyWithContextError_When_CtxEndsDuringBannerWait(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "silent")
	clock := &stepClock{now: time.Unix(1_000_000, 0)}
	h.factory.clock = clock
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	type result struct {
		report remotespec.ProbeReport
		err    error
	}
	done := make(chan result, 1)
	go func() {
		r, e := tr.(Prober).Probe(ctx, "/")
		done <- result{r, e}
	}()

	require.Eventually(t, func() bool { return clock.pending() > 0 }, 10*time.Second, time.Millisecond, "the banner read armed a deadline")
	cancel() // the fake banner clock never advances, so only ctx can end the wait
	var res result
	select {
	case res = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the probe ignored its context during the banner wait")
	}

	require.ErrorIs(t, res.err, context.Canceled)
	banner := stepOf(t, res.report, remotespec.StepSSHBanner)
	assert.Equal(t, remotespec.OutcomeFail, banner.Outcome)
	assert.Contains(t, banner.Cause, "cancelled")
}

func TestStdioProbe_should_ReturnPromptlyWithContextError_When_WrapperHandshakesThenStalls(t *testing.T) {
	t.Parallel()
	stalled := make(chan struct{}, 1)
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{StallEntered: stalled}), "relay")
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() {
		_, e := tr.(Prober).Probe(ctx, "/")
		done <- e
	}()

	<-stalled // the exit_roundtrip command is now stuck on the server
	cancel()
	select {
	case e := <-done:
		require.ErrorIs(t, e, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("the probe ignored its context while the wrapper stalled after the handshake")
	}
}

func TestRegistry_should_EndWrapperThatIgnoresStdinEOF_When_CloseAllRuns(t *testing.T) {
	t.Parallel()
	pidfile := filepath.Join(t.TempDir(), "pid")
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "linger", pidfile)
	h.trustServerKey(t)
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	_, err = tr.Runner().Run(ctxT(t), "/", "sh", "-c", "true")
	require.NoError(t, err)
	raw, err := os.ReadFile(pidfile)
	require.NoError(t, err)
	pid, err := strconv.Atoi(string(raw))
	require.NoError(t, err)
	require.NoError(t, syscall.Kill(pid, 0), "the wrapper is alive before shutdown")

	require.NoError(t, h.reg.CloseAll(ctxT(t)))

	require.ErrorIs(t, syscall.Kill(pid, 0), syscall.ESRCH, "CloseAll returns only after the wrapper process group is reaped")
	_, pooled := h.pool.Peek("dev-1")
	require.False(t, pooled)
}

func TestStdioFactory_should_PinCommandToVettedAbsolutePath_When_Saved(t *testing.T) {
	t.Parallel()
	f := newStdioFactory(BuiltinDeps{}, nil)
	f.lookPath = func(argv0 string) (string, error) { return "/opt/bin/" + argv0, nil }
	f.resolveBinary = func(argv0 string) (string, error) {
		switch argv0 {
		case "wrapper":
			return "/opt/real/wrapper", nil
		case "missing":
			return "", fmt.Errorf("not installed: %w", cmdtransport.ErrBinaryNotFound)
		}
		return "", errors.New("command binary is group- or other-writable")
	}
	pin := func(argv ...string) ([]string, error) {
		rc := &config.RemoteConfig{Name: "r", Kind: "stdio", Command: argv}
		return rc.Command, f.Pin(rc)
	}

	got, err := pin("wrapper", "ssh", "--stdio", "{target}")
	require.NoError(t, err)
	assert.Equal(t, []string{"/opt/bin/wrapper", "ssh", "--stdio", "{target}"}, got, "the found path is pinned, not its symlink target")

	got, err = pin("missing", "x")
	require.NoError(t, err, "a wrapper that is not installed yet still saves")
	assert.Equal(t, []string{"missing", "x"}, got)

	_, err = pin("unsafe")
	require.Error(t, err, "a binary that exists but fails vetting is refused at save")

	got, err = pin("{target}", "x")
	require.NoError(t, err)
	assert.Equal(t, []string{"{target}", "x"}, got, "a placeholder is left for expansion")
}
