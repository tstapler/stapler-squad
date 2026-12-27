package capacity

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/server/services/credkit"
)

func TestCapacityMonitor_should_TrackPollError_UntilPollSucceeds(t *testing.T) {
	t.Parallel()
	clock := time.Now()
	client := &countingLimitsClient{mockLimitsClient: mockLimitsClient{err: fmt.Errorf("token expired")}}
	m := newNotConfiguredMonitor(client, &clock)

	m.poll(context.Background())
	m.poll(context.Background())
	m.mu.RLock()
	assert.Equal(t, "token expired", m.lastPollErr["google"])
	m.mu.RUnlock()

	client.err = nil
	client.limits = credkit.ProviderLimits{Provider: "google", Available: true}
	m.poll(context.Background())
	m.mu.RLock()
	_, tracked := m.lastPollErr["google"]
	m.mu.RUnlock()
	assert.False(t, tracked, "a successful poll re-arms the Warn")
}
