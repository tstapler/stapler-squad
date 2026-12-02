package sshtransport

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A long-lived runner (the health prober) and a runner built later (session creation) must
// land on one pool entry after the pin or identity changes; otherwise each dial retires the
// other's connection and the prober redials on every tick.
func TestSSHRunner_WithDialResolver_should_SharePoolEntryWithFreshRunner_When_FingerprintChanges(t *testing.T) {
	srv := startTestSSHServer(t)
	cfg := newTestClientConfig(t, srv.HostKey)
	pool := NewSSHClientPool()
	var fingerprint atomic.Value
	fingerprint.Store("pin-1")
	base := SSHTarget{Name: "shared-remote", Addr: srv.Addr}

	resolve := func(context.Context) (SSHTarget, ssh.ClientConfig) {
		tgt := base
		tgt.Fingerprint = fingerprint.Load().(string)
		return tgt, cfg
	}
	first, _ := resolve(context.Background())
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
