package remoteregistry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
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
	"github.com/tstapler/stapler-squad/session/sshconfig"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

// sshconfigFactory builds transports for kind sshconfig: the alias is resolved by `ssh -G`; a direct
// alias dials TCP with the native client, a proxied one (ProxyJump or ProxyCommand) runs `ssh -W` and
// speaks SSH over its stdio. Either way the final hop's host key is pinned by our own callback.
type sshconfigFactory struct {
	deps BuiltinDeps
	pool *sshtransport.SSHClientPool
	// gate refuses a dial while the kind's feature flag is off (set by Registry.Register).
	gate func() error

	// Seams for tests; the defaults use the real ssh, environment and clock.
	resolver      func() *sshconfig.Resolver
	startConn     func(ctx context.Context, argv, env []string) (*cmdtransport.ProcessConn, error)
	dialTCP       func(ctx context.Context, hostPort string) (net.Conn, error)
	lookupEnv     func(string) (string, bool)
	username      func() string
	clock         cmdtransport.Clock
	bannerTimeout time.Duration

	resolverOnce sync.Once
	resolverVal  *sshconfig.Resolver
}

func newSSHConfigFactory(deps BuiltinDeps, pool *sshtransport.SSHClientPool) *sshconfigFactory {
	f := &sshconfigFactory{
		deps: deps, pool: pool,
		lookupEnv:     os.LookupEnv,
		username:      localUsername,
		bannerTimeout: BannerTimeout,
	}
	f.resolver = func() *sshconfig.Resolver {
		f.resolverOnce.Do(func() {
			f.resolverVal = sshconfig.New(sshconfig.ConfigPathFromEnv(os.Getenv))
		})
		return f.resolverVal
	}
	f.dialTCP = func(ctx context.Context, hostPort string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", hostPort)
	}
	f.startConn = func(ctx context.Context, argv, env []string) (*cmdtransport.ProcessConn, error) {
		bin, err := cmdtransport.ResolveBinary(argv[0])
		if err != nil {
			return nil, &wrapperError{step: remotespec.StepWrapperFound, err: err}
		}
		pc, err := cmdtransport.SSHWDial(ctx, append([]string{bin}, argv[1:]...), cmdtransport.ConnOptions{
			Options: cmdtransport.Options{Env: env}, Clock: f.clock,
		})
		if err != nil {
			return nil, &wrapperError{step: remotespec.StepWrapperFound, err: err}
		}
		return pc, nil
	}
	return f
}

func (f *sshconfigFactory) bindRegistry(r *Registry) {
	f.gate = func() error { _, err := r.CheckEnabled(remotespec.KindSSHConfig); return err }
}

// Validate checks the alias grammar. Membership is checked at resolve time, never here, so saving a
// remote never spawns ssh.
func (f *sshconfigFactory) Validate(rc *config.RemoteConfig) error {
	if _, err := remotespec.NewSSHConfigAlias(rc.Alias); err != nil {
		return err
	}
	if rc.IdentityFile != "" {
		if _, err := loadIdentityFile(rc.IdentityFile); err != nil {
			return err
		}
	}
	return nil
}

func (f *sshconfigFactory) Build(rc *config.RemoteConfig) (Transport, error) {
	var knownHosts *sshremote.KnownHostsStore
	if f.deps.Stores != nil {
		_, knownHosts = f.deps.Stores()
	}
	if knownHosts == nil {
		return nil, errors.New("remote session support is not configured on this server")
	}
	t := newResolvedSSHTransport(rc.Name, f.pool, f.dialResolver(*rc, knownHosts, nil, nil))
	return &sshconfigTransport{sshTransport: t, f: f, captured: *rc, knownHosts: knownHosts}, nil
}

func (f *sshconfigFactory) current(captured config.RemoteConfig) (config.RemoteConfig, error) {
	if f.deps.Lookup == nil {
		return captured, nil
	}
	c, ok := f.deps.Lookup(captured.Name)
	if !ok {
		return config.RemoteConfig{}, sshtransport.ErrDialTargetGone
	}
	return c, nil
}

