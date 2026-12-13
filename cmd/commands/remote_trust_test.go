package commands

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remote"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/tmux"
)

const trustIdentity = "[stdio.dev-1.invalid]:22"

// recordedHosts is an in-memory known-hosts store.
type recordedHosts struct {
	mu      sync.Mutex
	entries map[string]ssh.PublicKey
	writes  int
}

func (h *recordedHosts) IsHostTrusted(host string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.entries[host]
	return ok, nil
}

func (h *recordedHosts) Trust(host string, key ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries[host] = key
	h.writes++
	return nil
}

// TrustBound is what the trust flow writes through (server/services/remote.HostKeyTruster); the
// binding is not asserted here.
func (h *recordedHosts) TrustBound(host string, key ssh.PublicKey, _ string) error {
	return h.Trust(host, key)
}

// helperWrapper counts wrapper starts and runner calls; failTool makes that tool "missing".
type helperWrapper struct {
	key      ssh.PublicKey
	starts   atomic.Int32
	closed   atomic.Bool
	failTool string
}

func (w *helperWrapper) Validate(*config.RemoteConfig) error { return nil }
func (w *helperWrapper) Build(*config.RemoteConfig) (remoteregistry.Transport, error) {
	return &helperTransport{w: w}, nil
}

type helperTransport struct{ w *helperWrapper }

func (*helperTransport) Pty() tmux.RemotePtyFactory            { return nil }
func (*helperTransport) Approval() sshremote.UnixDialer        { return nil }
func (*helperTransport) Liveness() sshremote.LivenessTransport { return nil }
func (*helperTransport) Dial(context.Context) error            { return nil }
func (*helperTransport) Drain()                                {}
func (t *helperTransport) Close() error                        { t.w.closed.Store(true); return nil }
func (t *helperTransport) Runner() tmux.CommandRunner          { return helperRunner{t.w} }
func (t *helperTransport) PresentHostKey(context.Context) (ssh.PublicKey, error) {
	t.w.starts.Add(1)
	return t.w.key, nil
}

type helperRunner struct{ w *helperWrapper }

func (r helperRunner) Run(_ context.Context, _, name string, _ ...string) ([]byte, error) {
	if name == r.w.failTool {
		return nil, errors.New("not found")
	}
	return nil, nil
}
func (helperRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("unused")
}
func (helperRunner) IsRemote() bool { return true }

type trustHarness struct {
	wrapper *helperWrapper
	hosts   *recordedHosts
	remotes map[string]config.RemoteConfig
	flagOn  bool
	tty     bool
	probe   remote.TransportProbe
}

func newTrustHarness(t *testing.T) *trustHarness {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	stdio := config.RemoteConfig{Name: "dev-1", Kind: "stdio", BasePath: "/w", Target: "dev-1", Command: []string{"/opt/wrap", "ssh", "--stdio", "{target}"}}
	cmdRemote := config.RemoteConfig{Name: "cmd-1", Kind: "command", BasePath: "/w", Target: "dev-1", Command: []string{"/opt/wrap", "ssh", "{target}", "--"}}
	return &trustHarness{
		wrapper: &helperWrapper{key: key},
		hosts:   &recordedHosts{entries: map[string]ssh.PublicKey{}},
		remotes: map[string]config.RemoteConfig{"dev-1": stdio, "cmd-1": cmdRemote},
		flagOn:  true, tty: true, probe: defaultTrustProbe(),
	}
}

func (h *trustHarness) fingerprint() string { return sshremote.HostKeyFingerprint(h.wrapper.key) }

// run executes `remote trust args...` with stdin and returns combined stdout and the error.
func (h *trustHarness) run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	env := remoteTrustEnv{
		probe:      h.probe,
		isTerminal: func(io.Reader) bool { return h.tty },
		build: func() (remote.TrustDeps, error) {
			reg := remoteregistry.NewRegistry(remoteregistry.WithFlagEnabled(func(string) bool { return h.flagOn }))
			for _, k := range remotespec.Kinds() {
				require.NoError(t, reg.Register(k, h.wrapper))
			}
			lookup := func(n string) (config.RemoteConfig, bool) { rc, ok := h.remotes[n]; return rc, ok }
			return remote.TrustDeps{Registry: reg, Lookup: lookup, KnownHosts: h.hosts}, nil
		},
	}
	cmd := newRemoteTrustCmd(env)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestRemoteTrust_should_WriteEntryOnlyAfterYes_When_TtyPromptAnswered(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		stdin     string
		wantWrite bool
	}{
		{"yes", "yes\n", true},
		{"YES with spaces", "  YES \n", true},
		{"no", "no\n", false},
		{"empty answer", "\n", false},
		{"EOF", "", false},
		{"yes-ish", "y\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newTrustHarness(t)

			out, err := h.run(t, c.stdin, "dev-1")

			assert.Contains(t, out, trustIdentity)
			assert.Contains(t, out, h.fingerprint())
			if c.wantWrite {
				require.NoError(t, err)
				assert.Equal(t, 1, h.hosts.writes)
				assert.Contains(t, out, "Connection probe:")
				return
			}
			require.Error(t, err, "declining exits non-zero")
			assert.Zero(t, h.hosts.writes, "nothing written")
		})
	}
}

