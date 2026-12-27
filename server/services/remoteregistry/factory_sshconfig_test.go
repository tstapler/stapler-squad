package remoteregistry

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshconfig"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

type sshconfigHarness struct {
	reg     *Registry
	factory *sshconfigFactory
	known   *sshremote.KnownHostsStore
	sshd    *stdioSSHD
	rc      config.RemoteConfig

	mu    sync.Mutex
	argvs [][]string
}

func (h *sshconfigHarness) spawned() [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([][]string(nil), h.argvs...)
}

// newSSHConfigHarness serves `gOutput` as the result of `ssh -G`; a proxied alias is "dialed" by a
// helper relay to the test sshd instead of the real ssh, with the logical argv recorded.
func newSSHConfigHarness(t *testing.T, sshd *stdioSSHD, gOutput string) *sshconfigHarness {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	known, err := sshremote.NewKnownHostsStore(sshremote.WithKnownHostsPath(filepath.Join(t.TempDir(), "known_hosts")))
	require.NoError(t, err)
	pool := sshtransport.NewSSHClientPool()
	h := &sshconfigHarness{known: known, sshd: sshd}
	h.rc = config.RemoteConfig{Name: "dev-1", Kind: "sshconfig", Alias: "dev-box", BasePath: "/"}
	lookup := func(name string) (config.RemoteConfig, bool) { return h.rc, name == h.rc.Name }
	h.reg = NewRegistry(WithSSHPool(pool), WithLookup(lookup), WithFlagEnabled(func(string) bool { return true }))
	stores := func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return nil, known }
	h.factory = newSSHConfigFactory(BuiltinDeps{Stores: stores, Lookup: lookup}, pool)
	h.factory.username = func() string { return "tester" }
	h.factory.lookupEnv = func(string) (string, bool) { return "", false }

	cfgPath := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(cfgPath, []byte("Host dev-box\n"), 0o600))
	res := sshconfig.New("")
	res.ScanRoot = cfgPath
	res.Run = func(context.Context, []string, []string) ([]byte, error) { return []byte(gOutput), nil }
	h.factory.resolver = func() *sshconfig.Resolver { return res }
	h.factory.startConn = func(ctx context.Context, argv, env []string) (*cmdtransport.ProcessConn, error) {
		h.mu.Lock()
		h.argvs = append(h.argvs, append([]string(nil), argv...))
		h.mu.Unlock()
		return cmdtransport.StartProcessConn(ctx, []string{exe, stdioHelperArg, "relay", sshd.Addr},
			cmdtransport.ConnOptions{Options: cmdtransport.Options{Env: env}})
	}
	require.NoError(t, h.reg.Register("sshconfig", h.factory))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.reg.CloseAll(ctx)
		_ = pool.Remove(h.rc.Name)
	})
	return h
}

func (h *sshconfigHarness) trust(t *testing.T, hostKeyName string) {
	t.Helper()
	require.NoError(t, h.known.Trust(hostKeyName, h.sshd.HostKey))
}

func sshdHostPort(t *testing.T, sshd *stdioSSHD) (string, int) {
	t.Helper()
	host, port, err := net.SplitHostPort(sshd.Addr)
	require.NoError(t, err)
	p, err := strconv.Atoi(port)
	require.NoError(t, err)
	return host, p
}

func TestSshconfigFactory_DirectDial(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	host, port := sshdHostPort(t, sshd)
	h := newSSHConfigHarness(t, sshd, fmt.Sprintf("hostname %s\nport %d\nuser tester\n", host, port))
	h.trust(t, net.JoinHostPort(host, strconv.Itoa(port)))
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	out, err := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo hello")

	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(out))
	assert.Empty(t, h.spawned(), "a direct alias dials TCP and spawns nothing")
}

func TestSshconfigFactory_ProxyDial_Argv(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	h := newSSHConfigHarness(t, sshd, "hostname dev.example.com\nport 2222\nuser tester\nproxyjump jump.example.com\n")
	// Only the final hop's key is trusted: a jump-host entry is neither needed nor consulted.
	h.trust(t, "dev.example.com:2222")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	out, err := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo hi")

	require.NoError(t, err)
	assert.Equal(t, "hi\n", string(out))
	require.Len(t, h.spawned(), 1)
	assert.Equal(t, []string{"ssh", "-W", "dev.example.com:2222", "--", "dev-box"}, h.spawned()[0])
}

