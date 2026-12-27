package remoteregistry

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

// BannerTimeout bounds how long a probe waits for the wrapper's first SSH bytes. A stopped or
// autostarting workspace can be slow, so it is generous; a silent live process is reported as a
// wrapper that did not respond.
const BannerTimeout = 30 * time.Second

const sshBannerPrefix = "SSH-2.0-"

// stdioFactory builds transports for kind stdio: an operator-named wrapper whose stdin and stdout
// carry an SSH connection that this process terminates with the native client, so pooling, host-key
// pinning, real exit statuses and streamlocal approvals work as for a direct remote.
type stdioFactory struct {
	deps BuiltinDeps
	pool *sshtransport.SSHClientPool
	// gate, when set, refuses a dial while the kind's feature flag is off (set by Registry.Register).
	gate func() error
	// onWrapperExit, when set, runs after the exit log line is written (test seam).
	onWrapperExit func()

	// Seams for tests; the defaults read the real process environment and filesystem.
	lookupEnv     func(string) (string, bool)
	resolveBinary func(string) (string, error)
	lookPath      func(string) (string, error)
	username      func() string
	clock         cmdtransport.Clock
	bannerTimeout time.Duration
}

func newStdioFactory(deps BuiltinDeps, pool *sshtransport.SSHClientPool) *stdioFactory {
	return &stdioFactory{
		deps: deps, pool: pool,
		lookupEnv:     os.LookupEnv,
		resolveBinary: cmdtransport.ResolveBinary,
		lookPath:      exec.LookPath,
		username:      localUsername,
		bannerTimeout: BannerTimeout,
	}
}

// localUsername is the SSH login name: the local account, as `ssh` itself would choose when a
// ProxyCommand-style wrapper fronts the connection and no user is configured.
func localUsername() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// Validate checks that the argv expands for the remote's target. It does not resolve the binary:
// a remote saved while its wrapper is not installed is still a valid config.
func (f *stdioFactory) Validate(rc *config.RemoteConfig) error {
	if _, err := expandArgv(rc); err != nil {
		return err
	}
	if rc.IdentityFile != "" {
		if _, err := loadIdentityFile(rc.IdentityFile); err != nil {
			return err
		}
	}
	return nil
}

// Pin resolves Command[0] to its vetted absolute path (ADR-002 item 4) so the saved config, its
// host-key binding and every exec name the same file. A wrapper that is not installed yet is left
// as typed and found, or not, by the wrapper_found step; one that exists but fails vetting is
// rejected here. A placeholder in argv[0] is left alone.
func (f *stdioFactory) Pin(rc *config.RemoteConfig) error {
	if len(rc.Command) == 0 || strings.ContainsAny(rc.Command[0], "{}") {
		return nil
	}
	_, err := f.resolveBinary(rc.Command[0])
	switch {
	case err == nil:
		// Pin the path as found, not its symlink target: a Homebrew or Nix upgrade deletes the old target.
		pinned := rc.Command[0]
		if !filepath.IsAbs(pinned) {
			if pinned, err = f.lookPath(pinned); err != nil {
				return err
			}
		}
		rc.Command = append([]string{pinned}, rc.Command[1:]...)
		return nil
	case errors.Is(err, cmdtransport.ErrBinaryNotFound):
		return nil
	default:
		return err
	}
}

func expandArgv(rc *config.RemoteConfig) ([]string, error) {
	if len(rc.Command) == 0 {
		return nil, errors.New("command is required")
	}
	return remotespec.CommandArgv(rc.Command).Expand(remotespec.TargetName(rc.Target), rc.Name)
}

// Build wires one runner for the remote. Like the direct kind, the runner re-reads the remote's
// config at every dial, so an edited command or target is followed by a fresh transport only
// through the registry's config fingerprint, and a deleted remote stops dialing.
func (f *stdioFactory) Build(rc *config.RemoteConfig) (Transport, error) {
	var knownHosts *sshremote.KnownHostsStore
	if f.deps.Stores != nil {
		_, knownHosts = f.deps.Stores()
	}
	if knownHosts == nil {
		return nil, errors.New("remote session support is not configured on this server")
	}
	t := newResolvedSSHTransport(rc.Name, f.pool, f.dialResolver(*rc, knownHosts, nil))
	return &stdioTransport{sshTransport: t, f: f, captured: *rc, knownHosts: knownHosts}, nil
}

func (f *stdioFactory) bindRegistry(r *Registry) {
	f.gate = func() error { _, err := r.CheckEnabled(remotespec.KindStdio); return err }
}

func (f *stdioFactory) current(captured config.RemoteConfig) (config.RemoteConfig, error) {
	if f.deps.Lookup == nil {
		return captured, nil
	}
	c, ok := f.deps.Lookup(captured.Name)
	if !ok {
		return config.RemoteConfig{}, sshtransport.ErrDialTargetGone
	}
	return c, nil
}