func TestRemoteTrust_should_PrintOnlyFingerprintNeverKey_When_Trusting(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)

	out, err := h.run(t, "yes\n", "dev-1")

	require.NoError(t, err)
	assert.NotContains(t, out, base64.StdEncoding.EncodeToString(h.wrapper.key.Marshal()), "no key material")
	assert.NotContains(t, out, "ssh-ed25519")
}

func TestRemoteTrust_should_TrustWithoutPrompt_When_FingerprintPinMatches(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)
	h.tty = false // a pinned run needs no terminal

	out, err := h.run(t, "", "dev-1", "--fingerprint", h.fingerprint())

	require.NoError(t, err)
	assert.Equal(t, 1, h.hosts.writes)
	assert.NotContains(t, out, "Type \"yes\"", "no prompt")
}

func TestRemoteTrust_should_ExitNonZeroAndWriteNothing_When_FingerprintPinDiffers(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)

	_, err := h.run(t, "yes\n", "dev-1", "--fingerprint", "SHA256:notthekey")

	require.ErrorIs(t, err, remote.ErrTrustFingerprintMismatch)
	assert.Zero(t, h.hosts.writes)
}

func TestRemoteTrust_should_RejectMalformedPinAndSpawnNothing_When_FingerprintLacksPrefix(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)

	_, err := h.run(t, "", "dev-1", "--fingerprint", "deadbeef")

	require.Error(t, err)
	assert.Zero(t, h.wrapper.starts.Load())
}

func TestRemoteTrust_should_ExitNonZeroAndSpawnNothing_When_NotATerminalAndNoPin(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)
	h.tty = false

	_, err := h.run(t, "yes\n", "dev-1")

	require.ErrorContains(t, err, "--fingerprint")
	assert.Zero(t, h.wrapper.starts.Load())
	assert.Zero(t, h.hosts.writes)
}

func TestRemoteTrust_should_ExitNonZeroAndSpawnNothing_When_FlagOffUnknownNameOrKindHasNoRequiresHostKeyTrust(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		flagOn bool
		remote string
		want   string
	}{
		{"flag off", false, "dev-1", "ssh_command_remotes"},
		{"unknown name", true, "nope", "no remote configured"},
		{"kind without RequiresHostKeyTrust", true, "cmd-1", "does not use a pinned host key"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newTrustHarness(t)
			h.flagOn = c.flagOn

			_, err := h.run(t, "yes\n", c.remote)

			require.ErrorContains(t, err, c.want, "the reason is named")
			assert.Zero(t, h.wrapper.starts.Load(), "nothing spawned")
			assert.Zero(t, h.hosts.writes)
		})
	}
}

func TestRemoteTrust_should_PrintOrderedProbeReportAndExitNonZero_When_AStepFails(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)
	h.wrapper.failTool = "git"

	out, err := h.run(t, "yes\n", "dev-1")

	require.Error(t, err, "a failed step fails the command")
	assert.Equal(t, 1, h.hosts.writes, "the key stays trusted")
	order := []string{"tmux_git", "base_path", "shell_tools", "approvals"}
	last := -1
	for _, step := range order {
		i := strings.Index(out, step)
		require.GreaterOrEqual(t, i, 0, step)
		require.Greater(t, i, last, "steps print in probe order")
		last = i
	}
	assert.Contains(t, out, "not found on the remote: git", "the cause is printed")
}

func TestRemoteTrust_should_NotProbe_When_TrustDeclined(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)
	h.probe = func(context.Context, remoteregistry.Transport, *config.RemoteConfig) (remotespec.ProbeReport, error) {
		t.Error("probe ran after a declined trust")
		return remotespec.ProbeReport{}, nil
	}

	_, err := h.run(t, "no\n", "dev-1")

	require.Error(t, err)
}

func TestRemoteTrust_should_CloseWrapperTransport_When_CommandReturns(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t)

	_, err := h.run(t, "no\n", "dev-1")

	require.Error(t, err)
	assert.Eventually(t, h.wrapper.closed.Load, 5*time.Second, time.Millisecond, "the registry is drained so no wrapper outlives the command")
}

func TestNewRemoteCmd_should_ExposeTrustSubcommand_When_Built(t *testing.T) {
	t.Parallel()
	cmds := NewRemoteCmd().Commands()
	names := make([]string, 0, len(cmds))
	for _, c := range cmds {
		names = append(names, c.Name())
	}
	assert.Equal(t, []string{"trust"}, names)
}
