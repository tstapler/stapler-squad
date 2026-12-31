package remoteregistry

import (
	"context"
	"errors"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// BuiltinDeps is what the built-in factories need from the host.
type BuiltinDeps struct {
	// Stores returns the identity and host-key stores, read at Build time because the host
	// installs them after the registry exists. Required; the stdio kind uses only the host-key store.
	Stores func() (*sshremote.KeyStore, *sshremote.KnownHostsStore)
	// Lookup, when set, lets a long-lived transport notice its remote was deleted and stop
	// dialing (sshtransport.ErrDialTargetGone). Without it the config captured at Build is used.
	Lookup func(name string) (config.RemoteConfig, bool)
}

// RegisterBuiltinFactories registers every built-in kind on reg: direct ssh, stdio (an
// operator-named wrapper whose stdin and stdout carry the SSH connection) and sshconfig (an ssh_config alias). The server, the session
// service, the RemoteService private registry and the `remote trust` CLI all call it, so a kind
// registered here is available to each of them. The stdio kind is still gated at lookup by its
// remotespec feature flag.
func RegisterBuiltinFactories(reg *Registry, deps BuiltinDeps) error {
	if err := reg.Register(remotespec.KindSSH, &sshFactory{deps: deps, pool: reg.SSHPool()}); err != nil {
		return err
	}
	if err := reg.Register(remotespec.KindStdio, newStdioFactory(deps, reg.SSHPool())); err != nil {
		return err
	}
	return reg.Register(remotespec.KindSSHConfig, newSSHConfigFactory(deps, reg.SSHPool()))
}

type sshFactory struct {
	deps BuiltinDeps
	pool *sshtransport.SSHClientPool
}

func (f *sshFactory) Validate(rc *config.RemoteConfig) error {
	if rc.Host == "" || rc.User == "" || rc.BasePath == "" {
		return errors.New("host, user, and base_path are required")
	}
	return nil
}

// Build wires one runner for the remote. The runner resolves its target, identity and host-key
// pin at every dial, so a rotated identity or re-pinned key is followed without a new transport
// and its pool fingerprint matches what every other dial for the remote computes.
func (f *sshFactory) Build(rc *config.RemoteConfig) (Transport, error) {
	var keyStore *sshremote.KeyStore
	var knownHosts *sshremote.KnownHostsStore
	if f.deps.Stores != nil {
		keyStore, knownHosts = f.deps.Stores()
	}
	if keyStore == nil || knownHosts == nil {
		return nil, errors.New("remote session support is not configured on this server")
	}
	resolve := f.dialResolver(*rc, keyStore, knownHosts)
	return newResolvedSSHTransport(rc.Name, f.pool, resolve), nil
}

type dialResolveFunc = func(context.Context) (sshtransport.SSHTarget, ssh.ClientConfig, error)

// newResolvedSSHTransport builds the runner and PTY factory for one remote around resolve, shared
// by every kind that rides the SSH client pool.
func newResolvedSSHTransport(name string, pool *sshtransport.SSHClientPool, resolve dialResolveFunc) *sshTransport {
	// A boot-time resolve that succeeds seeds the runner's last good target, so it keeps dialing
	// through a keystore that is briefly unavailable. If it fails the resolver supplies
	// everything at the first dial that can resolve.
	runnerOpts := []sshtransport.SSHRunnerOption{sshtransport.WithSSHClientPool(pool)}
	ctx, cancel := context.WithTimeout(context.Background(), sshtransport.DialTimeout)
	defer cancel()
	target, clientConfig, err := resolve(ctx)
	if err != nil {
		log.Warn("remote transport: boot-time resolve failed; dialing starts once it succeeds", "remote", name, "err", err)
		target, clientConfig = sshtransport.SSHTarget{Name: name}, ssh.ClientConfig{}
		runnerOpts = append(runnerOpts, sshtransport.WithDialResolver(resolve))
	} else {
		runnerOpts = append(runnerOpts, sshtransport.WithSeededDialResolver(resolve, target, clientConfig))
	}
	runner := sshtransport.NewSSHRunner(target, clientConfig, runnerOpts...)
	return &sshTransport{name: name, pool: pool, runner: runner, pty: sshtransport.NewSSHPtyFactory(runner)}
}

// dialResolver reads the remote's target, identity and host-key pin afresh on every dial.
func (f *sshFactory) dialResolver(captured config.RemoteConfig, keyStore *sshremote.KeyStore, knownHosts *sshremote.KnownHostsStore) dialResolveFunc {
	name := captured.Name
	return func(ctx context.Context) (sshtransport.SSHTarget, ssh.ClientConfig, error) {
		current := captured
		if f.deps.Lookup != nil {
			c, ok := f.deps.Lookup(name)
			if !ok {
				return sshtransport.SSHTarget{}, ssh.ClientConfig{}, sshtransport.ErrDialTargetGone
			}
			current = c
		}
		addr := RemoteAddr(current.Host)
		id, err := ResolveDialIdentity(ctx, keyStore, knownHosts, current.IdentityRef, addr)
		if err != nil {
			return sshtransport.SSHTarget{}, ssh.ClientConfig{}, err
		}
		return sshtransport.SSHTarget{Name: name, Addr: addr, Fingerprint: id.Fingerprint},
			ssh.ClientConfig{User: current.User, Auth: id.Auth, HostKeyCallback: knownHosts.HostKeyCallback()}, nil
	}
}

// sshTransport is the direct-ssh Transport. It owns the shared runner; Approval and Liveness
// return per-consumer SSHAdapter views over the same pool entry (each has its own
// single-reader reconnect subscription), which Close releases if a consumer has not.
type sshTransport struct {
	name   string
	pool   *sshtransport.SSHClientPool
	runner *sshtransport.SSHRunner
	pty    *sshtransport.SSHPtyFactory

	mu    sync.Mutex
	views []*sshtransport.SSHAdapter
}

func (t *sshTransport) Runner() tmux.CommandRunner { return t.runner }
func (t *sshTransport) Pty() tmux.RemotePtyFactory { return t.pty }

func (t *sshTransport) Approval() sshremote.UnixDialer {
	return t.newView(nil)
}

func (t *sshTransport) Liveness() sshremote.LivenessTransport {
	return t.newView(t.runner)
}

func (t *sshTransport) newView(runner *sshtransport.SSHRunner) *sshtransport.SSHAdapter {
	v := sshtransport.NewSSHAdapter(t.pool, runner, t.name)
	t.mu.Lock()
	t.views = append(t.views, v)
	t.mu.Unlock()
	return v
}

func (t *sshTransport) Dial(ctx context.Context) error { return t.runner.Dial(ctx) }

// Drain is a no-op: a direct ssh transport keeps no idle shells or spare bridges.
func (t *sshTransport) Drain() {}

// Close ends every outstanding view's pool subscription. It deliberately leaves the pooled
// connection alone: a replacement transport for the same remote shares it.
func (t *sshTransport) Close() error {
	t.mu.Lock()
	views := t.views
	t.views = nil
	t.mu.Unlock()
	var firstErr error
	for _, v := range views {
		if err := v.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
