package sshtransport

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A long-lived runner (the health prober) and a runner built later (session creation) must
// land on one pool entry after the pin or identity changes; otherwise each dial retires the
// other's connection and the prober redials on every tick.
func TestSSHRunner_WithDialResolver_should_SharePoolEntryWithFreshRunner_When_FingerprintChanges(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	var fingerprint atomic.Value
	fingerprint.Store("pin-1")
	base := SSHTarget{Name: "shared-remote", Addr: srv.Addr}

	resolve := func(context.Context) (SSHTarget, ssh.ClientConfig, error) {
		tgt := base
		tgt.Fingerprint = fingerprint.Load().(string)
		return tgt, cfg, nil
	}
	first, _, _ := resolve(context.Background())
	prober := NewSSHRunner(first, cfg, WithSSHClientPool(pool), WithDialResolver(resolve))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := prober.Dial(ctx); err != nil {
		t.Fatal(err)
	}

	fingerprint.Store("pin-2") // the host key was re-pinned
	fresh := base
	fresh.Fingerprint = "pin-2"
	creation := NewSSHRunner(fresh, cfg, WithSSHClientPool(pool))
	created, err := creation.client(ctx)
	if err != nil {
		t.Fatal(err)
	}

	probed, err := prober.client(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if probed != created {
		t.Fatal("the prober dialed its own connection instead of sharing the entry session creation made")
	}
}

// A resolver failure (a locked keychain) must not change the pool key: the runner keeps
// dialing with its last good target, so the healthy pooled connection is not retired.
func TestSSHRunner_WithDialResolver_should_NotRetirePooledEntry_When_ResolverFails(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	base := SSHTarget{Name: "flaky-keychain", Addr: srv.Addr, Fingerprint: "good"}
	var fail atomic.Bool
	resolve := func(context.Context) (SSHTarget, ssh.ClientConfig, error) {
		if fail.Load() {
			return SSHTarget{}, ssh.ClientConfig{}, errors.New("keychain locked")
		}
		return base, cfg, nil
	}
	runner := NewSSHRunner(base, cfg, WithSSHClientPool(pool), WithDialResolver(resolve))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before, err := runner.client(ctx)
	if err != nil {
		t.Fatal(err)
	}

	fail.Store(true)
	after, err := runner.client(ctx)
	if err != nil {
		t.Fatalf("a resolver failure with a last good target must not fail the dial: %v", err)
	}
	if after != before {
		t.Fatal("the pooled connection was replaced after a transient resolver failure")
	}
	if got, ok := pool.Peek(base.Name); !ok || got != before {
		t.Fatal("the pooled entry was retired")
	}
}

// A removed remote drops the last good target: later transient resolver errors must not
// bring it back, and the dial fails.
func TestSSHRunner_WithDialResolver_should_DropLastGood_When_TargetIsGone(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	base := SSHTarget{Name: "deleted-remote", Addr: srv.Addr}
	var step atomic.Int32
	resolve := func(context.Context) (SSHTarget, ssh.ClientConfig, error) {
		switch step.Load() {
		case 0:
			return base, cfg, nil
		case 1:
			return SSHTarget{}, ssh.ClientConfig{}, ErrDialTargetGone
		default:
			return SSHTarget{}, ssh.ClientConfig{}, errors.New("keychain locked")
		}
	}
	runner := NewSSHRunner(base, cfg, WithSSHClientPool(pool), WithDialResolver(resolve))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := runner.client(ctx); err != nil {
		t.Fatal(err)
	}
	step.Store(1)
	if _, err := runner.client(ctx); !errors.Is(err, ErrDialTargetGone) {
		t.Fatalf("a removed remote must fail the dial, got %v", err)
	}
	step.Store(2)
	if _, err := runner.client(ctx); err == nil {
		t.Fatal("a transient error after the remote was removed reused the dropped last good target")
	}
}

// A runner seeded with its boot-time resolve keeps dialing when the resolver fails at once.
func TestSSHRunner_WithSeededDialResolver_should_DialWithSeed_When_ResolverFailsImmediately(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	seed := SSHTarget{Name: "locked-at-boot", Addr: srv.Addr, Fingerprint: "seed"}
	runner := NewSSHRunner(seed, cfg, WithSSHClientPool(pool), WithSeededDialResolver(
		func(context.Context) (SSHTarget, ssh.ClientConfig, error) {
			return SSHTarget{}, ssh.ClientConfig{}, errors.New("keychain locked")
		}, seed, cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := runner.Dial(ctx); err != nil {
		t.Fatalf("a seeded runner must dial through a failing resolver: %v", err)
	}
}

// With no last good target, a resolver failure fails the dial without touching the pool;
// a removed remote stops the dials.
func TestSSHRunner_WithDialResolver_should_FailWithoutDialing_When_NothingResolved(t *testing.T) {
	t.Parallel()
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	base := SSHTarget{Name: "never-resolved", Addr: srv.Addr}
	runner := NewSSHRunner(base, cfg, WithSSHClientPool(pool), WithDialResolver(
		func(context.Context) (SSHTarget, ssh.ClientConfig, error) {
			return SSHTarget{}, ssh.ClientConfig{}, ErrDialTargetGone
		}))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := runner.client(ctx); !errors.Is(err, ErrDialTargetGone) {
		t.Fatalf("err = %v, want ErrDialTargetGone", err)
	}
	if _, ok := pool.Peek(base.Name); ok {
		t.Fatal("a failed resolve must not dial")
	}
}