// hostKeyName is the known-hosts host the final hop's key is stored under: HostKeyAlias when set, else
// [hostname]:port. It is never the jump host.
func hostKeyName(r sshconfig.ResolvedSSHConfig) string {
	if r.HostKeyAlias != "" {
		return net.JoinHostPort(r.HostKeyAlias, "22")
	}
	return net.JoinHostPort(r.Host, fmt.Sprint(r.Port))
}

// resolved is one dial's resolution.
type resolved struct {
	rc    config.RemoteConfig
	alias remotespec.SSHConfigAlias
	cfg   sshconfig.ResolvedSSHConfig
}

func (f *sshconfigFactory) resolve(ctx context.Context, captured config.RemoteConfig) (resolved, error) {
	rc, err := f.current(captured)
	if err != nil {
		return resolved{}, err
	}
	alias, err := remotespec.NewSSHConfigAlias(rc.Alias)
	if err != nil {
		return resolved{}, err
	}
	cfg, err := f.resolver().Resolve(ctx, alias)
	if err != nil {
		return resolved{}, err
	}
	if cfg.Host == "" || cfg.Port == 0 {
		return resolved{}, errors.New("ssh -G did not report a hostname and port for the alias")
	}
	return resolved{rc: rc, alias: alias, cfg: cfg}, nil
}

// dialResolver resolves the alias afresh on every dial and builds the target and client config for its
// final hop. observe, when set, sees a proxied connection's first bytes; report, when set, receives the
// resolution for the probe.
func (f *sshconfigFactory) dialResolver(captured config.RemoteConfig, knownHosts *sshremote.KnownHostsStore, observe *bannerObserver, report *resolved) dialResolveFunc {
	return func(ctx context.Context) (sshtransport.SSHTarget, ssh.ClientConfig, error) {
		if f.gate != nil {
			if err := f.gate(); err != nil {
				_ = f.pool.Remove(captured.Name)
				return sshtransport.SSHTarget{}, ssh.ClientConfig{}, fmt.Errorf("%w: %w", err, sshtransport.ErrDialTargetGone)
			}
		}
		res, err := f.resolve(ctx, captured)
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		if report != nil {
			*report = res
		}
		auth, err := f.authMethods(pickIdentityFile(res))
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		user := res.cfg.User
		if user == "" {
			user = f.username()
		}
		name := hostKeyName(res.cfg)
		target := sshtransport.SSHTarget{
			Name: res.rc.Name,
			Addr: name,
			Dial: f.dialFunc(res, observe),
			Fingerprint: sshconfigFingerprint{
				HostKey: name, Via: res.cfg.Via(), User: user,
				Auth: auth.fingerprint, HostKeyPin: knownHosts.PinFingerprint(name),
			}.digest(),
		}
		return target, ssh.ClientConfig{User: user, Auth: auth.methods, HostKeyCallback: knownHosts.HostKeyCallback()}, nil
	}
}

// pickIdentityFile is the operator-named identity_file, else the first IdentityFile that ssh -G
// reported and that is a usable key (defaults such as ~/.ssh/id_rsa usually do not exist).
func pickIdentityFile(res resolved) string {
	if res.rc.IdentityFile != "" {
		return res.rc.IdentityFile
	}
	home, _ := os.UserHomeDir()
	for _, p := range res.cfg.IdentityFiles {
		if strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, p[2:])
		}
		if _, err := loadIdentityFile(p); err == nil {
			return p
		}
	}
	return ""
}

type sshconfigFingerprint struct {
	HostKey, Via, User, Auth, HostKeyPin string
}

