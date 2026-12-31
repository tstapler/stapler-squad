package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBacklogCircuitBreakerConfig_DefaultsWhenUnset(t *testing.T) {
	t.Parallel()
	var c BacklogCircuitBreakerConfig
	assert.Equal(t, 3, c.TriageParseErrorCapOrDefault())
	assert.Equal(t, 30*time.Minute, c.TriagePoolSaturatedHold())
	assert.Equal(t, 3, c.TriagePoolSaturatedCapOrDefault())
	assert.Equal(t, 2*time.Hour, c.TriagePoolSaturatedWindow())
	assert.Equal(t, 15*time.Second, c.DequeuePreWriteHold())
	var nilCfg *Config
	assert.Equal(t, c, nilCfg.BacklogCircuitBreakerSettings())
}

func TestBacklogCircuitBreakerConfig_OverridesApply(t *testing.T) {
	t.Parallel()
	c := BacklogCircuitBreakerConfig{
		TriageParseErrorCap:              5,
		TriagePoolSaturatedHoldMinutes:   10,
		TriagePoolSaturatedCap:           4,
		TriagePoolSaturatedWindowMinutes: 60,
		DequeuePreWriteHoldSeconds:       2,
	}
	assert.Equal(t, 5, c.TriageParseErrorCapOrDefault())
	assert.Equal(t, 10*time.Minute, c.TriagePoolSaturatedHold())
	assert.Equal(t, 4, c.TriagePoolSaturatedCapOrDefault())
	assert.Equal(t, time.Hour, c.TriagePoolSaturatedWindow())
	assert.Equal(t, 2*time.Second, c.DequeuePreWriteHold())
	neg := BacklogCircuitBreakerConfig{TriageParseErrorCap: -1}
	assert.Equal(t, 3, neg.TriageParseErrorCapOrDefault(), "non-positive falls back to default")
}
