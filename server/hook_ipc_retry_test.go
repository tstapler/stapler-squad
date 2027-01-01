package server

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/testutil/socket"
)

// Not parallel: it sets the hook socket and the flag through the environment.
func TestHookIPCState_should_NotifyAndRetry_When_TheSocketCannotBeOpened(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	cfg := config.LoadConfig()
	cfg.FeatureFlags = map[string]bool{config.FlagSessionHookPinning: true}
	require.NoError(t, config.SaveConfig(cfg))
	t.Setenv(hookipc.SocketEnvironment, filepath.Join(socket.ShortTempSocketDir(t), "s"))
	endpoint, err := hookipc.ResolveEndpoint("")
	require.NoError(t, err)
	blocker, err := hookipc.NewServer(endpoint, approvals.NewHookClassifier(nil, nil).Classify)
	require.NoError(t, err)
	require.NoError(t, blocker.Start())

	var notified []*events.Event
	s := &hookIPCState{
		classifier: approvals.NewHookClassifier(nil, nil), retryFirst: time.Millisecond,
		notify: func(e *events.Event) { notified = append(notified, e) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait(); s.Close() })

	s.startWithRetry(ctx, wg.Go)
	require.Len(t, notified, 1)
	require.NoError(t, blocker.Close(context.Background()))

	assert.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.server != nil
	}, 10*time.Second, time.Millisecond)
}
