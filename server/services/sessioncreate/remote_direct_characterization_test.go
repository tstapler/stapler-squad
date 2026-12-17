package sessioncreate

// Characterization (Story 2.1.0b): pins today's direct-remote session-create path against a
// real sshd that executes real commands, before the transport seam refactor (Epic 2.1).
//
// Two sshds are used. The repo's tests/e2e/sshd binary (built and spawned here) proves
// worktree and tmux creation; it has no direct-streamlocal channel handler, so the approval
// round trip, which dials the remote unix socket over SSH, runs against an in-process sshd
// with the same exec behavior plus that handler. Story 7.1.2 extends this for the wrapper path.
//
// Not parallel: keyring.MockInit swaps the process-global keyring backend.

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	gliderssh "github.com/gliderlabs/ssh"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type charSSHD struct {
	addr    string
	hostKey ssh.PublicKey
}

// startRepoTestSSHD builds tests/e2e/sshd and runs it on an OS-assigned loopback port.
func startRepoTestSSHD(t *testing.T) charSSHD {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	bin := filepath.Join(t.TempDir(), "sshd")

	buildCtx, cancelBuild := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelBuild()
	build := safeexec.CommandContext(buildCtx, "go", "build", "-o", bin, "./tests/e2e/sshd")
	build.Dir = root
	build.Env = os.Environ()
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build tests/e2e/sshd here (go toolchain or sources unavailable): %v\n%s", err, out)
	}

	runCtx, cancelRun := context.WithCancel(context.Background())
	cmd := safeexec.CommandContext(runCtx, bin, "-port", "0")
	cmd.Env = os.Environ()
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { cancelRun(); _ = cmd.Wait() })

	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err, "sshd did not print its READY line")
	var port int
	_, err = fmt.Sscanf(strings.TrimSpace(line), "READY %d", &port)
	require.NoError(t, err, line)
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	// The binary generates its host key at start, so trust-on-first-use: record what it presents.
	var seen ssh.PublicKey
	c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            "probe",
		Auth:            []ssh.AuthMethod{ssh.Password("x")},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { seen = k; return nil },
		Timeout:         5 * time.Second,
	})
	if err == nil {
		_ = c.Close()
	}
	require.NotNil(t, seen, "sshd never presented a host key: %v", err)
	return charSSHD{addr: addr, hostKey: seen}
}

// startInProcessSSHD runs commands through a real shell like tests/e2e/sshd and also
// serves direct-streamlocal channels, which the approval relay needs.
func startInProcessSSHD(t *testing.T) charSSHD {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromSigner(priv)
	require.NoError(t, err)
	srv := &gliderssh.Server{
		Handler:          shellHandler,
		PublicKeyHandler: func(gliderssh.Context, gliderssh.PublicKey) bool { return true },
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

func shellHandler(s gliderssh.Session) {
	cmd := safeexec.CommandContext(s.Context(), "sh", "-c", s.RawCommand())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s, s, s.Stderr()
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		_ = s.Exit(0)
	case errors.As(err, &exitErr):
		_ = s.Exit(exitErr.ExitCode())
	default:
		_ = s.Exit(1)
	}
}

func streamlocalHandler(_ *gliderssh.Server, _ *ssh.ServerConn, nc ssh.NewChannel, _ gliderssh.Context) {
	var msg struct {
		SocketPath string
		Reserved0  string
		Reserved1  uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &msg); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	conn, err := net.Dial("unix", msg.SocketPath)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(ch, conn); _ = ch.CloseWrite() }()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(conn, ch)
		_ = conn.(*net.UnixConn).CloseWrite()
	}()
	go func() { wg.Wait(); _ = ch.Close(); _ = conn.Close() }()
}

// remoteCreateEnv is a handler wired to one remote plus the "remote" repo and base path.
type remoteCreateEnv struct {
	f        *fixture
	pool     *sshtransport.SSHClientPool
	repoPath string
	basePath string
	remote   *proccontract.RemoteTarget
}

