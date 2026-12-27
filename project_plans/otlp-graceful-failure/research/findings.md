# Research Findings: OTLP Exporter Graceful Failure

## Root Cause

### The Injected Bootstrap runs unconditionally
`project_plans/go-auto-instrumentation/implementation/overhead-report.md` §"Secondary finding" (line 74) confirms:

> With `OTEL_ENABLED`/`DD_TRACE_ENABLED` both unset, the woven binary still attempts its own "auto-export" and logs a repeating `traces export: Post "https://localhost:4318/v1/traces": dial tcp [::1]:4318: connect: connection refused` roughly once per second.

The Injected Bootstrap is a synthetic `init()` injected by otelc at compile time (`project_plans/go-auto-instrumentation/research/architecture.md` lines 207-211). It runs BEFORE `main()` and is NOT gated by `OTEL_ENABLED` or `DD_TRACE_ENABLED` — those private vars are only read by `telemetry.DefaultConfig()` (`telemetry/telemetry.go` lines 84-85).

### Why Spike D missed it
Spike D verified zero spans reached the collector, but it always ran WITH a collector listening. "Connection refused" only occurs when no collector is running — a condition Spike D never tested. This overhead-report finding is a later (Phase 3) discovery, after the spike phase concluded. Spike D.2's Exporter Toggle remedy was marked N/A because Spike D passed — but that pass condition was "zero spans to collector", not "no log noise".

### The https vs http scheme
The Injected Bootstrap uses standard OTel env var defaults. Verified in `otlptracehttp@v1.46.0` `client.go` (`getScheme`): the exporter uses `https` unless `WithInsecure`/an `http://` endpoint is set, so with no endpoint configured the default is `https://localhost:4318`. Port 4318 in a typical local dev setup (Datadog agent, otel-collector) is plaintext HTTP (no TLS). The `https://` scheme means the binary tries to initiate TLS against a non-TLS listener, which produces the connection error.

The app-level `telemetry.go` already uses `http://localhost:4318` (`DefaultOTLPHTTPEndpoint`, line 34) — the scheme bug is only in the Injected Bootstrap's default.

## Suppression Mechanism Options

### Option A: `OTEL_TRACES_EXPORTER=none` (and metrics equivalent)
`architecture.md` line 183: `OTEL_TRACES_EXPORTER` defaults to `otlp`; setting it to `none` prevents the Injected Bootstrap from creating an OTLP exporter. Setting this in the service launch template (systemd/launchd) suppresses the export entirely for the default no-telemetry case.

**Limitation:** Env vars are read at init() time. Setting them from within `main()` or `telemetry.go`'s DefaultConfig() is too late — the Injected Bootstrap's init() has already created the exporter before `main()` runs.

### Option B: `otel.SetErrorHandler()` (rate-limited error handler)
The Go OTel SDK's global error handler (`otel.SetErrorHandler()`) is called whenever a provider-level error occurs, including failed OTLP exports. This is an async callback — it fires when the BatchSpanProcessor's goroutine fails to deliver a batch (every ~8s), not at init() time.

A custom handler installed in the `telemetry` package's `init()` (which runs before `main()`) is in place by the time the first export attempt fires (8s after process start). This is the right safety net.

**Key API:** `otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { ... }))` — no new dependency, already in `go.opentelemetry.io/otel v1.46.0`.

### Option C: `OTEL_SDK_DISABLED=true`
Not mentioned in this codebase's OTel architecture docs. The standard is `OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none` (architecture.md line 243). Do not use `OTEL_SDK_DISABLED` as the primary mechanism; use Option A.

## Existing Infrastructure

| Component | Location | Relevance |
|---|---|---|
| Rate-limiting pattern | `log/dropcounter.go` | DropCounter (every 100th drop); adapt for OTLP error backoff |
| Error handler API | `go.opentelemetry.io/otel` v1.46.0 | `SetErrorHandler`, `ErrorHandlerFunc` — already in go.mod |
| OTLP HTTP dep | `go.mod` — `otlptracehttp v1.46.0 // indirect` | Present but indirect; no direct use needed for the error handler |
| Smoke test | `scripts/otel-auto-smoke.sh` | Verifies zero spans to collector. Does NOT verify "no connection refused" in app log. |
| Service template | `scripts/install-service.sh` | No OTEL_ vars in generated unit. User adds via `~/.stapler-squad/service.env`. |
| BatchSpanProcessor interval | 8s (from `otel-auto-smoke.sh:34` and spike-verdicts.md Spike B) | First export attempt occurs 8s after init(); error handler must be in place by then. |

## Scheme Fix

The Injected Bootstrap's `https://localhost:4318` default is controlled by `OTEL_EXPORTER_OTLP_ENDPOINT`. Setting this to `http://localhost:4318` before process start (via service.env or env var) corrects the scheme. Inside the binary, we cannot override it before init() runs.

For the app-level telemetry: `telemetry.go:34` already uses `http://` correctly — no change needed there.

## Test Infrastructure

`telemetry/telemetry_test.go` has 6 tests using in-memory providers (no Docker/network). The pattern for testing the error handler is:
- Call `otel.SetErrorHandler()` with a test handler
- Trigger errors via a mock exporter
- Assert rate-limiting behaviour

## Adoption Recommendation

`project_plans/go-auto-instrumentation/implementation/adoption-recommendation.md` lists the connection-refused spam as a "Not yet true" blocker for making the woven build the default. Fixing this item unblocks that adoption recommendation.
