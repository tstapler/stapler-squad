// Package retrypolicy is the value side of crash/stall retry: resolving the policy, the backoff
// delay, the retry decision and the continuation prompt. session/instance keeps the retry state
// and every write to it. It never imports session/instance or server.
package retrypolicy

import (
	"math/rand"
	"slices"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
)

// RetryPolicy is the resolved, already-defaulted retry policy — the output of
// resolveRetryPolicy. Distinct from config.RetryPolicyConfig (the raw,
// nilable-field config-package shape): this is the one conversion point from
// config's nil-means-unset representation to the domain layer, so
// evaluateSessionRetry depends only on this plain type.
type RetryPolicy struct {
	Enabled      bool
	MaxAttempts  int
	RetryOn      []string
	InitialDelay time.Duration
	MaxDelay     time.Duration
	// InteractiveStallTimeout is the quiet period after which an interactive
	// session is flagged for attention (never restarted). Zero means the driver
	// default (see interactiveStallBudget).
	InteractiveStallTimeout time.Duration
}

// resolveRetryPolicy merges a per-session override onto the global policy,
// field by field: a field set on override wins; an unset override field
// inherits the resolved global value (post-...OrDefault()), never a bare
// per-field zero-value default. This is what stops a per-session override
// that only sets MaxAttempts from silently widening a narrowed global RetryOn
// back to the all-three fallback.
func ResolveRetryPolicy(global config.RetryPolicyConfig, override *config.RetryPolicyConfig) RetryPolicy {
	resolved := RetryPolicy{
		Enabled:      global.EnabledOrDefault(),
		MaxAttempts:  global.MaxAttemptsOrDefault(),
		RetryOn:      global.RetryOnOrDefault(),
		InitialDelay: time.Duration(global.InitialDelaySeconds) * time.Second,
		MaxDelay:     time.Duration(global.MaxDelaySecondsOrDefault()) * time.Second,

		InteractiveStallTimeout: global.InteractiveStallTimeoutOrDefault(),
	}
	if override == nil {
		return resolved
	}
	if override.Enabled != nil {
		resolved.Enabled = *override.Enabled
	}
	if override.MaxAttempts > 0 {
		resolved.MaxAttempts = override.MaxAttempts
	}
	if len(override.RetryOn) > 0 {
		// FilteredRetryOn (not RetryOnOrDefault) so an override where every
		// entry is an unknown/typo'd reason falls back to the already-resolved
		// global value above, rather than RetryOnOrDefault's own empty-result
		// fallback silently widening a deliberately narrow override to all
		// three reasons.
		if filtered := override.FilteredRetryOn(); len(filtered) > 0 {
			resolved.RetryOn = filtered
		}
	}
	if override.InitialDelaySeconds > 0 {
		resolved.InitialDelay = time.Duration(override.InitialDelaySeconds) * time.Second
	}
	if override.MaxDelaySeconds > 0 {
		resolved.MaxDelay = time.Duration(override.MaxDelaySeconds) * time.Second
	}
	if override.InteractiveStallMinutes > 0 {
		resolved.InteractiveStallTimeout = override.InteractiveStallTimeoutOrDefault()
	}
	return resolved
}

// defaultJitterFraction is the +/- bound applied to every computed backoff
// delay in production, preventing a shared-cause failure (network blip,
// service restart) from producing a synchronized restart storm across
// multiple sessions failing at the same instant.
const DefaultJitterFraction = 0.1

// minAttemptZeroFloor is a small fixed floor applied whenever the computed
// base delay would otherwise be exactly zero — the default policy keeps
// InitialDelaySeconds at 0 for AC7 backward-compat, and 0*2^0 is still 0, so
// without this floor a shared-cause failure hitting several sessions at the
// same poll tick would restart them all in perfect lockstep even with jitter
// enabled (jitter scales the base delay; jitter of zero is still zero).
const minAttemptZeroFloor = 2 * time.Second

// backoffDelay returns min(initial*2^attempt, max) +/- jitterFraction, never
// negative, never exceeding max*(1+jitterFraction). Guards against
// 1<<attempt overflow for large attempt counts by capping directly at max.
func BackoffDelay(attempt int, initial, max time.Duration, jitterFraction float64) time.Duration {
	if max <= 0 {
		max = 300 * time.Second
	}
	var base time.Duration
	switch {
	case attempt < 0:
		base = initial
	case attempt >= 63:
		// 1<<attempt would overflow int64 (or land on an ambiguous shift-by-width
		// result) long before this — any policy reaching attempt 63 wants the cap.
		base = max
	default:
		multiplier := int64(1) << uint(attempt)
		if initial > 0 && multiplier > 0 && initial > max/time.Duration(multiplier) {
			// initial*multiplier would exceed (or overflow toward) max — cap
			// directly instead of computing the intermediate product.
			base = max
		} else {
			base = initial * time.Duration(multiplier)
		}
	}
	if base <= 0 {
		base = minAttemptZeroFloor
	}
	if base > max {
		base = max
	}
	if jitterFraction <= 0 {
		return base
	}
	jitterRange := float64(base) * jitterFraction
	jittered := float64(base) + (rand.Float64()*2-1)*jitterRange
	if jittered < 0 {
		jittered = 0
	}
	upperBound := float64(max) * (1 + jitterFraction)
	if jittered > upperBound {
		jittered = upperBound
	}
	return time.Duration(jittered)
}

// restartGraceWindow bounds how long after this process's boot a tmux_exited
// failure is treated as restart-grace (a routine `make install-service`
// deploy killing every tmux session at once) rather than a genuine crash that
// consumes an attempt.
const restartGraceWindow = 60 * time.Second

// retryDecision is evaluateSessionRetry's outcome for a single failure
// occurrence.
type retryDecision int

const (
	// retryDecisionScheduled: eligible; the caller should set NextRetryAt and
	// append a RetryAttemptRecord without restarting yet.
	RetryDecisionScheduled retryDecision = iota
	// retryDecisionNotEligible: reason is not in policy.RetryOn (or the policy
	// is disabled) — skip straight to PermanentlyFailed, no wait.
	retryDecisionNotEligible
	// retryDecisionExhausted: attempt count already at (or beyond) the cap —
	// transition to PermanentlyFailed.
	retryDecisionExhausted
	// retryDecisionRestartGrace: eligible, reason is tmux_exited, and this
	// process booted within restartGraceWindow — restart immediately without
	// consuming an attempt.
	RetryDecisionRestartGrace
)

// evaluateSessionRetry decides whether a failure with the given reason should
// be scheduled for automated retry, given the current RetryState and resolved
// RetryPolicy. Pure and side-effect-free — no I/O, no mutation — mirroring
// backlog_remediation.go's evaluateRemediation shape.
//
// bootTime is passed explicitly (rather than read from the serverStartTime
// package var directly) so tests can simulate "server booted recently"
// without process-level tricks — matches evaluateRemediation's own bootTime
// param.
func EvaluateSessionRetry(rs domain.RetryState, policy RetryPolicy, reason string, now, bootTime time.Time) retryDecision {
	if !policy.Enabled {
		return retryDecisionNotEligible
	}
	if !slices.Contains(policy.RetryOn, reason) {
		return retryDecisionNotEligible
	}
	if reason == "tmux_exited" && now.Sub(bootTime) < restartGraceWindow {
		return RetryDecisionRestartGrace
	}
	if rs.RetryAttempt >= rs.RetryMaxAttempts {
		return retryDecisionExhausted
	}
	return RetryDecisionScheduled
}