func (p sshconfigFingerprint) digest() string {
	sum := sha256.New()
	for _, s := range []string{p.HostKey, p.Via, p.User, p.Auth, p.HostKeyPin} {
		sum.Write([]byte(s))
		sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// authMethods offers the agent and the operator's identity file, exactly as the stdio kind does.
func (f *sshconfigFactory) authMethods(identityFile string) (stdioAuth, error) {
	return (&stdioFactory{lookupEnv: f.lookupEnv}).authMethods(identityFile)
}

// dialFunc opens the transport conn for the final hop: TCP when nothing sits in between, otherwise
// `ssh -W` whose stdio is the conn.
func (f *sshconfigFactory) dialFunc(res resolved, observe *bannerObserver) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		if f.gate != nil {
			if err := f.gate(); err != nil {
				return nil, err
			}
		}
		if !res.cfg.Proxied() {
			return f.dialTCP(ctx, res.cfg.HostPort())
		}
		env, err := cmdtransport.AllowedEnv(f.lookupEnv, cmdtransport.EnvOptions{})
		if err != nil {
			return nil, err
		}
		argv := cmdtransport.SSHWArgv(f.resolver().ConfigArgs(), res.cfg.Host, res.cfg.Port, res.alias.String())
		pc, err := f.startConn(ctx, argv, env)
		if err != nil {
			RecordProcessStart(remotespec.KindSSHConfig, res.rc.Name, StartError)
			return nil, err
		}
		RecordProcessStart(remotespec.KindSSHConfig, res.rc.Name, StartOK)
		log.Info("remote ssh -W started", "remote", res.rc.Name, "kind", remotespec.KindSSHConfig)
		if observe == nil {
			return pc, nil
		}
		return observe.check(ctx, pc, f.bannerTimeout, time.Now)
	}
}

// sshconfigTransport is the sshconfig Transport: the shared SSH runner plus the host-key presenter,
// host-key target and probe that the trust flow and Test connection need.
type sshconfigTransport struct {
	*sshTransport
	f          *sshconfigFactory
	captured   config.RemoteConfig
	knownHosts *sshremote.KnownHostsStore

	connectedOnce sync.Once
}

var (
	_ HostKeyPresenter = (*sshconfigTransport)(nil)
	_ HostKeyTargeter  = (*sshconfigTransport)(nil)
	_ Prober           = (*sshconfigTransport)(nil)
)

// Shutdown ends the remote's pooled connection, and with it any `ssh -W` process.
func (t *sshconfigTransport) Shutdown() { _ = t.f.pool.Remove(t.captured.Name) }

// HostKeyTarget names the final hop's known-hosts entry and the text a trust decision shows.
func (t *sshconfigTransport) HostKeyTarget(ctx context.Context) (HostKeyTarget, error) {
	res, err := t.f.resolve(ctx, t.captured)
	if err != nil {
		return HostKeyTarget{}, err
	}
	return HostKeyTarget{
		Identity: hostKeyName(res.cfg),
		Binding:  remotespec.IdentityBinding(remotespec.KindSSHConfig, res.cfg.HostPort(), nil),
		Prompt:   sshremote.FinalHopTrustPrompt(res.cfg.HostPort(), res.cfg.Via()),
	}, nil
}

// PresentHostKey dials the final hop with a callback that captures whatever key is presented, then
// closes; it never touches the pool.
func (t *sshconfigTransport) PresentHostKey(ctx context.Context) (ssh.PublicKey, error) {
	var captured ssh.PublicKey
	target, cfg, err := t.f.dialResolver(t.captured, t.knownHosts, nil, nil)(ctx)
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

// Probe runs ssh_config, ssh_banner (proxied aliases only), host_key, ssh_auth, command_ran and
// exit_roundtrip, then the shared base_path, tmux_git, shell_tools and approvals steps.
func (t *sshconfigTransport) Probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error) {
	report, err := t.probe(ctx, basePath)
	t.recordProbe(report)
	return report, err
}

func (t *sshconfigTransport) recordProbe(report remotespec.ProbeReport) {
	var failed []string
	for _, s := range report.Steps {
		RecordProbeStep(remotespec.KindSSHConfig, s.ID, s.Outcome)
		if s.Outcome == remotespec.OutcomeFail {
			failed = append(failed, string(s.ID))
		}
	}
	switch {
	case len(failed) > 0:
		log.Warn("remote probe failed", "remote", t.captured.Name, "kind", remotespec.KindSSHConfig, "steps", strings.Join(failed, ","))
	case len(report.Steps) > 0:
		t.connectedOnce.Do(func() { log.Info("remote connected", "remote", t.captured.Name, "kind", remotespec.KindSSHConfig) })
	}
}

