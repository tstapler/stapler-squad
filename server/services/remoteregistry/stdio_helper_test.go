package remoteregistry

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	gliderssh "github.com/gliderlabs/ssh"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

const stdioHelperArg = "__stdio_helper__"

// TestMain doubles as the fake wrapper: a re-exec of the test binary with stdioHelperArg first runs
// runStdioHelper instead of the tests.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == stdioHelperArg {
		os.Exit(runStdioHelper(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// runStdioHelper emulates a wrapper. Modes:
//
//	relay ADDR [PIDFILE]  records its pid, then copies stdio to and from a TCP address
//	silent                reads stdin and never writes
//	garbage               writes a non-SSH line, then reads stdin
//	crash                 writes one stderr line and exits 1
func runStdioHelper(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "relay":
		c, err := net.Dial("tcp", args[1])
		if err != nil {
			return 4
		}
		if len(args) > 2 {
			if err := os.WriteFile(args[2], []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
				return 5
			}
		}
		go func() { _, _ = io.Copy(c, os.Stdin); _ = c.(*net.TCPConn).CloseWrite() }()
		_, _ = io.Copy(os.Stdout, c)
	case "linger":
		// relay that ignores the end of its stdin and stays alive until signalled
		c, err := net.Dial("tcp", args[1])
		if err != nil {
			return 4
		}
		if len(args) > 2 {
			if err := os.WriteFile(args[2], []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
				return 5
			}
		}
		go func() { _, _ = io.Copy(c, os.Stdin) }()
		_, _ = io.Copy(os.Stdout, c)
		select {}
	case "silent":
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "garbage":
		_, _ = os.Stdout.WriteString("welcome to the wrapper\n")
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "crash":
		_, _ = os.Stderr.WriteString("wrapper: workspace not running\n")
		return 1
	default:
		return 2
	}
	return 0
}

// stdioSSHD is an in-process sshd that executes commands through the local shell, like a real one,
// and answers direct-streamlocal channels by connecting to the named local unix socket.
type stdioSSHD struct {
	Addr    string
	HostKey ssh.PublicKey
	signer  ssh.Signer
}

type sshdOptions struct {
	// AcceptKey, when set, requires public-key auth with exactly this key.
	AcceptKey ssh.PublicKey
	// StallExec makes every exec session signal StallEntered and then block until the client goes away.
	StallEntered chan struct{}
	// DenyStreamlocal refuses direct-streamlocal channels as administratively prohibited.
	DenyStreamlocal bool
}

func startStdioSSHD(t *testing.T, opts sshdOptions) *stdioSSHD {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromSigner(priv)
	require.NoError(t, err)
	srv := &gliderssh.Server{
		Handler: func(s gliderssh.Session) {
			if opts.StallEntered != nil {
				opts.StallEntered <- struct{}{}
				<-s.Context().Done()
				return
			}
			shellHandler(s)
		},
		ChannelHandlers: map[string]gliderssh.ChannelHandler{
			"session": gliderssh.DefaultSessionHandler,
			"direct-streamlocal@openssh.com": func(_ *gliderssh.Server, _ *ssh.ServerConn, nc ssh.NewChannel, _ gliderssh.Context) {
				serveStreamlocal(nc, opts.DenyStreamlocal)
			},
		},
	}
	if opts.AcceptKey != nil {
		want := opts.AcceptKey.Marshal()
		srv.PublicKeyHandler = func(_ gliderssh.Context, key gliderssh.PublicKey) bool {
			return string(key.Marshal()) == string(want)
		}
	}
	srv.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })
	return &stdioSSHD{Addr: ln.Addr().String(), HostKey: signer.PublicKey(), signer: signer}
}

func shellHandler(s gliderssh.Session) {
	cmd := safeexec.CommandContext(s.Context(), "sh", "-c", s.RawCommand())
	cmd.Stdin, cmd.Stdout = s, s
	cmd.Stderr = s.Stderr()
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		_ = s.Exit(0)
	case errors.As(err, &ee):
		_ = s.Exit(ee.ExitCode())
	default:
		_ = s.Exit(127)
	}
}

func serveStreamlocal(nc ssh.NewChannel, deny bool) {
	if deny {
		_ = nc.Reject(ssh.Prohibited, "streamlocal forwarding is disabled")
		return
	}
	var payload struct {
		Path     string
		Reserved string
		Port     uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &payload); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "bad payload")
		return
	}
	local, err := net.Dial("unix", payload.Path)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		_ = local.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(local, ch); _ = local.Close() }()
	go func() { defer wg.Done(); _, _ = io.Copy(ch, local); _ = ch.Close() }()
	wg.Wait()
}

// stdioHarness is a stdio factory wired to a fake wrapper in front of a stdioSSHD.
type stdioHarness struct {
	factory *stdioFactory
	reg     *Registry
	known   *sshremote.KnownHostsStore
	pool    *sshtransport.SSHClientPool
	rc      config.RemoteConfig
	sshd    *stdioSSHD
	env     map[string]string
}

// newStdioHarness builds a registry with the stdio kind enabled. mode and extra are the helper's
// arguments (for relay, extra follows the sshd address). The known-hosts file starts empty.
func newStdioHarness(t *testing.T, sshd *stdioSSHD, mode string, extra ...string) *stdioHarness {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	known, err := sshremote.NewKnownHostsStore(sshremote.WithKnownHostsPath(filepath.Join(t.TempDir(), "known_hosts")))
	require.NoError(t, err)
	pool := sshtransport.NewSSHClientPool()
	h := &stdioHarness{known: known, pool: pool, sshd: sshd, env: map[string]string{}}
	argv := []string{exe, stdioHelperArg, mode}
	if mode == "relay" || mode == "linger" {
		argv = append(argv, sshd.Addr)
	}
	argv = append(argv, extra...)
	h.rc = config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: argv, BasePath: "/"}
	lookup := func(name string) (config.RemoteConfig, bool) { return h.rc, name == h.rc.Name }
	h.reg = NewRegistry(WithSSHPool(pool), WithLookup(lookup), WithFlagEnabled(func(string) bool { return true }))
	stores := func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return nil, known }
	h.factory = newStdioFactory(BuiltinDeps{Stores: stores, Lookup: lookup}, pool)
	h.factory.username = func() string { return "tester" }
	h.factory.lookupEnv = func(k string) (string, bool) { v, ok := h.env[k]; return v, ok }
	require.NoError(t, h.reg.Register("stdio", h.factory))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.reg.CloseAll(ctx)
		_ = pool.Remove(h.rc.Name)
	})
	return h
}

// trust records key for the harness remote's identity, bound to its current target and command
// the way the trust flows do.
func (h *stdioHarness) trust(t *testing.T, key ssh.PublicKey) {
	t.Helper()
	require.NoError(t, h.known.TrustBound(h.identity(), key, remotespec.IdentityBinding(remotespec.KindStdio, h.rc.Target, h.rc.Command)))
}

func (h *stdioHarness) identity() string { return fmt.Sprintf("[stdio.%s.invalid]:22", h.rc.Name) }

// startAgent serves an in-memory SSH agent holding key on a unix socket and returns its path.
func startAgent(t *testing.T, key ed25519.PrivateKey) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ag")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
	ln, err := net.Listen("unix", sock)
	require.NoError(t, err)
	keyring := agent.NewKeyring()
	require.NoError(t, keyring.Add(agent.AddedKey{PrivateKey: key}))
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(keyring, c); _ = c.Close() }()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return sock
}
