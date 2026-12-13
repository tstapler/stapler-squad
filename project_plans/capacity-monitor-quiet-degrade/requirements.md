# CapacityMonitor: degrade quietly when a provider has no credential

Backlog item a4a3cc2c-2c59-46d5-a062-553d13cd5545.

## Problem
`CapacityMonitor.poll` (`server/services/capacity/capacity_monitor.go`) calls every registered
provider client each 60s. A provider with no credential (anthropic, google) fails in
`credkit.CredentialChain.Resolve` and logs `failed to poll limits` at WARN every poll.

## Requirements
1. (AC1) A provider whose `QueryLimits` fails with `credkit.ErrNoCredential` is marked
   not-configured, logged once at INFO, and not polled again until its retry time.
2. (AC2) `GetProviderLimitsResponse.limits.not_configured` (new proto field) is true for such a
   provider, so the capacity UI/clients can show "not configured" rather than an error.
3. (AC3) The credential lookup re-runs on a slow interval (10 min) and immediately when
   `ResetNotConfigured()` is called (config change). When a credential appears the provider
   leaves the not-configured set and is logged once as configured.

## Non-goals
Other poll errors (network, 5xx) keep the existing WARN behaviour.

## Notes
There is no web-app consumer of `GetProviderLimits` today (grep of `web-app/src`), and no
config-change hook in `config/`; the RPC field is the UI contract and `ResetNotConfigured`
is the hook point.