// configStep reports the resolution: a failure names why the alias cannot be used, a warning lists
// directives that were set but are not honored (a weaker StrictHostKeyChecking among them, with TOFU
// still enforced).
func configStep(res resolved) remotespec.ProbeStep {
	var notes []string
	if res.cfg.WeakensHostKeyChecking() {
		notes = append(notes, fmt.Sprintf("StrictHostKeyChecking %s is not honored: host keys are always verified by trust-on-first-use", res.cfg.StrictHostKeyChecking))
	}
	rest := make([]string, 0, len(res.cfg.Unsupported))
	for _, u := range res.cfg.Unsupported {
		if !strings.HasPrefix(u, "stricthostkeychecking=") {
			rest = append(rest, u)
		}
	}
	sort.Strings(rest)
	if len(rest) > 0 {
		notes = append(notes, "ignored ssh_config directives: "+strings.Join(rest, ", "))
	}
	if len(notes) == 0 {
		return remotespec.PassStep(remotespec.StepSSHConfig)
	}
	return remotespec.WarnStep(remotespec.StepSSHConfig, strings.Join(notes, "; "))
}

func (t *sshconfigTransport) probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error) {
	var report remotespec.ProbeReport
	var res resolved
	var banner remotespec.ProbeStep
	obs := &bannerObserver{result: &banner}
	target, cfg, err := t.f.dialResolver(t.captured, t.knownHosts, obs, &res)(ctx)
	if err != nil {
		report.Steps = append(report.Steps, remotespec.FailStep(remotespec.StepSSHConfig, configFailure(err)))
		return report, ctx.Err()
	}
	report.Steps = append(report.Steps, configStep(res))
	if res.cfg.Proxied() {
		report.ArgvPreview = nil // never preview a ProxyCommand; the alias is the whole story
	}
	hostLabel := sshremote.FinalHopTrustPrompt(res.cfg.HostPort(), res.cfg.Via())

	client, dialErr := sshtransport.DialFresh(ctx, target, cfg)
	if obs.stderrTail != nil {
		report.StderrTail = string(obs.stderrTail())
	}
	if dialErr != nil {
		skipped := []string(nil)
		if auth, aerr := t.f.authMethods(res.rc.IdentityFile); aerr == nil {
			skipped = auth.skipped
		}
		steps := handshakeSteps(&report, banner, dialErr, res.rc.Name, hostLabel, skipped)
		report.Steps = append(report.Steps, dropEmpty(steps)...)
		return report, ctx.Err()
	}
	defer func() { _ = client.Close() }()
	defer context.AfterFunc(ctx, func() { _ = client.Close() })()
	if banner.ID != "" {
		report.Steps = append(report.Steps, banner)
	}
	report.Steps = append(report.Steps, remotespec.PassStep(remotespec.StepHostKey), remotespec.PassStep(remotespec.StepSSHAuth))
	report.Steps = append(report.Steps, exitSteps(client)...)
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	shared, err := cmdtransport.RunSharedSteps(ctx, t.runner, cmdtransport.SharedProbeOptions{BasePath: basePath})
	for _, s := range shared.Steps {
		if s.ID == remotespec.StepApprovals {
			s = mergeApprovalsStep(s, streamlocalStep(client))
		}
		report.Steps = append(report.Steps, s)
	}
	return report, err
}

func dropEmpty(steps []remotespec.ProbeStep) []remotespec.ProbeStep {
	out := steps[:0:0]
	for _, s := range steps {
		if s.ID != "" {
			out = append(out, s)
		}
	}
	return out
}

// configFailure turns a resolution error into the cause shown on the ssh_config step.
func configFailure(err error) string {
	switch {
	case errors.Is(err, sshconfig.ErrSSHNotFound):
		return "ssh was not found on PATH; install OpenSSH to use ssh_config aliases"
	case errors.Is(err, exec.ErrNotFound):
		return "ssh was not found on PATH; install OpenSSH to use ssh_config aliases"
	}
	return err.Error()
}
