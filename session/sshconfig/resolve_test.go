package sshconfig

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

type fakeRunner struct {
	mu      sync.Mutex
	calls   [][]string
	out     string
	err     error
	started chan struct{} // receives one value when a blocking run begins
	block   chan struct{}
}

func (f *fakeRunner) run(ctx context.Context, argv, _ []string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), argv...))
	f.mu.Unlock()
	if f.block != nil {
		f.started <- struct{}{}
		select {
		case <-f.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []byte(f.out), f.err
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeClock struct{ ch chan time.Time }

func (c fakeClock) After(time.Duration) <-chan time.Time { return c.ch }

func newTestResolver(t *testing.T, cfg string, f *fakeRunner) *Resolver {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	r := New(path)
	r.home = dir
	r.scan.home = dir
	r.Run = f.run
	r.Env = func() []string { return nil }
	r.Clock = fakeClock{ch: make(chan time.Time)}
	return r
}

func mustAlias(t *testing.T, s string) remotespec.SSHConfigAlias {
	t.Helper()
	a, err := remotespec.NewSSHConfigAlias(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const canonical = "hostname dev.example.com\nport 2222\nuser u\nidentityfile ~/.ssh/id_ed25519\nproxyjump jump.example.com\n"

func TestResolve_ParsesCanonicalOutput(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical}
	r := newTestResolver(t, "Host dev-box\n", f)
	got, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "dev.example.com" || got.Port != 2222 || got.User != "u" ||
		got.ProxyJump != "jump.example.com" || len(got.IdentityFiles) != 1 || got.IdentityFiles[0] != "~/.ssh/id_ed25519" {
		t.Fatalf("unexpected parse: %+v", got)
	}
	if want := []string{"ssh", "-F", r.ConfigPath, "-G", "--", "dev-box"}; strings.Join(f.calls[0], " ") != strings.Join(want, " ") {
		t.Fatalf("argv = %v, want %v", f.calls[0], want)
	}
}

func TestResolve_ReportsUnsupported(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical + "certificatefile ~/.ssh/id-cert.pub\nstricthostkeychecking no\n"}
	r := newTestResolver(t, "Host dev-box\n", f)
	got, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"certificatefile", "stricthostkeychecking=no"}
	if strings.Join(got.Unsupported, ",") != strings.Join(want, ",") {
		t.Fatalf("Unsupported = %v, want %v", got.Unsupported, want)
	}
	if !got.WeakensHostKeyChecking() {
		t.Fatal("expected WeakensHostKeyChecking")
	}
}

func TestResolve_Timeout(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{started: make(chan struct{}, 1), block: make(chan struct{})}
	r := newTestResolver(t, "Host dev-box\n", f)
	clock := fakeClock{ch: make(chan time.Time, 1)}
	r.Clock = clock
	errc := make(chan error, 1)
	go func() {
		_, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
		errc <- err
	}()
	<-f.started
	clock.ch <- time.Time{} // advance the fake clock past the 5s bound
	if err := <-errc; !errors.Is(err, ErrTimeout) || err.Error() != "ssh -G timed out" {
		t.Fatalf("err = %v, want ssh -G timed out", err)
	}
}

func TestResolve_BlocksMatchExec(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string]string{
		"direct":  "Host dev-box\nMatch host x exec \"cmd\"\n",
		"negated": "Host dev-box\nMatch host x !exec \"cmd\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{out: canonical}
			r := newTestResolver(t, cfg, f)
			_, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
			var be *BlockedError
			if !errors.As(err, &be) || !strings.Contains(err.Error(), "Match exec") {
				t.Fatalf("err = %v, want blocking error naming Match exec", err)
			}
			if f.count() != 0 {
				t.Fatalf("ssh -G spawned %d times, want 0", f.count())
			}
		})
	}
}

