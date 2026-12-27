package capacity

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/credkit"
)

type countingLimitsClient struct {
	mockLimitsClient
	calls atomic.Int32
}

func (c *countingLimitsClient) QueryLimits(ctx context.Context) (credkit.ProviderLimits, error) {
	c.calls.Add(1)
	return c.mockLimitsClient.QueryLimits(ctx)
}

func newNotConfiguredMonitor(client credkit.ProviderLimitsClient, clock *time.Time) *CapacityMonitor {
	m := NewCapacityMonitor(CapacityMonitorParams{})
	m.now = func() time.Time { return *clock }
	m.RegisterClient("google", client)
	return m
}

func noCredErr() error {
	return fmt.Errorf("%w for provider %q (tried: env)", credkit.ErrNoCredential, "google")
}

func TestCapacityMonitor_should_SkipPolling_When_ProviderHasNoCredential(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: noCredErr()}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	m.poll(context.Background())
	m.poll(context.Background())

	assert.EqualValues(t, 1, client.calls.Load(), "no-credential provider polled again before recheck interval")
	assert.True(t, m.IsNotConfigured("google"))
}

func TestCapacityMonitor_should_Recheck_When_IntervalElapsesOrResetCalled(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: noCredErr()}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	clock = clock.Add(notConfiguredRecheckInterval + time.Second)
	m.poll(context.Background())
	assert.EqualValues(t, 2, client.calls.Load(), "interval elapsed")

	m.ResetNotConfigured()
	m.poll(context.Background())
	assert.EqualValues(t, 3, client.calls.Load(), "reset forces immediate recheck")
}

func TestCapacityMonitor_should_ClearNotConfigured_When_CredentialAppears(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: noCredErr()}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	client.err = nil
	client.limits = credkit.ProviderLimits{Provider: "google", Available: true}
	m.ResetNotConfigured()
	m.poll(context.Background())

	assert.False(t, m.IsNotConfigured("google"))
	got, _, _ := m.ProviderLimits("google")
	assert.True(t, got.Available)
}

func TestCapacityMonitor_should_KeepPolling_When_ErrorIsNotNoCredential(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: fmt.Errorf("503")}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	m.poll(context.Background())

	assert.EqualValues(t, 2, client.calls.Load())
	assert.False(t, m.IsNotConfigured("google"))
}

func TestCapacityMonitor_should_ClearNotConfigured_When_ResponseHeadersArrive(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: noCredErr()}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	require.True(t, m.IsNotConfigured("google"))
	m.UpdateFromResponseHeaders("google", http.Header{})

	assert.False(t, m.IsNotConfigured("google"))
}

// resettingClient triggers a config-save reset while its query is in flight.
type resettingClient struct {
	countingLimitsClient
	monitor *CapacityMonitor
}

func (c *resettingClient) QueryLimits(ctx context.Context) (credkit.ProviderLimits, error) {
	c.monitor.ResetNotConfigured()
	return c.countingLimitsClient.QueryLimits(ctx)
}

func TestCapacityMonitor_should_NotMarkNotConfigured_When_ResetRacesInFlightQuery(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &resettingClient{countingLimitsClient: countingLimitsClient{mockLimitsClient: mockLimitsClient{err: noCredErr()}}}
	m := newNotConfiguredMonitor(client, &clock)
	client.monitor = m

	m.poll(context.Background())

	assert.False(t, m.IsNotConfigured("google"), "stale no-credential answer must not silence the provider")
}