func newRemoteCreateEnv(t *testing.T, sshd charSSHD) *remoteCreateEnv {
	t.Helper()
	keyring.MockInit()

	repoPath := t.TempDir()
	repo, err := gogit.PlainInit(repoPath, false)
	require.NoError(t, err)
	wt, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "README.md"), []byte("remote repo\n"), 0o644)) //nolint:gosec // test fixture
	_, err = wt.Add("README.md")
	require.NoError(t, err)
	_, err = wt.Commit("initial", &gogit.CommitOptions{Author: &object.Signature{Name: "T", Email: "t@localhost", When: time.Now()}})
	require.NoError(t, err)

	knownHosts, err := sshremote.NewKnownHostsStore()
	require.NoError(t, err)
	require.NoError(t, knownHosts.Trust(sshd.addr, sshd.hostKey))
	keyStore := sshremote.NewKeyStore()
	_, err = keyStore.GenerateAndStoreIdentity(context.Background(), "char-remote")
	require.NoError(t, err)

	env := &remoteCreateEnv{
		f:        newFixture(t),
		pool:     sshtransport.NewSSHClientPool(),
		repoPath: repoPath,
		// Short: the approval socket lives under the worktree and unix paths cap near 104 bytes.
		basePath: shortBase(t),
	}
	env.f.deps.RemoteStores = func() (*sshremote.KeyStore, *sshremote.KnownHostsStore) { return keyStore, knownHosts }
	env.f.useRemotePool(t, env.pool)
	env.remote = &proccontract.RemoteTarget{Name: "char-remote", Host: sshd.addr, User: "tester", BasePath: env.basePath, IdentityRef: "char-remote"}
	return env
}

// shortBase is under /tmp, not $TMPDIR, which on macOS is already ~50 bytes.
func shortBase(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ssq-c-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

type createdRemote struct {
	target       proccontract.ExecutionTarget
	worktreePath string
	branch       string
	sessionType  domain.SessionType
}

func (e *remoteCreateEnv) create(t *testing.T, title string) createdRemote {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	target, override, warning, sessionType, branch, _, err := e.f.handler().setupRemoteSessionTarget(ctx,
		&sessionv1.CreateSessionRequest{Title: title}, &config.Config{BranchPrefix: "session/"},
		e.remote, true, domain.SessionTypeNewWorktree, e.repoPath, "", "sh")
	require.NoError(t, err)
	require.Empty(t, warning)
	return createdRemote{target: target, worktreePath: override, branch: branch, sessionType: sessionType}
}

func (e *remoteCreateEnv) requireWorktreeAndTmux(t *testing.T, c createdRemote, title string) {
	t.Helper()
	require.True(t, c.target.IsRemote(), "execution target must be remote")
	require.Equal(t, filepath.Join(e.basePath, title), c.worktreePath, "worktree lives under the remote base_path")
	require.Equal(t, "session/"+title, c.branch)
	require.Equal(t, domain.SessionTypeExistingWorktree, c.sessionType, "created worktree is remapped to an attach")

	info, err := os.Stat(c.worktreePath)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	head, err := safeexec.CommandContext(context.Background(), "git", "-C", c.worktreePath, "rev-parse", "--abbrev-ref", "HEAD").CombinedOutput()
	require.NoError(t, err, string(head))
	require.Equal(t, c.branch, strings.TrimSpace(string(head)))

	sessionName := "staplersquad_" + title
	has := func() bool {
		cmd := safeexec.CommandContext(context.Background(), tmux.Binary(), tmux.ResolveSocket(e.f.socket).Args("has-session", "-t", sessionName)...)
		return cmd.Run() == nil
	}
	wait.RequireEventually(t, has, 10*time.Second, 50*time.Millisecond, "tmux session %s must exist", sessionName)
}

func requireTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(tmux.Binary()); err != nil {
		t.Skipf("tmux unavailable (%s): the remote tmux bring-up cannot be characterized here", tmux.Binary())
	}
}

