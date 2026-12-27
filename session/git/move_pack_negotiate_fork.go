//go:build !ssqstock

package git

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
	"github.com/go-git/go-git/v5/plumbing/transport/stream"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

// negotiationAvailable reports whether this build carries the fork's plumbing/transport/stream.
// Build with -tags ssqstock to compile against stock go-git (see docs/how-to/roll-back-go-git-fork.md).
const negotiationAvailable = true

// maxNegotiatedHaves bounds the peer-supplied have list sent into upload-pack.
const maxNegotiatedHaves = 256

// repoLoader serves the one repository the source already opened, so a linked worktree (whose
// .git is a file) works, which server.NewFilesystemLoader does not handle.
type repoLoader struct{ st storer.Storer }

func (l repoLoader) Load(*transport.Endpoint) (storer.Storer, error) { return l.st, nil }

// newServeDialer returns a stream.Dialer whose every dial starts one stream.Serve on the other end
// of an in-memory pipe, and the WaitGroup that tracks those Serve goroutines. A WaitGroup, not a
// one-slot result channel, so a second dial (a retrying client) can neither block nor leak one.
func newServeDialer(ctx context.Context, loader server.Loader) (stream.Dialer, *sync.WaitGroup) {
	var serving sync.WaitGroup
	dial := func(service string, ep *transport.Endpoint, _ transport.AuthMethod) (io.ReadWriteCloser, error) {
		c, s := net.Pipe()
		serving.Add(1)
		go func() {
			defer serving.Done()
			_ = stream.Serve(ctx, s, service, ep, server.NewServer(loader))
		}()
		return c, nil
	}
	return dial, &serving
}

// negotiatePack runs git's own upload-pack (client request: want the tip, have the target's
// tips, done) against the source repository over an in-memory stream and copies the pack it
// answers with to w. Nothing touches the network and no git executable runs.
func negotiatePack(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer) (int64, error) {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return 0, fmt.Errorf("git: open repo for negotiation: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	dial, serving := newServeDialer(ctx, repoLoader{repo.Storer})
	defer func() { cancel(); serving.Wait() }() // cancel makes Serve close its stream, so Wait cannot hang
	ep, err := transport.NewEndpoint("ssqmove://source/repo")
	if err != nil {
		return 0, err
	}
	sess, err := stream.NewClient(dial).NewUploadPackSession(ep, nil)
	if err != nil {
		return 0, fmt.Errorf("git: open upload-pack stream: %w", err)
	}
	defer func() { _ = sess.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = sess.Close() })
	defer stop()
	if _, err := sess.AdvertisedReferencesContext(ctx); err != nil {
		return 0, fmt.Errorf("git: advertisement: %w", err)
	}

	req := packp.NewUploadPackRequest()
	req.Wants = []plumbing.Hash{plumbing.NewHash(string(tip))}
	if len(haves) > maxNegotiatedHaves {
		haves = haves[:maxNegotiatedHaves]
	}
	for _, h := range haves {
		req.Haves = append(req.Haves, plumbing.NewHash(string(h)))
	}
	resp, err := sess.UploadPack(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("git: upload-pack: %w", err)
	}
	n, copyErr := io.Copy(w, resp)
	_ = resp.Close()
	cancel()
	_ = sess.Close() // breaks the pipe so a server blocked on a write cannot hold serving.Wait()
	// The pack is complete (or not) by what the client read; the server's exit status after that
	// is not evidence either way, and the caller checks the pack's trailer. Wait only so the
	// serving goroutine cannot outlive this call.
	serving.Wait()
	return n, copyErr
}
