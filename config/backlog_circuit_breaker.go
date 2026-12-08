package config

import "time"

// BacklogCircuitBreakerConfig holds the thresholds of the backlog triage/dequeue circuit
// breaker. Unset (zero) fields use the defaults; resolve through the *OrDefault methods.
type BacklogCircuitBreakerConfig struct {
	// TriageParseErrorCap is the consecutive triage parse_error count that trips the
	// breaker (default 1: a parse error is not transient, so retrying rarely helps).
	TriageParseErrorCap int `json:"triage_parse_error_cap,omitempty"`
	// TriagePoolSaturatedHoldMinutes is the in-memory hold after a pool_saturated triage
	// failure before the item is auto-retriggered (default 30).
	TriagePoolSaturatedHoldMinutes int `json:"triage_pool_saturated_hold_minutes,omitempty"`
	// TriagePoolSaturatedCap is how many pool_saturated failures within the window trip
	// the breaker (default 3).
	TriagePoolSaturatedCap int `json:"triage_pool_saturated_cap,omitempty"`
	// TriagePoolSaturatedWindowMinutes is the window for TriagePoolSaturatedCap (default 120).
	TriagePoolSaturatedWindowMinutes int `json:"triage_pool_saturated_window_minutes,omitempty"`
	// DequeuePreWriteHoldSeconds is the in-memory hold applied before the durable
	// spawn_failed write completes (default 15).
	DequeuePreWriteHoldSeconds int `json:"dequeue_pre_write_hold_seconds,omitempty"`
}

func positiveOr(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// TriageParseErrorCapOrDefault returns the parse_error trip threshold (default 1).
func (c BacklogCircuitBreakerConfig) TriageParseErrorCapOrDefault() int {
	return positiveOr(c.TriageParseErrorCap, 1)
}

// TriagePoolSaturatedHold returns the pool_saturated retrigger hold (default 30m).
func (c BacklogCircuitBreakerConfig) TriagePoolSaturatedHold() time.Duration {
	return time.Duration(positiveOr(c.TriagePoolSaturatedHoldMinutes, 30)) * time.Minute
}

// TriagePoolSaturatedCapOrDefault returns the chronic pool_saturated threshold (default 3).
func (c BacklogCircuitBreakerConfig) TriagePoolSaturatedCapOrDefault() int {
	return positiveOr(c.TriagePoolSaturatedCap, 3)
}

// TriagePoolSaturatedWindow returns the chronic pool_saturated window (default 2h).
func (c BacklogCircuitBreakerConfig) TriagePoolSaturatedWindow() time.Duration {
	return time.Duration(positiveOr(c.TriagePoolSaturatedWindowMinutes, 120)) * time.Minute
}

// DequeuePreWriteHold returns the pre-write dequeue hold (default 15s).
func (c BacklogCircuitBreakerConfig) DequeuePreWriteHold() time.Duration {
	return time.Duration(positiveOr(c.DequeuePreWriteHoldSeconds, 15)) * time.Second
}

// BacklogCircuitBreakerSettings returns the breaker config; safe on a nil Config.
func (c *Config) BacklogCircuitBreakerSettings() BacklogCircuitBreakerConfig {
	if c == nil {
		return BacklogCircuitBreakerConfig{}
	}
	return c.BacklogCircuitBreaker
}
