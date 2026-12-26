# Implementation Plan: OTLP Exporter Graceful Failure

## Context

The otelc Injected Bootstrap initializes an OTLP/HTTP trace exporter unconditionally at binary
startup (init() time, before `main()`). When no OTLP collector is reachable, it logs
`connection refused` roughly every second. The root cause, confirmed in
`project_plans/go-auto-instrumentation/implementation/overhead-report.md` §"Secondary finding",
is threefold:

1. The Injected Bootstrap runs regardless of `OTEL_ENABLED`.
2. The BatchSpanProcessor retries export every ~8s and logs each failure.
3. The Injected Bootstrap defaults to `https://localhost:4318` (wrong scheme; 4318 is plaintext HTTP).

## Design Decisions

### DD-1: Dual-mode global OTel error handler
Install `otel.SetErrorHandler()` in `telemetry` package's `init()`. Since `telemetry` is imported
by `main`, its `init()` runs before `otelc.runtime.go`'s `init()` in the main package — Go
guarantees all transitively-imported packages initialize before the importing package. The
BatchSpanProcessor goroutine's first export attempt fires ~8s after process start, so the
handler is installed well before the first export attempt.

The handler has two modes, selected at install time by reading env vars:

- **Suppression mode** (when none of `OTEL_ENABLED`, `DD_TRACE_ENABLED`, or
  `OTEL_EXPORTER_OTLP_ENDPOINT` are set): silently drop ALL export errors — zero log lines.
  This satisfies AC1 for both service-managed AND direct binary invocations.
- **Rate-limit mode** (when any of the above is set): log at WARN once per 60-second window;
  suppress subsequent errors within the window; log suppressed count at window close.
  This satisfies AC2.

Rationale: Cannot set `OTEL_TRACES_EXPORTER=none` from within the binary before init() (the
exporter is already created). The error handler is the only in-binary mechanism that works at
export time. Dual modes allow complete silence for the common case while still giving signal
when telemetry is intentionally configured. No new dependency.

### DD-2: Service launch template defaults `OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none`
Add these two env vars to the generated systemd/launchd service unit in `scripts/install-service.sh`.
They are set at a lower precedence than the user's `~/.stapler-squad/service.env`, so enabling
telemetry still works by adding `OTEL_ENABLED=true ...` to service.env.

Rationale: `OTEL_TRACES_EXPORTER=none` prevents the Injected Bootstrap from even creating an
exporter, eliminating the noise entirely for the common no-telemetry case. This is the env var
specifically called out in `research/architecture.md` line 183.

### DD-3: Smoke test gains a no-collector leg
`scripts/otel-auto-smoke.sh` gains a `--no-collector` mode (and `make otel-auto-smoke-no-collector`
Makefile target): starts the app for 15s without any OTLP collector, then greps the app log
for `connection refused`. Passes if none found.

Rationale: the existing `--suppression` mode only checks zero spans reaching a collector. It does
not catch the "logs connection refused without a collector" regression this item fixes.

### DD-4: Document correct scheme (http vs https) and suppression env vars
Update `docs/how-to/enable-otel-auto-instrumentation.md` and `docs/how-to/enable-opentelemetry.md`
to state:
- Port 4318 is plain-HTTP OTLP (`http://`), not HTTPS. Use `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318` for HTTP.
- Setting `OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none` fully suppresses the Injected Bootstrap.
- The backoff/rate-limit error handler AC2 behaviour when export is intentionally enabled.

## Task Breakdown

### Task 1 — `telemetry/error_handler.go` (new file) — est. 2h
Implements `exportErrorHandler` struct with dual-mode behaviour:

```go
type exportErrorHandler struct {
    suppressAll bool          // true when no telemetry vars are set (suppression mode)
    lastLogged  atomic.Int64  // Unix seconds
    suppressed  atomic.Int64  // count since last log
    window      time.Duration // default 60s
}
```

`Handle(err error)`:
- If `h.suppressAll`: return immediately (zero log lines).
- Else if err message contains "connection refused", "dial tcp", or "failed to export":
  - If `now - lastLogged >= window`: log WARN with suppressed count, reset both atomics.
  - Else: increment `suppressed`.
- All other errors: pass through to the pre-install handler (non-export errors unaffected).

`init()` in this file selects mode based on env vars:
```go
func init() {
    suppressAll := os.Getenv("OTEL_ENABLED") != "true" &&
        os.Getenv("DD_TRACE_ENABLED") != "true" &&
        os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == ""
    otel.SetErrorHandler(&exportErrorHandler{
        suppressAll: suppressAll,
        window:      60 * time.Second,
    })
}
```

**AC coverage:** AC1 (complete silence at default startup, in-binary), AC2 (rate-limited when OTEL_ENABLED=true).

### Task 2 — `telemetry/error_handler_test.go` (new file) — est. 2h
Unit tests for `exportErrorHandler`:
- `TestExportErrorHandler_should_SilentlyDropAll_When_SuppressAll`: trigger 10 export errors with `suppressAll=true`; assert zero log calls.
- `TestExportErrorHandler_should_LogFirstExportError_And_SuppressNext_When_RateLimit`: trigger 10 "connection refused" errors within window with `suppressAll=false`; assert 1 log call, suppressed count = 9.
- `TestExportErrorHandler_should_LogAgainAfterWindowExpires`: trigger error, advance clock past window via injected clock, trigger again; assert 2 log calls.
- `TestExportErrorHandler_should_PassThroughNonExportErrors`: trigger a non-export error; assert it goes to the pre-install handler, not suppressed or rate-limited.
- `TestExportErrorHandler_should_SelectSuppressAll_When_NoTelemetryVarsSet`: set no env vars, call `newExportErrorHandler()`, assert `suppressAll=true`.
- Uses injected `clockFn func() time.Time` option for deterministic timing.