// Pins worktree + tmux creation against the repo's own test sshd.
func TestRemoteDirectSession_should_CreateWorktreeAndTmux_When_RemoteIsRepoTestSshd(t *testing.T) {
	requireTmux(t)
	env := newRemoteCreateEnv(t, startRepoTestSSHD(t))
	created := env.create(t, "char-repo-sshd")
	env.requireWorktreeAndTmux(t, created, "char-repo-sshd")
}

// Pins the full path including the approval relay round trip.
func TestRemoteDirectSession_should_CreateWorktreeTmuxAndApprovalRoundTrip_When_RemoteIsTestSshd(t *testing.T) {
	requireTmux(t)
	env := newRemoteCreateEnv(t, startInProcessSSHD(t))
	const title = "char-approval"
	created := env.create(t, title)
	env.requireWorktreeAndTmux(t, created, title)

	env.requireApprovalRoundTrip(t, created, title)
}

// requireApprovalRoundTrip wires the remote approval relay for created and plays the remote agent's
// hook against it over direct-streamlocal.
func (e *remoteCreateEnv) requireApprovalRoundTrip(t *testing.T, created createdRemote, title string) {
	t.Helper()
	env := e
	handler := &recordingPermissionHandler{reply: `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`}
	env.f.deps.PermissionHandler = func() sshremote.PermissionRequestHandler { return handler }
	inst, err := instance.NewInstance(instance.InstanceOptions{Title: title, Path: t.TempDir(), ExecutionTarget: created.target})
	require.NoError(t, err)
	t.Cleanup(func() { inst.Driver().Stop(); inst.Driver().Join() })

	require.NoError(t, env.f.handler().setupRemoteApprovalHooks(inst, created.worktreePath, title))
	t.Cleanup(func() { _ = inst.Destroy() }) // stops the relay via destroyChain

	socketPath := sshremote.RemoteApprovalSocketPath(created.worktreePath, inst.GetStableID())
	settings, err := os.ReadFile(filepath.Join(created.worktreePath, ".claude", "settings.local.json"))
	require.NoError(t, err, "hook config must be injected into the remote worktree")
	require.Contains(t, string(settings), socketPath)

	// Stand in for the remote agent's hook: listen on the socket, send the payload, read the verdict.
	token := hookToken(t, settings)
	ln, err := net.Listen("unix", socketPath)
	require.NoError(t, err)
	defer ln.Close()
	type exchange struct {
		resp []byte
		err  error
	}
	done := make(chan exchange, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- exchange{err: err}
			return
		}
		defer conn.Close()
		payload, _ := json.Marshal(map[string]any{"token": token, "request": json.RawMessage(`{"tool_name":"Bash"}`)})
		if _, err := conn.Write(payload); err != nil {
			done <- exchange{err: err}
			return
		}
		_ = conn.(*net.UnixConn).CloseWrite()
		resp, err := io.ReadAll(conn)
		done <- exchange{resp, err}
	}()
	select {
	case ex := <-done:
		require.NoError(t, ex.err)
		require.JSONEq(t, handler.reply, string(ex.resp))
	case <-time.After(30 * time.Second):
		t.Fatal("approval round trip did not complete")
	}
	require.JSONEq(t, `{"tool_name":"Bash"}`, handler.body())
	require.Equal(t, inst.GetStableID(), handler.sessionHeader())
}

// hookToken extracts the relay's bearer token from the injected hook command, the only
// place a remote agent ever learns it.
func hookToken(t *testing.T, settings []byte) string {
	t.Helper()
	m := regexp.MustCompile(`token\\":\\"([^\\"]+)\\"`).FindSubmatch(settings)
	require.NotNil(t, m, "hook command must embed the bearer token: %s", settings)
	return string(m[1])
}

type recordingPermissionHandler struct {
	reply string
	mu    sync.Mutex
	b     string
	hdr   string
}

func (h *recordingPermissionHandler) HandlePermissionRequest(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	h.b, h.hdr = string(data), r.Header.Get("X-CS-Session-ID")
	h.mu.Unlock()
	_, _ = w.Write([]byte(h.reply))
}

func (h *recordingPermissionHandler) body() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.b
}

func (h *recordingPermissionHandler) sessionHeader() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hdr
}
