//go:build !ssqstock

package git

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/stretchr/testify/require"
)

func TestNewServeDialer_should_NotBlockOrLeak_When_DialedTwice(t *testing.T) {
	t.Parallel()
	repo, err := OpenRepo(mpRepo(t))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dial, serving := newServeDialer(ctx, repoLoader{repo.Storer})
	ep, err := transport.NewEndpoint("ssqmove://source/repo")
	require.NoError(t, err)
	for range 2 {
		c, err := dial("git-upload-pack", ep, nil)
		require.NoError(t, err)
		_ = c.(net.Conn).Close() // the server's first write fails, so Serve returns
	}
	done := make(chan struct{})
	go func() { serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a Serve goroutine from a second dial never finished")
	}
}
