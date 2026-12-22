package sessioncreate

// Story 7.1.2: session creation on a stdio (wrapper-fronted) remote, hermetic. The wrapper is this
// test binary re-exec'd with stdioHelperArg (see TestMain), relaying stdio to an in-process sshd
// that runs commands through the local shell and serves direct-streamlocal channels.
//
// Not parallel: newRemoteCreateEnv calls keyring.MockInit, which swaps the process-global keyring
// backend. The path under test stops at setupRemoteSessionTarget, the remote half of CreateSession
// (CreateSession itself reads the process-global config and starts an async driver).

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	gliderssh "github.com/gliderlabs/ssh"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

const (
	stdioHelperArg  = "__stdio_helper__"
	commandFlagName = "ssh_command_remotes"
	stdioRemoteName = "dev-1"
)

// runStdioRelay is the fake wrapper: "relay ADDR" copies stdio to and from a TCP address.
func runStdioRelay(args []string) int {
	if len(args) < 2 || args[0] != "relay" {
		return 2
	}
	c, err := net.Dial("tcp", args[1])
	if err != nil {
		return 4
	}
	go func() { _, _ = io.Copy(c, os.Stdin); _ = c.(*net.TCPConn).CloseWrite() }()
	_, _ = io.Copy(os.Stdout, c)
	return 0
}

// startNoAuthSSHD is startInProcessSSHD without a public-key handler, so it accepts the "none"
// method a stdio remote offers when no agent or identity file is configured.
func startNoAuthSSHD(t *testing.T) charSSHD {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromSigner(priv)
	require.NoError(t, err)
	srv := &gliderssh.Server{
		Handler: shellHandler,
		ChannelHandlers: map[string]gliderssh.ChannelHandler{
			"session":                        gliderssh.DefaultSessionHandler,
			"direct-streamlocal@openssh.com": streamlocalHandler,
		},
	}
	srv.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })
	return charSSHD{addr: ln.Addr().String(), hostKey: signer.PublicKey()}
}

// stdioCreateEnv serves a stdio remote and a direct ssh remote, both backed by one sshd, from one
// registry whose ssh_command_remotes flag the test controls.
type stdioCreateEnv struct {
	*remoteCreateEnv
	cfg    *config.Config
	stdio  *proccontract.RemoteTarget
	direct *proccontract.RemoteTarget
}

func newStdioCreateEnv(t *testing.T, flagOn bool) *stdioCreateEnv {
	t.Helper()
	requireTmux(t)
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh: the in-process sshd runs commands through it")
	}
	exe, err := os.Executable()
	require.NoError(t, err)
	sshd := startNoAuthSSHD(t)
	env := newRemoteCreateEnv(t, sshd)

	keyStore, _ := env.f.deps.RemoteStores()
	known, err := sshremote.NewKnownHostsStore(sshremote.WithKnownHostsPath(filepath.Join(t.TempDir(), "known_hosts")))
	require.NoError(t, err)
	stdioCommand := []string{exe, stdioHelperArg, "relay", sshd.addr}
	require.NoError(t, known.TrustBound(remotespec.HostKeyIdentity(remotespec.KindStdio, stdioRemoteName), sshd.hostKey,
		remotespec.IdentityBinding(remotespec.KindStdio, "", stdioCommand)))
	require.NoError(t, known.Trust(sshd.addr, sshd.hostKey))

	reg := remoteregistry.NewRegistry(remoteregistry.WithSSHPool(sshtransport.NewSSHClientPool()),
		remoteregistry.WithFlagEnabled(func(f string) bool { return flagOn && f == commandFlagName }))
	require.NoError(t, remoteregistry.RegisterBuiltinFactories(reg, remoteregistry.BuiltinDeps{
		Stores: func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return keyStore, known },
	}))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = reg.CloseAll(ctx)
	})
	env.f.deps.Remotes = func() *remoteregistry.Registry { return reg }

	stdioCfg := config.RemoteConfig{
		Name: stdioRemoteName, Kind: string(remotespec.KindStdio), BasePath: env.basePath,
		Command: stdioCommand,
	}
	return &stdioCreateEnv{
		remoteCreateEnv: env,
		cfg:             &config.Config{BranchPrefix: "session/", Remotes: []config.RemoteConfig{stdioCfg}},
		stdio:           &proccontract.RemoteTarget{Name: stdioRemoteName, BasePath: env.basePath},
		direct:          env.remote,
	}
}

func (e *stdioCreateEnv) setup(remote *proccontract.RemoteTarget, title string) (createdRemote, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	target, override, _, sessionType, branch, _, err := e.f.handler().setupRemoteSessionTarget(ctx,
		&sessionv1.CreateSessionRequest{Title: title}, e.cfg, remote, true,
		domain.SessionTypeNewWorktree, e.repoPath, "", "sh")
	return createdRemote{target: target, worktreePath: override, branch: branch, sessionType: sessionType}, err
}

