# Requirements: tymux-binary-preflight

## Problem Statement

When a user flips on the `"tymux"` feature flag (via `SetTymuxGlobalOverride`) or adds a
per-session canary override (via `SetTymuxSessionOverride`), the RPC currently persists the
change unconditionally — even when the `tymuxd` binary is not installed. Any session that
subsequently resolves to the tymux backend then fails at startup with a confusing error rather
than a clear "binary not found" message at the moment the flag was set.

## Background

- `TymuxdBinary()` returns `"tymuxd"` by default (looked up from `PATH`) or `$TYMUXD_BIN`.  
  The embedded-binary build (`//go:build embed_tymux`) always has the binary available.
- `SetTymuxGlobalOverride` and `SetTymuxSessionOverride` in `TymuxRolloutService`  
  persist the flag/override immediately with no precondition check.
- `DaemonVersionInfo.InstalledVersion` in `GetTymuxRolloutStatus` indirectly surfaces binary
  availability (empty = unresolvable) but only after a full probe, and only in read status calls.
- The UI disable/enable controls for the global override currently have no guard preventing
  enabling tymux when the binary is absent.

## Scope

- **In scope:** guard `SetTymuxGlobalOverride(forceTymux=true)` and `SetTymuxSessionOverride(forceTymux=true)` with a binary-availability preflight check; surface availability in status; block enable in the UI when unavailable.
- **Out of scope:** auto-install or download of tymuxd; changes to tymux session startup path itself; non-binary-preflight checks (network, permissions, etc.).

## Acceptance Criteria

1. `SetTymuxGlobalOverride(forceTymux=true)` returns `FAILED_PRECONDITION` with a human-readable message when the tymuxd binary is not resolvable, and does **not** persist the flag.
2. `SetTymuxSessionOverride(forceTymux=true)` returns `FAILED_PRECONDITION` with a human-readable message when the tymuxd binary is not resolvable, and does **not** persist the override.
3. A `binary_available bool` field is added to `TymuxRolloutStatus` and populated on every RPC call (not just `GetTymuxRolloutStatus`).
4. The UI's "enable tymux" and "force tymux on for session" controls are disabled with an explanatory tooltip/message when `binary_available=false`.
5. All new backend logic is covered by unit tests using the existing injection seam pattern (`detectDaemon` / `replaceDaemon` style); the binary-availability check is itself injectable to avoid real `exec.LookPath` calls in tests.
6. The binary-availability check passes when the build uses `//go:build embed_tymux` (embedded binary is always present).
7. Existing calls to `SetTymuxGlobalOverride(forceTymux=false)` and clearing session overrides (`forceTymux` unset) are unaffected and do not perform the binary check.
