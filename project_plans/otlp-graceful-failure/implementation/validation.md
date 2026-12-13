# Validation: OTLP Graceful Failure Plan

## Adversarial Review Findings and Resolutions

### Finding 1 — CONCERN: otelc.runtime.go injection into non-main packages
**Issue**: otelc generates `otelc.runtime.go` into every package passed as a build target
(`scripts/otel-auto-build.sh` comment). If a `otelc.runtime.go` lands in a package that
`telemetry` imports (e.g., `session/ent`, `log`), that package's init() runs BEFORE
`telemetry.init()`, meaning the error handler might not be installed in time.

**Resolution**: The build target is always `.` (the main package). `otelc setup`'s
`generateRuntimePerPackage` writes `otelc.runtime.go` into packages that *contain woven
functions*, not into the build target's package. The `telemetry` package itself has no woven
functions (no `net/http`, `database/sql` or gRPC usages it owns). The main package's
`otelc.runtime.go` runs AFTER all imported packages' init()s — including `telemetry.init()`.
In practice this means the error handler is in place before otelc's main-package init() fires.
**Concern not a blocker**, but the `telemetry.init()` comment must document this ordering
assumption.

### Finding 2 — FLAW (now fixed): `SetErrorHandler` scope / delegateErrorHandlerOnce
**Issue**: the OTel SDK's `delegateErrorHandlerOnce` means the first caller "wins" the delegate
slot. If otelc's runtime calls `SetErrorHandler` before our `telemetry.init()`, our call would
update the global but not the already-wired delegate, and errors might bypass our handler.

**Resolution**: Go import order guarantees `telemetry.init()` runs BEFORE `otelc.runtime.go`'s
init() (which is in the main package). Our call to `SetErrorHandler` is therefore FIRST, not
second. The `delegateErrorHandlerOnce` fires for our handler. Any subsequent `SetErrorHandler`
call (by otelc, if it makes one — not confirmed by research) would replace the global but not
our wired delegate. Since `otel.Handle(err)` calls the global handler, otelc's handler (if it
replaces ours in the global) would then be in the call path. To defend against this:
- Our error handler's `Handle` method checks `suppressAll` / rate-limit and delegates unknown
  errors to `otel.Handle()` on the global itself (not to a saved previous handler). This
  creates a potential loop if otelc replaces the global with its own handler that also
  delegates to global — in practice otelc does not install an error handler (no evidence in
  the codebase), so the risk is theoretical.

**Practical outcome**: safe. No change to plan needed beyond the comment in `telemetry.init()`.

### Finding 3 — FLAW (resolved): Direct binary invocations unprotected by Task 3 alone
**Issue**: Task 3 adds `OTEL_TRACES_EXPORTER=none` to the service template, but developers
running `./stapler-squad` directly get no protection. AC1 requires zero spam unconditionally.

**Resolution**: Updated DD-1 and Task 1 to use a dual-mode handler: when no telemetry env vars
are set, the handler silently drops ALL export errors (suppression mode). This is an in-binary
mechanism that works for both service-managed and direct invocations. Task 3 (service unit
defaults) is now belt-and-suspenders — it prevents the exporter from being created, so the
handler never fires. AC1 is satisfied by both mechanisms independently.

### Finding 4 — FLAW (resolved): AC1/AC2 reconciliation in smoke test
**Issue**: Task 4's `--no-collector` smoke test greps for "connection refused". If the handler
only rate-limited (logging the first occurrence), the grep would find one line and fail.

**Resolution**: Task 1's suppression mode drops ALL errors when no telemetry vars are set.
Task 4 runs with no OTEL vars set → suppression mode → zero "connection refused" in log →
grep passes. AC1 and AC4 are now consistent.

### Finding 5 — CONCERN: resource.Merge bug interaction
The known `telemetry.Initialize` failure (Schema URL conflict) doesn't affect the error
handler: the handler is registered in `telemetry.init()` against the global `ErrorHandler`,
independent of whether a TracerProvider is installed. Task 8's comment should note this.

---

## Validation Findings (Feasibility)

### V1 — Service unit structure confirmed
`scripts/install-service.sh` lines 372-374: new default OTEL_ vars go between the `PATH`
`Environment=` line (373) and `$(service_env_systemd_lines)` (374). Last `Environment=` for a
key wins in systemd, so user overrides in `service.env` take precedence. The macOS launchd
section uses a dict; the same insertion point applies.

### V2 — telemetry package init() feasibility
No existing `init()` in `telemetry/telemetry.go`. `go.opentelemetry.io/otel` is already
imported (line 12) and is a direct dependency (go.mod line 54 at v1.46.0, no `// indirect`).
Adding a new `telemetry/error_handler.go` with its own package-level `init()` requires no
new imports and no changes to `telemetry.go`.

### V3 — otel-auto-smoke.sh flag extensibility confirmed
Flag parsing is a `for arg in "$@"` loop (lines 42-53) with `--suppression`, `--self-test`,
`--with-subprocess` cases and an error exit for unknown `-*` flags. A `--no-collector` case
fits cleanly. The script currently always starts the Docker collector — the new mode skips
that call.

### V4 — go.opentelemetry.io/otel is a direct dep
go.mod line 54: `go.opentelemetry.io/otel v1.46.0` (no `// indirect`). No go.mod changes needed.

### V5 — Adoption-recommendation P6 unblocked
`adoption-recommendation.md` P6 exactly describes the connection-refused spam. Fixing this
item satisfies P6's check condition. P1–P5 and P7–P9 remain outstanding for full default
adoption — this item unblocks P6 specifically, not the full adoption recommendation.

---

## AC Coverage Matrix (after plan updates)

| AC | Mechanism | Coverage |
|---|---|---|
| AC1 (no spam at default startup) | Task 1 suppression mode (in-binary) + Task 3 service unit | Direct runs AND service-managed installs |
| AC2 (rate-limited when OTEL_ENABLED=true) | Task 1 rate-limit mode | In-binary, any launch path |
| AC3 (http not https for 4318) | Tasks 6, 7, 8 (docs + telemetry.go comment) | Documentation only; scheme in Injected Bootstrap is controlled by OTEL_EXPORTER_OTLP_ENDPOINT env var, not code |
| AC4 (smoke test passes without collector) | Task 4 (--no-collector mode) + Task 1 (suppression mode ensures zero matches) | Automated regression guard |
| AC5 (docs updated) | Tasks 6, 7, 8 | Both how-to docs updated |

**All ACs achievable with the updated plan.** No unresolvable blockers found.