func TestFinalHopTrust_ProxiedAlias(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	h := newSSHConfigHarness(t, sshd, "hostname dev.example.com\nport 2222\nuser tester\nproxyjump jump.example.com\n")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	hk := stepOf(t, report, remotespec.StepHostKey)
	assert.Equal(t, remotespec.OutcomeFail, hk.Outcome)
	assert.Contains(t, hk.Cause, "Host dev.example.com:2222, reached through jump.example.com")
	assert.NotContains(t, strings.ReplaceAll(hk.Cause, "reached through jump.example.com", ""), "jump.example.com")

	target, err := tr.(HostKeyTargeter).HostKeyTarget(ctxT(t))
	require.NoError(t, err)
	assert.Equal(t, "dev.example.com:2222", target.Identity, "the key is bound to the final hop, not the jump host")
	assert.Equal(t, "Host dev.example.com:2222, reached through jump.example.com", target.Prompt)

	key, err := tr.(HostKeyPresenter).PresentHostKey(ctxT(t))
	require.NoError(t, err)
	assert.Equal(t, sshremote.HostKeyFingerprint(sshd.HostKey), sshremote.HostKeyFingerprint(key))
	require.NoError(t, h.known.TrustBound(target.Identity, key, target.Binding))
	trusted, err := h.known.IsHostTrusted("jump.example.com:22")
	require.NoError(t, err)
	assert.False(t, trusted, "no entry exists for the jump host")
}

func TestHostKeyAlias_BindsKnownHostsToTheAlias(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	h := newSSHConfigHarness(t, sshd, "hostname dev.example.com\nport 2222\nuser tester\nproxyjump j\nhostkeyalias pinned-name\n")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)
	target, err := tr.(HostKeyTargeter).HostKeyTarget(ctxT(t))
	require.NoError(t, err)
	assert.Equal(t, "pinned-name:22", target.Identity)
}

func TestProbe_StrictHostKeyWarning(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	h := newSSHConfigHarness(t, sshd, "hostname dev.example.com\nport 2222\nuser tester\nproxyjump j\nstricthostkeychecking no\ncertificatefile /x\n")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	cfg := stepOf(t, report, remotespec.StepSSHConfig)
	assert.Equal(t, remotespec.OutcomeWarn, cfg.Outcome)
	assert.Contains(t, cfg.Cause, "StrictHostKeyChecking no is not honored")
	assert.Contains(t, cfg.Cause, "certificatefile")
	assert.Equal(t, remotespec.OutcomeFail, stepOf(t, report, remotespec.StepHostKey).Outcome, "TOFU is still enforced: the unknown key is refused")
	assert.NotEmpty(t, report.HostKeyFingerprint)
}

func TestProbe_PassesEveryStepForADirectAlias(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	host, port := sshdHostPort(t, sshd)
	h := newSSHConfigHarness(t, sshd, fmt.Sprintf("hostname %s\nport %d\nuser tester\n", host, port))
	h.trust(t, net.JoinHostPort(host, strconv.Itoa(port)))
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	for _, id := range []remotespec.ProbeStepID{remotespec.StepSSHConfig, remotespec.StepHostKey, remotespec.StepSSHAuth, remotespec.StepCommandRan, remotespec.StepExitRoundtrip, remotespec.StepBasePath} {
		s := stepOf(t, report, id)
		assert.Equal(t, remotespec.OutcomePass, s.Outcome, "%s: %s", id, s.Cause)
	}
	_, hasBanner := report.Step(remotespec.StepSSHBanner)
	assert.False(t, hasBanner, "a direct dial has no wrapper banner step")
}

func TestSshconfigFactory_ValidateRejectsOptionLikeAlias(t *testing.T) {
	t.Parallel()
	f := newSSHConfigFactory(BuiltinDeps{}, sshtransport.NewSSHClientPool())
	require.Error(t, f.Validate(&config.RemoteConfig{Name: "x", Kind: "sshconfig", Alias: "-oProxyCommand=x"}))
	require.NoError(t, f.Validate(&config.RemoteConfig{Name: "x", Kind: "sshconfig", Alias: "dev-box"}))
}

func TestSshconfigFactory_BlockedConfigFailsProbeWithoutSpawning(t *testing.T) {
	t.Parallel()
	sshd := startStdioSSHD(t, sshdOptions{})
	h := newSSHConfigHarness(t, sshd, "hostname x\nport 22\ncanonicalizehostname always\n")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	report, err := tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	s := stepOf(t, report, remotespec.StepSSHConfig)
	assert.Equal(t, remotespec.OutcomeFail, s.Outcome)
	assert.Contains(t, s.Cause, "CanonicalizeHostname")
	assert.Empty(t, h.spawned())
}
