package sessioncreate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gliderssh "github.com/gliderlabs/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
	"github.com/tstapler/stapler-squad/session/tmux"
)

type unusedPermissionHandler struct{}

func (unusedPermissionHandler) HandlePermissionRequest(http.ResponseWriter, *http.Request) {}

// relayGoroutines counts live goroutines of remote approval relays. It matches
// "created by": one not yet scheduled shows Start.func1.gowrapN, not the method name.
func relayGoroutines() int {
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	return strings.Count(string(buf[:n]), "(*RemoteApprovalRelay).Start.func1 in goroutine")
}

// loopbackRemote is an execution target whose SSH server runs in this process
// and answers every command with handler. It never leaves loopback.
func loopbackRemote(t *testing.T, handler gliderssh.Handler) (proccontract.RemoteExecutionTarget, *sshtransport.SSHClientPool) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromSigner(priv)
	require.NoError(t, err)
	srv := &gliderssh.Server{Handler: handler, PublicKeyHandler: func(gliderssh.Context, gliderssh.PublicKey) bool { return true }}
	srv.AddHostKey(signer)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	pool := sshtransport.NewSSHClientPool()
	runner := sshtransport.NewSSHRunner(sshtransport.SSHTarget{Name: t.Name(), Addr: ln.Addr().String()},
		ssh.ClientConfig{User: "u", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())},
		sshtransport.WithSSHClientPool(pool))
	require.NoError(t, runner.Dial(context.Background()))
	return proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: t.Name()}, runner, sshtransport.NewSSHPtyFactory(runner)), pool
}

func TestSetupRemoteApprovalHooks_ShouldStopTheRelay_When_HookInjectionFails(t *testing.T) {
	// Not t.Parallel(): counts relay goroutines of the whole process.
	var duringInjection atomic.Int32
	target, pool := loopbackRemote(t, func(s gliderssh.Session) {
		duringInjection.Store(int32(relayGoroutines())) //nolint:gosec // a goroutine count
		_ = s.Exit(1)
	})
	f := newFixture(t)
	f.useLoopbackTransport(t, target, pool)
	f.deps.PermissionHandler = func() sshremote.PermissionRequestHandler { return unusedPermissionHandler{} }
	inst, err := instance.NewInstance(instance.InstanceOptions{Title: "relay-stop", Path: t.TempDir(), ExecutionTarget: target})
	require.NoError(t, err)

	err = f.handler().setupRemoteApprovalHooks(inst, "/srv/work", inst.Title)

	require.ErrorContains(t, err, "inject remote hook config")
	require.Equal(t, int32(2), duringInjection.Load(), // watchReconnects and run
		"the relay must have been running while the hook was injected")
	// Stop returns at wg.Done, just before the goroutines leave the stack dump.
	assert.Eventually(t, func() bool { return relayGoroutines() == 0 }, 5*time.Second, time.Millisecond,
		"the relay must be stopped when injection fails")
}

// loopbackFactory serves the loopback target's runner and PTY factory as the ssh kind's
// Transport, with approval dials over the pool the target's runner dialed through.
type loopbackFactory struct {
	target proccontract.RemoteExecutionTarget
	pool   *sshtransport.SSHClientPool
}

func (loopbackFactory) Validate(*config.RemoteConfig) error { return nil }

func (l loopbackFactory) Build(rc *config.RemoteConfig) (remoteregistry.Transport, error) {
	return loopbackTransport{loopbackFactory: l, name: rc.Name}, nil
}

type loopbackTransport struct {
	loopbackFactory
	name string
}

func (l loopbackTransport) Runner() tmux.CommandRunner { return l.target.Runner() }
func (l loopbackTransport) Pty() tmux.RemotePtyFactory { return l.target.PtyFactory() }
func (loopbackTransport) Dial(context.Context) error   { return nil }
func (loopbackTransport) Drain()                       {}
func (loopbackTransport) Close() error                 { return nil }
func (l loopbackTransport) Approval() sshremote.UnixDialer {
	return sshtransport.NewSSHAdapter(l.pool, nil, l.name)
}
func (loopbackTransport) Liveness() sshremote.LivenessTransport {
	panic("loopbackTransport: liveness is not used by these tests")
}

// useLoopbackTransport makes the registry hand out target's transport for its remote name.
func (f *fixture) useLoopbackTransport(t *testing.T, target proccontract.RemoteExecutionTarget, pool *sshtransport.SSHClientPool) {
	reg := remoteregistry.NewRegistry(remoteregistry.WithSSHPool(pool))
	require.NoError(t, reg.Register(remotespec.KindSSH, loopbackFactory{target: target, pool: pool}))
	_, err := reg.TransportFor(&config.RemoteConfig{Name: target.Target().Name})
	require.NoError(t, err)
	f.deps.Remotes = func() *remoteregistry.Registry { return reg }
}