// R1, R6, R14: worktree, tmux session and approval round trip over a wrapper-fronted connection.
func TestStdioRemoteSession_should_CreateWorktreeTmuxAndApprovalRoundTrip_When_FlagOnAndHostKeyTrusted(t *testing.T) {
	env := newStdioCreateEnv(t, true)
	const title = "stdio-approval"

	created, err := env.setup(env.stdio, title)

	require.NoError(t, err)
	env.requireWorktreeAndTmux(t, created, title)
	env.requireApprovalRoundTrip(t, created, title)
}

// R17: with the flag off the remote is refused before anything is created on the host.
func TestStdioRemoteSession_should_RefuseRemoteAndCreateNothing_When_FlagOff(t *testing.T) {
	env := newStdioCreateEnv(t, false)
	const title = "stdio-flag-off"

	_, err := env.setup(env.stdio, title)

	require.ErrorIs(t, err, remoteregistry.ErrKindDisabled)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	_, statErr := os.Stat(filepath.Join(env.basePath, title))
	require.True(t, os.IsNotExist(statErr), "no worktree may be created for a refused remote: %v", statErr)
}

// R4: the flag gates only the command-bearing kind; a direct ssh remote on the same registry is unchanged.
func TestStdioRemoteSession_should_StillCreateDirectRemote_When_FlagOff(t *testing.T) {
	env := newStdioCreateEnv(t, false)
	const title = "direct-flag-off"

	created, err := env.setup(env.direct, title)

	require.NoError(t, err)
	env.requireWorktreeAndTmux(t, created, title)
}

const (
	sshStubArg         = "__ssh_stub__"
	sshConfigFlagName  = "ssh_config_remotes"
	sshconfigAliasName = "dev-box"
	// The stub's canned ssh -G answer: a proxied alias, so the dial goes through `ssh -W`.
	stubFinalHop = "dev.example.com:2222"
)

// runSSHStub is the fake `ssh`: `-G -- <alias>` prints a canned resolution and `-W host:port -- <alias>`
// relays stdio to the sshd address given as its first argument.
func runSSHStub(args []string) int {
	if len(args) < 1 {
		return 2
	}
	sshdAddr, rest := args[0], args[1:]
	for _, a := range rest {
		switch a {
		case "-G":
			_, _ = os.Stdout.WriteString("hostname dev.example.com\nport 2222\nproxyjump jump.example.com\n")
			return 0
		case "-W":
			return runStdioRelay([]string{"relay", sshdAddr})
		}
	}
	return 2
}

// R3: session creation on an ssh_config alias whose final hop is reached through `ssh -W`, with the
// final hop's key (not a jump host's) trusted. The stub `ssh` on PATH answers `-G` and `-W`.
func TestCreateSession_SshconfigAlias(t *testing.T) {
	requireTmux(t)
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh: the in-process sshd runs commands through it")
	}
	exe, err := os.Executable()
	require.NoError(t, err)
	sshd := startNoAuthSSHD(t)
	env := newRemoteCreateEnv(t, sshd)

	binDir := t.TempDir()
	require.NoError(t, os.Chmod(binDir, 0o700))
	script := "#!/bin/sh\nexec '" + exe + "' " + sshStubArg + " '" + sshd.addr + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "ssh"), []byte(script), 0o700))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	sshCfg := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(sshCfg, []byte("Host "+sshconfigAliasName+"\n"), 0o600))
	t.Setenv("STAPLER_SQUAD_SSH_CONFIG", sshCfg)

	keyStore, _ := env.f.deps.RemoteStores()
	known, err := sshremote.NewKnownHostsStore(sshremote.WithKnownHostsPath(filepath.Join(t.TempDir(), "known_hosts")))
	require.NoError(t, err)
	require.NoError(t, known.Trust(stubFinalHop, sshd.hostKey), "only the final hop is trusted; the jump host has no entry")
	require.NoError(t, known.Trust(sshd.addr, sshd.hostKey))

	reg := remoteregistry.NewRegistry(remoteregistry.WithSSHPool(sshtransport.NewSSHClientPool()),
		remoteregistry.WithFlagEnabled(func(f string) bool { return f == sshConfigFlagName }))
	require.NoError(t, remoteregistry.RegisterBuiltinFactories(reg, remoteregistry.BuiltinDeps{
		Stores: func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return keyStore, known },
	}))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = reg.CloseAll(ctx)
	})
	env.f.deps.Remotes = func() *remoteregistry.Registry { return reg }

	const name = "alias-1"
	cfg := &config.Config{BranchPrefix: "session/", Remotes: []config.RemoteConfig{{
		Name: name, Kind: string(remotespec.KindSSHConfig), Alias: sshconfigAliasName, BasePath: env.basePath,
	}}}
	e := &stdioCreateEnv{remoteCreateEnv: env, cfg: cfg}
	const title = "sshconfig-approval"

	created, err := e.setup(&proccontract.RemoteTarget{Name: name, BasePath: env.basePath}, title)

	require.NoError(t, err)
	env.requireWorktreeAndTmux(t, created, title)
	env.requireApprovalRoundTrip(t, created, title)
}