// dialResolver reads the remote's command, environment and host-key pin afresh on every dial. observe,
// when set, sees the dialed connection's first bytes (the probe uses it to report the banner step).
func (f *stdioFactory) dialResolver(captured config.RemoteConfig, knownHosts *sshremote.KnownHostsStore, observe *bannerObserver) dialResolveFunc {
	return func(ctx context.Context) (sshtransport.SSHTarget, ssh.ClientConfig, error) {
		if f.gate != nil {
			if err := f.gate(); err != nil {
				// Flag off: end the pooled connection (and so its wrapper) and stop the runner
				// from falling back to its last good target, which would keep serving.
				_ = f.pool.Remove(captured.Name)
				return sshtransport.SSHTarget{}, ssh.ClientConfig{}, fmt.Errorf("%w: %w", err, sshtransport.ErrDialTargetGone)
			}
		}
		rc, err := f.current(captured)
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		argv, err := expandArgv(&rc)
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		env, err := cmdtransport.AllowedEnv(f.lookupEnv, cmdtransport.EnvOptions{Passthrough: rc.EnvPassthrough})
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		identity := remotespec.HostKeyIdentity(remotespec.KindStdio, rc.Name)
		// A key trusted for another target or command must not vouch for this one, however the
		// config changed; forgetting it makes the dial fail as unknown, i.e. needs trust.
		if _, err := knownHosts.EnforceBinding(identity, remotespec.IdentityBinding(remotespec.KindStdio, rc.Target, rc.Command)); err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, fmt.Errorf("check trusted host key binding: %w", err)
		}
		auth, err := f.authMethods(rc.IdentityFile)
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		target := sshtransport.SSHTarget{
			Name:        rc.Name,
			Addr:        identity,
			Dial:        f.dialFunc(rc.Name, argv, env, observe),
			Fingerprint: stdioFingerprint{Argv: argv, Env: env, Auth: auth.fingerprint, HostKeyPin: knownHosts.PinFingerprint(identity)}.digest(),
		}
		return target, ssh.ClientConfig{User: f.username(), Auth: auth.methods, HostKeyCallback: knownHosts.HostKeyCallback()}, nil
	}
}

// stdioFingerprint holds what decides whether a pooled connection may be reused: the command, the
// passed-through variable names, the offered credentials and the trusted host-key pin.
type stdioFingerprint struct {
	Argv       []string
	Env        []string
	Auth       string
	HostKeyPin string
}

func (p stdioFingerprint) digest() string {
	sum := sha256.New()
	for _, a := range p.Argv {
		sum.Write([]byte(a))
		sum.Write([]byte{0})
	}
	names := make([]string, 0, len(p.Env))
	for _, kv := range p.Env {
		name, _, _ := strings.Cut(kv, "=")
		names = append(names, name)
	}
	sort.Strings(names)
	sum.Write([]byte(strings.Join(names, ",")))
	sum.Write([]byte{0})
	sum.Write([]byte(p.Auth))
	sum.Write([]byte{0})
	sum.Write([]byte(p.HostKeyPin))
	return hex.EncodeToString(sum.Sum(nil))
}

// dialFunc starts the wrapper and returns its stdio as the SSH transport conn. The binary is
// resolved again at every start, so a replaced or loosened wrapper is caught at exec time.
func (f *stdioFactory) dialFunc(remote string, argv, env []string, observe *bannerObserver) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		// The seeded boot-time target dials without re-resolving, so the flag is checked here too.
		if f.gate != nil {
			if err := f.gate(); err != nil {
				return nil, err
			}
		}
		bin, err := f.resolveBinary(argv[0])
		if err != nil {
			RecordProcessStart(remotespec.KindStdio, remote, StartError)
			return nil, &wrapperError{step: remotespec.StepWrapperFound, err: err}
		}
		run := append([]string{bin}, argv[1:]...)
		pc, err := cmdtransport.StartProcessConn(ctx, run, cmdtransport.ConnOptions{
			Options: cmdtransport.Options{Env: env},
			Clock:   f.clock,
		})
		if err != nil {
			RecordProcessStart(remotespec.KindStdio, remote, StartError)
			return nil, &wrapperError{step: remotespec.StepWrapperFound, err: err}
		}
		RecordProcessStart(remotespec.KindStdio, remote, StartOK)
		f.logWrapperLifecycle(remote, pc.Process())
		if observe == nil {
			return pc, nil
		}
		return observe.check(ctx, pc, f.bannerTimeout, f.now)
	}
}