func TestResolve_BlocksMatchExecInInclude(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical}
	r := newTestResolver(t, "Host dev-box\n", f)
	inc := filepath.Join(r.home, "extra.conf")
	if err := os.WriteFile(inc, []byte("Match exec \"true\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.ConfigPath, []byte("Host dev-box\nInclude "+inc+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
	var be *BlockedError
	if !errors.As(err, &be) || f.count() != 0 {
		t.Fatalf("err = %v, spawns = %d; want Match exec block and 0 spawns", err, f.count())
	}
}

func TestResolve_AllowsMatchWithoutExec(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical}
	r := newTestResolver(t, "Host dev-box\nMatch host x\n    User u\n", f)
	if _, err := r.Resolve(context.Background(), mustAlias(t, "dev-box")); err != nil {
		t.Fatalf("plain Match must resolve: %v", err)
	}
}

func TestResolve_BlocksCanonicalizeHostname(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"yes", "always"} {
		f := &fakeRunner{out: canonical + "canonicalizehostname " + v + "\n"}
		r := newTestResolver(t, "Host dev-box\n", f)
		_, err := r.Resolve(context.Background(), mustAlias(t, "dev-box"))
		var be *BlockedError
		if !errors.As(err, &be) || !strings.Contains(err.Error(), "CanonicalizeHostname") {
			t.Fatalf("%s: err = %v, want CanonicalizeHostname block", v, err)
		}
	}
	f := &fakeRunner{out: canonical + "canonicalizehostname false\n"}
	r := newTestResolver(t, "Host dev-box\n", f)
	if _, err := r.Resolve(context.Background(), mustAlias(t, "dev-box")); err != nil {
		t.Fatalf("canonicalizehostname false must resolve: %v", err)
	}
}

func TestResolve_RejectsMissingHostEntry(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical}
	r := newTestResolver(t, "Host dev-box\nHost *\n    User x\n", f)
	_, err := r.Resolve(context.Background(), mustAlias(t, "other-box"))
	if !errors.Is(err, ErrAliasNotInConfig) {
		t.Fatalf("err = %v, want ErrAliasNotInConfig", err)
	}
	if f.count() != 0 {
		t.Fatalf("spawned %d times, want 0", f.count())
	}
}

func TestResolve_RejectsOptionLikeAlias(t *testing.T) {
	t.Parallel()
	if _, err := remotespec.NewSSHConfigAlias("-oProxyCommand=x"); err == nil {
		t.Fatal("option-like alias must be rejected by the newtype")
	}
}

func TestResolve_CachesUntilConfigChanges(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{out: canonical}
	r := newTestResolver(t, "Host dev-box\n", f)
	a := mustAlias(t, "dev-box")
	for i := 0; i < 3; i++ {
		if _, err := r.Resolve(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	if f.count() != 1 {
		t.Fatalf("spawns = %d, want 1 (cached)", f.count())
	}
	if err := os.WriteFile(r.ConfigPath, []byte("Host dev-box\n# changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Resolve(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 {
		t.Fatalf("spawns = %d, want 2 after config change", f.count())
	}
}

func TestAliases_ListsConcreteHostsOnly(t *testing.T) {
	t.Parallel()
	r := newTestResolver(t, "Host dev-box ci-box\nHost *.work\nHost !bad *\nHost dev-box\n", &fakeRunner{})
	got, err := r.Aliases()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "ci-box,dev-box" {
		t.Fatalf("aliases = %v", got)
	}
}

func TestResolve_WorkConfigSshWildcard(t *testing.T) {
	t.Parallel()
	// UNOBSERVED: fixture follows the wrapper's help text; it was never checked against a real generated block.
	cfg, err := os.ReadFile("testdata/config_ssh_wildcard.txt")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{out: "hostname ws1.work\nport 22\nuser u\nproxycommand wrapper ssh --stdio ws1.work\nstricthostkeychecking accept-new\n"}
	r := newTestResolver(t, string(cfg), f)
	got, err := r.Resolve(context.Background(), mustAlias(t, "ws1.work"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Proxied() || got.Via() != "ProxyCommand" || got.Host != "ws1.work" {
		t.Fatalf("unexpected resolution: %+v", got)
	}
	argv := cmdtransport.SSHWArgv(r.ConfigArgs(), got.Host, got.Port, "ws1.work")
	want := []string{"ssh", "-F", r.ConfigPath, "-W", "ws1.work:22", "--", "ws1.work"}
	if strings.Join(argv, " ") != strings.Join(want, " ") {
		t.Fatalf("dial argv = %v, want %v", argv, want)
	}
}
