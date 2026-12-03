package capacity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func TestCapacityMonitor_should_NotPanic_When_TokenStoreNeverWired(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "s", UUID: "u", Program: "claude", Status: domain.Active})
	inst.SetClaudeConversationUUID("u")
	monitor := NewCapacityMonitor(CapacityMonitorParams{
		Config: config.CapacityConfig{PollIntervalSeconds: 60},
		Poller: &svctest.MockInstancePoller{Instances: []*instance.Instance{inst}},
	})
	monitor.RegisterClient("anthropic", &mockLimitsClient{contextWindow: 10000})

	assert.NotPanics(t, func() { monitor.poll(context.Background()) })
}
