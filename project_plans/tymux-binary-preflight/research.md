# Research: tymux-binary-preflight

Task: Research the call sites, binary resolution, injection seams, proto field numbering, comparable guard patterns, UI disable patterns, and test file locations for the tymux binary preflight feature.

---

## 1. Exact Call Sites That Need a Guard

The only write paths that persist the tymux-on state are:

- **`TymuxRolloutService.SetTymuxGlobalOverride`** in `server/services/adminmisc/tymux_rollout_service.go:161` — calls `cfg.SetTymuxGlobalOverride(req.Msg.ForceTymux)`.
- **`TymuxRolloutService.SetTymuxSessionOverride`** in `server/services/adminmisc/tymux_rollout_service.go:146` — calls `cfg.SetTymuxSessionOverride(req.Msg.GetSessionName(), req.Msg.ForceTymux)`.

The underlying config methods (`config.SetTymuxGlobalOverride`, `config.SetTymuxSessionOverride`) are only called from within those two RPC handlers. No other path in production code calls either setter (confirmed: only doc comments, test files, and dead env-var fallback code reference them). The check belongs exclusively in `TymuxRolloutService`, not in the config layer, so the config layer stays a simple data store.

**`ReplaceTymuxd`** does **not** need this guard: it calls `EnsureDaemonRunning` which spawns the binary itself — if the binary is missing that path will fail on its own with a clear error at the execution site. The guard is only needed where we persist a flag that will be checked later at session-creation time, not at binary execution time.

---

## 2. Binary Resolution Path

### Non-embedded build (`//go:build !embed_tymux` — `session/tymux/binary.go`)

```go
func TymuxdBinary() string {
    if bin := os.Getenv("TYMUXD_BIN"); bin != "" {
        return bin
    }
    return "tymuxd"
}
```

Returns the bare string `"tymuxd"` by default — requires PATH resolution at exec time. TYMUXD_BIN overrides to an absolute or relative path. This path **can fail** if `tymuxd` is not on PATH: `exec.LookPath("tymuxd")` will return an error.

### Embedded build (`//go:build embed_tymux` — `session/tymux/binary_embedded.go`)

```go
func TymuxdBinary() string {
    if bin := os.Getenv("TYMUXD_BIN"); bin != "" {
        return bin
    }
    extractOnce.Do(func() {
        extractPath, extractErr = extractEmbeddedTymuxd()
    })
    if extractErr != nil {
        return "tymuxd"  // falls back to PATH if extraction failed
    }
    return extractPath  // absolute path to extracted cache file
}
```

The embedded case **can fail** in two ways: `tymuxdEmbedded` is empty (build artifact missing; compile-time error normally prevents this) or `extractEmbeddedTymuxd()` fails (disk full, `UserCacheDir()` unavailable). On failure it falls back to `"tymuxd"` on PATH — so the same availability check applies.

**Key insight**: `TymuxdBinary()` always returns a string; it never returns an error. The binary-availability check must happen separately by trying to resolve the returned string.

The correct check for the non-embedded default case is `exec.LookPath(TymuxdBinary())`. For an absolute path (TYMUXD_BIN or extracted embed), `os.Stat` is sufficient. The `exec.LookPath` function handles both — it uses `os.Stat` for absolute paths and PATH search for bare names.

---

## 3. Existing Injection Seams

`TymuxRolloutService` currently has two injectable seams (fields set in `NewTymuxRolloutService` and overridden in tests):

```go
type TymuxRolloutService struct {
    detectDaemon  func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo
    replaceDaemon func(ctx context.Context, cfg tymux.DaemonConfig, allowInterrupt bool) (tymux.DaemonVersionInfo, error)
}
```

The pattern is: a function-typed struct field, set in the constructor to the real implementation, overridden in tests to a stub. `newIsolatedTymuxRolloutService` stubs both to no-ops in tests.

**New seam signature for `checkBinary`:**

```go
checkBinary func(binaryPath string) error
```

Default real implementation:

```go
func checkBinaryAvailable(binaryPath string) error {
    if _, err := exec.LookPath(binaryPath); err != nil {
        return fmt.Errorf("tymux: binary %q not found: install tymuxd or build with embed_tymux: %w", binaryPath, err)
    }
    return nil
}
```

In tests: `s.checkBinary = func(string) error { return nil }` (available) or `return errors.New("not found")` (unavailable).

The function is added to `server/services/adminmisc/tymux_rollout_service.go` and the default wired in `NewTymuxRolloutService`. Alternatively it could live in `session/tymux/` as `IsBinaryAvailable(path string) error`, but it's simpler to keep it internal to `adminmisc` since it's only called from within `TymuxRolloutService`.

---

## 4. Proto Field Conventions

Current `TymuxRolloutStatus` fields:
```
bool global_env_var_set = 1;           (deprecated)
Timestamp rollback_rehearsal_... = 2;
repeated TymuxSessionOverrideEntry = 3;
optional bool global_override = 4;
TymuxdVersionInfo daemon = 5;
```

Next available field number: **6**.