// logWrapperLifecycle logs the wrapper's start now and its exit code and duration when it is reaped.
// It never logs argv, environment, output or fingerprints.
func (f *stdioFactory) logWrapperLifecycle(remote string, p *cmdtransport.Process) {
	started := f.now()
	log.Info("remote wrapper started", "remote", remote, "kind", remotespec.KindStdio)
	go func() { // ends when the wrapper process is reaped, so it cannot outlive its process
		err := p.Wait()
		log.Info("remote wrapper exited", "remote", remote, "kind", remotespec.KindStdio,
			"exit_code", exitCode(err), "duration", f.now().Sub(started))
		if f.onWrapperExit != nil {
			f.onWrapperExit()
		}
	}()
}

// exitCode is the wrapper's exit status: 0 on success, -1 when it ended by signal or without a status.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func (f *stdioFactory) now() time.Time {
	if f.clock != nil {
		return f.clock.Now()
	}
	return time.Now()
}

// wrapperError carries which probe step a dial failure belongs to.
type wrapperError struct {
	step remotespec.ProbeStepID
	err  error
}

func (e *wrapperError) Error() string { return e.err.Error() }
func (e *wrapperError) Unwrap() error { return e.err }

// bannerObserver peeks the first bytes of a wrapper conn for the probe and records the result.
type bannerObserver struct {
	stderrTail func() []byte
	result     *remotespec.ProbeStep
}

// check waits for the SSH identification string, giving up at timeout or when ctx ends. On success
// it returns a conn that replays the peeked bytes; otherwise it closes the wrapper and returns a
// *wrapperError for step ssh_banner.
func (o *bannerObserver) check(ctx context.Context, pc *cmdtransport.ProcessConn, timeout time.Duration, now func() time.Time) (net.Conn, error) {
	o.stderrTail = func() []byte { return pc.Process().StderrTail() }
	br := bufio.NewReaderSize(pc, 512)
	_ = pc.SetReadDeadline(now().Add(timeout))
	// A past deadline wakes the blocked Peek; ctx ending is then told apart from the timeout below.
	stopWake := context.AfterFunc(ctx, func() { _ = pc.SetReadDeadline(time.Unix(1, 0)) })
	head, err := br.Peek(len(sshBannerPrefix))
	stopWake()
	_ = pc.SetReadDeadline(time.Time{})
	fail := func(cause string, cerr error) (net.Conn, error) {
		_ = pc.Close()
		*o.result = remotespec.FailStep(remotespec.StepSSHBanner, cause)
		return nil, &wrapperError{step: remotespec.StepSSHBanner, err: cerr}
	}
	switch {
	case err == nil && bytes.Equal(head, []byte(sshBannerPrefix)):
		*o.result = remotespec.PassStep(remotespec.StepSSHBanner)
		return &replayConn{Conn: pc, r: br}, nil
	case err == nil:
		return fail("wrapper wrote something other than an SSH banner first", errors.New("not an SSH banner"))
	case ctx.Err() != nil:
		return fail("probe was cancelled before an SSH banner arrived", ctx.Err())
	case isTimeout(err):
		return fail("wrapper did not respond with an SSH banner in time", err)
	default:
		return fail("wrapper exited before writing an SSH banner", err)
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// replayConn serves reads from r, which holds bytes already pulled off the conn.
type replayConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *replayConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// stdioTransport is the stdio Transport: the shared SSH runner, PTY factory and views plus the
// host-key presenter and probe the trust flow and Test connection need.
type stdioTransport struct {
	*sshTransport
	f          *stdioFactory
	captured   config.RemoteConfig
	knownHosts *sshremote.KnownHostsStore

	connectedOnce sync.Once
}

var (
	_ HostKeyPresenter = (*stdioTransport)(nil)
	_ Prober           = (*stdioTransport)(nil)
)

// Shutdown ends the remote's pooled connection, and with it the wrapper process group.
func (t *stdioTransport) Shutdown() { _ = t.f.pool.Remove(t.captured.Name) }

// PresentHostKey starts the wrapper and runs the handshake with a callback that accepts and
// captures whatever key is presented, then closes the connection. It never touches the pool, so the
// accept-all callback cannot get a connection pooled under the remote's name.
func (t *stdioTransport) PresentHostKey(ctx context.Context) (ssh.PublicKey, error) {
	var captured ssh.PublicKey
	resolve := t.f.dialResolver(t.captured, t.knownHosts, nil)
	target, cfg, err := resolve(ctx)
	if err != nil {
		return nil, err
	}
	cfg.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
		captured = key
		return nil
	}
	cfg.Auth = nil
	client, dialErr := sshtransport.DialFresh(ctx, target, cfg)
	if client != nil {
		_ = client.Close()
	}
	if captured != nil {
		return captured, nil
	}
	if dialErr == nil {
		dialErr = errors.New("no host key was presented")
	}
	return nil, dialErr
}
