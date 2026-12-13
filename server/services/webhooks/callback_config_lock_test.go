package webhooks

import (
	"context"
	"net"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// The SSRF check resolves DNS; it must not run while the global config update lock is held.
func TestUpdateCallbackConfig_should_NotHoldConfigLock_When_ValidatingURLs(t *testing.T) {
	svctest.WithIsolatedStateDir(t)

	saved := lookupIPAddr
	t.Cleanup(func() { lookupIPAddr = saved })
	lockFreeDuringLookup := false
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		done := make(chan error, 1)
		go func() { done <- config.UpdateConfig(func(*config.Config) error { return nil }) }()
		select {
		case err := <-done:
			lockFreeDuringLookup = err == nil
		case <-time.After(30 * time.Second): // only reached when the lock is held; a loaded host can stall a free write for seconds
		}
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}

	url := "https://hooks.example.test/cb"
	_, err := NewCallbackConfigService().UpdateCallbackConfig(context.Background(),
		connect.NewRequest(&sessionv1.UpdateCallbackConfigRequest{OnSessionCompleteUrl: &url}))
	require.NoError(t, err)
	require.True(t, lockFreeDuringLookup, "another config writer was blocked while the callback URL was being validated")
	require.Equal(t, url, config.LoadConfig().Callbacks.OnSessionCompleteURL)
}
