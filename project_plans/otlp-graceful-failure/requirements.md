# Requirements: OTLP Exporter Graceful Failure

## Item ID
03377fda-9665-45fc-a6fc-415103d85c47

## Problem Statement

When `stapler-squad` is built with otelc compile-time auto-instrumentation (the default), its Injected Bootstrap initializes an OTLP/HTTP trace exporter at startup that:

1. **Uses `https://localhost:4318`** — but port 4318 is the standard plain-HTTP OTLP endpoint (no TLS); the `https` scheme is wrong for a local dev setup.
2. **Retries every ~1 second** when no collector is reachable, logging `traces export: Post "https://localhost:4318/v1/traces": dial tcp [::1]:4318: connect: connection refused` on every attempt.
3. **Never backs off** — the spam continues indefinitely as long as no collector is running.
4. **Activates unconditionally** — the Injected Bootstrap initializes with auto-export even when neither `OTEL_ENABLED` nor `DD_TRACE_ENABLED` is set, contradicting the app's intent to default-off.

Documented in `project_plans/go-auto-instrumentation/implementation/overhead-report.md` §"Secondary finding" as a "real, disclosed background cost" that was out of scope for the instrumentation epic — now needs to be addressed.

## Acceptance Criteria

### AC1 — No connection-refused spam at default startup
Given a `stapler-squad` binary started without `OTEL_ENABLED=true` or `DD_TRACE_ENABLED=true`, when no OTLP collector is listening on localhost:4317 or localhost:4318, then no `connection refused` or export error appears in the log at any rate.

### AC2 — Rate-limited / backed-off errors when export is intentionally enabled but collector unreachable
Given `OTEL_ENABLED=true` and `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317` with no collector running, when the exporter attempts to send, then at most one error log line per 60-second window is emitted (exponential backoff capped at ~1 min); subsequent failures within the window are silently dropped.

### AC3 — http scheme, not https, for port 4318
Given port 4318 is the standard plain-HTTP OTLP endpoint, when any exporter in the codebase references port 4318 as a default, then the scheme is `http://` not `https://`. The Go SDK's `WithInsecure()` or the `http://` prefix is used explicitly; `https://localhost:4318` does not appear as a configured or default value.

### AC4 — Suppression smoke test passes without collector
Running `make otel-auto-smoke-suppression` on a machine with no OTLP collector listening on :4317 or :4318 exits 0 and produces no "connection refused" lines in its captured output.

### AC5 — Telemetry docs reflect correct scheme and new default-off behaviour
`docs/how-to/enable-opentelemetry.md` and `docs/how-to/enable-otel-auto-instrumentation.md` document:
- Port 4318 uses `http://` (not `https://`).
- How to fully suppress the Injected Bootstrap export (env var or programmatic).
- The backoff/rate-limit behaviour when export is enabled but collector is unreachable.

## Out of Scope

- Fixing the pre-existing `resource.Merge` Schema URL conflict in `telemetry.go` (tracked separately in `docs/how-to/enable-otel-auto-instrumentation.md` §Known Limitations).
- Changing the otelc version pin.
- Implementing a reachability probe that blocks startup until a collector is available.
