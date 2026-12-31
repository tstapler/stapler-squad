package unfinishedwork

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/unfinished"
)

type optsBackend struct{ opts headless.CallOptions }

func (*optsBackend) Name() string                { return "agy" }
func (*optsBackend) Capabilities() headless.Caps { return headless.Caps{SystemPrompt: true} }
func (*optsBackend) Available() bool             { return true }
func (b *optsBackend) CallBlocking(_ context.Context, _ headless.FeatureKey, _, _ string, opts headless.CallOptions, _ headless.CostSink) (string, error) {
	b.opts = opts
	return "summary", nil
}

type oneWorktreeReader struct {
	repoReader
	path string
}

func (r oneWorktreeReader) ListWorktrees(string) ([]unfinished.WorktreeInfo, error) {
	return []unfinished.WorktreeInfo{{Path: r.path, Branch: "feature"}}, nil
}
func (oneWorktreeReader) HasUncommitted(string) (bool, error) { return true, nil }

// Installs the process-wide selector, so it must not be parallel.
func TestGetWorktreeAISummary_should_UseAFreshSession_When_Calling(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		cmd := safeexec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "f"), []byte("a"), 0o600))
	git("add", "f")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
		"-c", "core.hooksPath="+t.TempDir(), "commit", "-qm", "init")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "f"), []byte("b"), 0o600))

	backend := &optsBackend{}
	sel := headless.NewSelector(func() headless.BackendSettings {
		return headless.BackendSettings{PerFeature: map[string]string{string(headless.FeatureKeyUnfinishedWorkSummary): "agy"}}
	})
	sel.Register(backend)
	headless.SetDefaultSelector(sel)
	t.Cleanup(func() { headless.SetDefaultSelector(nil) })

	store, err := unfinished.NewStateStore(filepath.Join(t.TempDir(), "state.json"))
	require.NoError(t, err)
	bus := events.NewEventBus(32)
	scanner := unfinished.NewScannerWithReader(bus, nil, oneWorktreeReader{path: repo})
	ctx, cancel := context.WithCancel(t.Context())
	published, _ := bus.Subscribe(ctx)
	scanner.Start(ctx)
	t.Cleanup(func() { cancel(); scanner.Wait(); bus.Close() })
	scanner.AddRepo(repo)
	deadline := time.After(10 * time.Second)
	for scanned := false; !scanned; {
		select {
		case ev := <-published:
			scanned = ev.Type == unfinished.EventUnfinishedScanCompleted
		case <-deadline:
			t.Fatal("no scan completed")
		}
	}

	_, err = NewUnfinishedWorkService(scanner, store, bus, nil, nil).GetWorktreeAISummary(t.Context(),
		connect.NewRequest(&sessionv1.GetWorktreeAISummaryRequest{RepoPath: repo, Branch: "feature"}))

	require.NoError(t, err)
	assert.True(t, backend.opts.FreshSession)
}