`binary_available bool` should be field **6** in `TymuxRolloutStatus`. It is a plain `bool` (not `optional`) because the absence of tymuxd is itself meaningful and defaults to `false` (safe — UI will show "binary unavailable" until the backend explicitly says `true`). This follows the same convention as `global_env_var_set` (a plain bool).

---

## 5. Comparable Guard Pattern (StreamHub)

`StreamHubRolloutService.SetStreamHubGlobalOverride` and `SetStreamHubSessionOverride` have **no analogous preflight check** — stream-hub is a pure in-process feature with no external binary dependency, so no availability check is needed there. The pattern to follow for tymux is new; there is no existing analog to mirror.

The error code `connect.CodeFailedPrecondition` is already used in `ReplaceTymuxd` (for "live sessions would be interrupted") — consistent to use it here for "binary not found, cannot enable".

---

## 6. UI Disable Pattern

`RolloutStatusSection` handles disabled state via the `disabled` prop on buttons:

```tsx
<button
  disabled={busy || globalOverride === true}
  onClick={() => onSetGlobalOverride(true)}
>Force on for everything</button>
```

The component interface (`RolloutStatusSectionProps`) does not currently have a `binaryAvailable` prop — it would need to be added, or the check can live in `TymuxRolloutPanel.tsx` itself (not shared in `RolloutStatusSection` since stream-hub doesn't have this concept).

**Recommended UI approach**: Add a `binaryAvailable: boolean` prop to `RolloutStatusSection` only if it makes sense to share; otherwise handle it only in `TymuxRolloutPanel.tsx`:
- Disable the "Force on for everything" button with `disabled={busy || globalOverride === true || binaryAvailable === false}`.
- Disable "Force tymux on for session" with the same guard.
- Show a warning banner `<p role="alert">tymuxd binary not found — install tymuxd before enabling.</p>` above the controls when `binaryAvailable === false`.

Since `binary_available` is a new field on `TymuxRolloutStatus` (populated on every RPC including `GetTymuxRolloutStatus`), the UI reads it from the status response and passes it as state. The loading state can default to `true` (optimistic, avoids a flash of "binary not found" on first load before the status is fetched — see also: the existing pattern where `loading` state starts `true`).

---

## 7. Test File Location

Tests go in `server/services/adminmisc/tymux_rollout_service_test.go` (package `adminmisc`, the existing file). The existing injection pattern is confirmed:

```go
func newIsolatedTymuxRolloutService(t *testing.T) *TymuxRolloutService {
    svctest.WithIsolatedStateDir(t)
    s := NewTymuxRolloutService()
    s.detectDaemon = func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo { return tymux.DaemonVersionInfo{} }
    s.replaceDaemon = func(context.Context, tymux.DaemonConfig, bool) (tymux.DaemonVersionInfo, error) {
        return tymux.DaemonVersionInfo{}, errors.New("replaceDaemon not stubbed")
    }
    return s
}
```

The new tests will also set `s.checkBinary` on the service instance to control availability. The helper should be extended to also stub `checkBinary` to `func(string) error { return nil }` (assume binary available by default, to keep existing tests unaffected).

---

## Key Design Decisions

### (a) `checkBinary` injection seam signature

```go
// In TymuxRolloutService struct:
checkBinary func(binaryPath string) error

// Real implementation (wired in NewTymuxRolloutService):
func checkBinaryAvailable(path string) error {
    if _, err := exec.LookPath(path); err != nil {
        return fmt.Errorf("tymux: binary %q not found (install tymuxd or build with -tags embed_tymux): %w", path, err)
    }
    return nil
}
```

Call site in `SetTymuxGlobalOverride` before persisting (only when `req.Msg.ForceTymux != nil && *req.Msg.ForceTymux == true`):
```go
if req.Msg.ForceTymux != nil && *req.Msg.ForceTymux {
    if err := s.checkBinary(tymux.TymuxdBinary()); err != nil {
        return nil, connect.NewError(connect.CodeFailedPrecondition, err)
    }
}
```

### (b) `binary_available` proto field number

Field **6** in `TymuxRolloutStatus`, plain `bool` (not optional), populated on every RPC call in the `status()` method.

### (c) Which RPCs need the guard

- `SetTymuxGlobalOverride(forceTymux=true)` — **yes**
- `SetTymuxSessionOverride(forceTymux=true)` — **yes**
- `ReplaceTymuxd` — **no** (the binary is used immediately; failures are self-surfacing)
- `CompleteTymuxRollbackRehearsal` — **no** (historical record only)
- Clearing/unsetting overrides — **no** (disabling tymux needs no binary check)

### (d) UI approach for surfacing unavailability

1. Add `binaryAvailable` to `TymuxRolloutPanel.tsx` local state (default `true` to avoid flash on load).
2. Set from `status.binaryAvailable` in `applyStatus`.
3. Disable "Force on for everything" and "Force tymux on for session" buttons when `!binaryAvailable`.
4. Show an inline warning banner `<p role="alert">` above the global override controls.
5. Keep `RolloutStatusSection` unchanged (binary availability is tymux-specific); handle it in `TymuxRolloutPanel.tsx` only.