### Task 3 — `scripts/install-service.sh` service unit defaults — est. 1h
Add to the systemd `[Service]` section (Linux) and launchd `EnvironmentVariables` dict (macOS):
```
OTEL_TRACES_EXPORTER=none
OTEL_METRICS_EXPORTER=none
```
Place them BEFORE the `service.env` include line so user overrides win. Add a comment:
`# suppress otelc Injected Bootstrap export; override in service.env to enable telemetry`.

**AC coverage:** AC1 (no connection-refused spam at default startup) for systemd/launchd managed installs.

### Task 4 — `scripts/otel-auto-smoke.sh` no-collector test — est. 2h
Add `--no-collector` flag and corresponding `run_no_collector_test()` function:
1. Build the binary (or reuse existing `./stapler-squad`).
2. Set `STAPLER_SQUAD_INSTANCE`, `STAPLER_SQUAD_TMUX_SOCKET` to isolated values.
3. Start the binary with NO OTEL vars set (simulating default service.env behaviour from Task 3).
4. Wait 15s (> 8s BatchSpanProcessor interval × 1.5 for safety).
5. Send SIGTERM; wait for clean exit.
6. Grep the instance log file (`~/.stapler-squad/instances/<name>/logs/staplersquad.log`) for
   `connection refused`; fail if any line found.

**AC coverage:** AC4 (smoke test passes without collector).

### Task 5 — `Makefile` target — est. 30m
Add `otel-auto-smoke-no-collector` target (`.PHONY`):
```makefile
otel-auto-smoke-no-collector: build ## Verify no 'connection refused' logged when started without a collector (requires no OTLP collector on :4318)
    @./scripts/otel-auto-smoke.sh --no-collector
```

### Task 6 — `docs/how-to/enable-otel-auto-instrumentation.md` — est. 1h
- Add §"Port 4318 uses http, not https": explain the scheme mismatch and that `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318` corrects it.
- Update §"Tracing off" to mention `OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none` as the definitive suppression var (now that overhead-report §"Secondary finding" is known, the Spike D.2 N/A note was premature for the no-collector case).
- Document `BackoffErrorHandler` behaviour (AC2).

### Task 7 — `docs/how-to/enable-opentelemetry.md` — est. 30m
- Anywhere `localhost:4318` is referenced, confirm it uses `http://` (not `https://`).
- Cross-reference the auto-instrumentation doc for the Injected Bootstrap suppression env vars.

### Task 8 — `telemetry/telemetry.go` comment — est. 30m
Add a comment near `DefaultOTLPHTTPEndpoint` explaining:
- Why `http://` (not `https://`) — 4318 is plaintext OTLP/HTTP.
- Why the Injected Bootstrap uses `https://localhost:4318` by default and how to suppress it.
- That the BackoffErrorHandler in `error_handler.go` rate-limits any residual errors.

## File Change Summary

| File | Type | Task |
|---|---|---|
| `telemetry/error_handler.go` | new | Task 1 |
| `telemetry/error_handler_test.go` | new | Task 2 |
| `scripts/install-service.sh` | edit | Task 3 |
| `scripts/otel-auto-smoke.sh` | edit | Task 4 |
| `Makefile` | edit | Task 5 |
| `docs/how-to/enable-otel-auto-instrumentation.md` | edit | Task 6 |
| `docs/how-to/enable-opentelemetry.md` | edit | Task 7 |
| `telemetry/telemetry.go` | edit | Task 8 |

## Risk & Mitigations

| Risk | Mitigation |
|---|---|
| `otel.SetErrorHandler()` installed in `telemetry.init()` suppresses errors that the user needs to see (e.g., malformed request errors, auth failures) | Handler only rate-limits errors whose message contains `connection refused` or `failed to export`; other errors pass through unchanged |
| Service unit change breaks existing installs that rely on no OTEL vars being set | Adding `OTEL_TRACES_EXPORTER=none` by default is a no-op when otelc is NOT active; it only suppresses the Injected Bootstrap in woven builds |
| `--no-collector` smoke test flaky if 15s window isn't long enough | Use SIGTERM after 15s; allow BATCH_WAIT × 2 as the wait; test passes even on slow CI by not requiring a strict timing |
| `OTEL_TRACES_EXPORTER=none` doesn't work with the specific otelc version pinned | Confirmed in `architecture.md` line 183/243 as the correct env var; it is a standard OTel env var, not otelc-specific |

## Acceptance Criteria Coverage

| AC | Task(s) |
|---|---|
| AC1 — no spam at default startup | Task 3 (service unit) + Task 1 (error handler as safety net) |
| AC2 — rate-limited when OTEL_ENABLED=true but no collector | Task 1, 2 |
| AC3 — http not https for port 4318 | Task 6, 7, 8 (docs + comment) |
| AC4 — smoke test passes without collector | Task 4, 5 |
| AC5 — docs reflect correct scheme and default-off | Task 6, 7 |
