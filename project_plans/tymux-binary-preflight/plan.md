# Plan: tymux-binary-preflight

## Overview

Guard `SetTymuxGlobalOverride(forceTymux=true)` and `SetTymuxSessionOverride(forceTymux=true)` with
a preflight binary-availability check so users cannot flip on the tymux backend when `tymuxd` is not
installed. Surface availability as a `binary_available` bool in every `TymuxRolloutStatus` response.
Disable tymux-enable controls in the UI when the binary is unavailable.

## Tasks

---

### Task 1: Proto — add `binary_available` to `TymuxRolloutStatus`

**Files touched:**
- `proto/session/v1/tymux_rollout.proto`
- `gen/proto/go/session/v1/` (regenerated, do not hand-edit)
- `web-app/src/gen/session/v1/` (regenerated, do not hand-edit)

**What to do:**
Add `bool binary_available = 6;` to `TymuxRolloutStatus` immediately after the existing `daemon`
field (field 5). Then run `make proto-gen` to regenerate Go and TypeScript bindings.

```proto
message TymuxRolloutStatus {
  bool global_env_var_set = 1;                            // deprecated
  google.protobuf.Timestamp rollback_rehearsal_completed_at = 2;
  repeated TymuxSessionOverrideEntry session_overrides = 3;
  optional bool global_override = 4;
  TymuxdVersionInfo daemon = 5;
  // True when the configured tymuxd binary (TymuxdBinary()) is resolvable
  // on this host. Set on every RPC, not just GetTymuxRolloutStatus.
  bool binary_available = 6;
}
```

**Complexity:** XS
**Ordering:** Must complete before Tasks 3–5 (Go/TS generated types are needed).

---

### Task 2: Backend — `checkBinaryAvailable` helper + `checkBinary` seam

**Files touched:**
- `server/services/adminmisc/tymux_rollout_service.go`

**What to do:**
Add a package-level function and a new struct field:

```go
// checkBinaryAvailable returns an error if binaryPath is not resolvable.
// Uses exec.LookPath which handles both bare names (PATH lookup) and
// absolute paths (os.Stat), matching how the binary is ultimately exec'd.
func checkBinaryAvailable(path string) error {
    if _, err := exec.LookPath(path); err != nil {
        return fmt.Errorf("tymuxd binary %q not found — install tymuxd or build with -tags embed_tymux: %w", path, err)
    }
    return nil
}
```

Extend `TymuxRolloutService`:

```go
type TymuxRolloutService struct {
    detectDaemon  func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo
    replaceDaemon func(ctx context.Context, cfg tymux.DaemonConfig, allowInterrupt bool) (tymux.DaemonVersionInfo, error)
    checkBinary   func(binaryPath string) error   // new
}
```

Wire in `NewTymuxRolloutService`:

```go
func NewTymuxRolloutService() *TymuxRolloutService {
    return &TymuxRolloutService{
        detectDaemon:  tymux.DetectDaemonVersions,
        replaceDaemon: tymux.ReplaceDaemon,
        checkBinary:   checkBinaryAvailable,  // new
    }
}
```

Add `"os/exec"` to the import block (or confirm it is already present).

**Complexity:** XS
**Ordering:** Must complete before Tasks 3–5.

---

### Task 3: Backend — populate `binary_available` in `status()`

**Files touched:**
- `server/services/adminmisc/tymux_rollout_service.go`

**What to do:**
In the `status()` method (which builds `TymuxRolloutStatus` and is called by all five RPCs),
add one line:

```go
func (s *TymuxRolloutService) status() *sessionv1.TymuxRolloutStatus {
    cfg := config.LoadConfig()
    proccontract.RecordBackendInfo(cfg)
    daemonCfg := tymux.ResolveDaemonConfig()   // call once, reuse below

    // ... existing code ...

    return &sessionv1.TymuxRolloutStatus{
        GlobalEnvVarSet:              false,
        RollbackRehearsalCompletedAt: rehearsalCompletedAt,
        SessionOverrides:             overrides,
        GlobalOverride:               globalOverride,
        // BinaryAvailable: true when the binary is resolvable right now.
        BinaryAvailable:              s.checkBinary(daemonCfg.BinaryPath) == nil,
    }
}
```

Note: `tymux.ResolveDaemonConfig()` is currently not stored locally in `status()` — it should be
called once and reused for both `BinaryAvailable` and any existing daemon usage.
Confirm whether `status()` calls `ResolveDaemonConfig` already; if not, add the call.

**Complexity:** XS
**Ordering:** Depends on Tasks 1 and 2.

---

### Task 4: Backend — guard `SetTymuxGlobalOverride`

**Files touched:**
- `server/services/adminmisc/tymux_rollout_service.go`

**What to do:**
In `SetTymuxGlobalOverride`, add the check immediately before `cfg.SetTymuxGlobalOverride(...)`:

```go
func (s *TymuxRolloutService) SetTymuxGlobalOverride(
    ctx context.Context,
    req *connect.Request[sessionv1.SetTymuxGlobalOverrideRequest],
) (*connect.Response[sessionv1.TymuxRolloutStatus], error) {
    // Guard: refuse to enable tymux when the binary is not installed.
    if req.Msg.ForceTymux != nil && *req.Msg.ForceTymux {
        if err := s.checkBinary(tymux.TymuxdBinary()); err != nil {
            return nil, connect.NewError(connect.CodeFailedPrecondition, err)
        }
    }
    cfg := config.LoadConfig()
    if err := cfg.SetTymuxGlobalOverride(req.Msg.ForceTymux); err != nil {
        return nil, connect.NewError(connect.CodeInternal, err)
    }
    return connect.NewResponse(s.status()), nil
}
```

The check runs only when `forceTymux` is explicitly `true`. Disabling (`false`) and clearing
(`nil`) proceed without a check.

**Complexity:** XS
**Ordering:** Depends on Task 2.

---

### Task 5: Backend — guard `SetTymuxSessionOverride`

**Files touched:**
- `server/services/adminmisc/tymux_rollout_service.go`

**What to do:**
Same pattern as Task 4, applied to `SetTymuxSessionOverride`:

```go
func (s *TymuxRolloutService) SetTymuxSessionOverride(
    ctx context.Context,
    req *connect.Request[sessionv1.SetTymuxSessionOverrideRequest],
) (*connect.Response[sessionv1.TymuxRolloutStatus], error) {
    // Guard: refuse to pin a session onto tymux when the binary is not installed.
    if req.Msg.ForceTymux != nil && *req.Msg.ForceTymux {
        if err := s.checkBinary(tymux.TymuxdBinary()); err != nil {
            return nil, connect.NewError(connect.CodeFailedPrecondition, err)
        }
    }
    cfg := config.LoadConfig()
    if err := cfg.SetTymuxSessionOverride(req.Msg.GetSessionName(), req.Msg.ForceTymux); err != nil {
        return nil, connect.NewError(connect.CodeInternal, err)
    }
    return connect.NewResponse(s.status()), nil
}
```

**Complexity:** XS
**Ordering:** Depends on Task 2.

---

### Task 6: Backend tests — `TymuxRolloutService` guard coverage

**Files touched:**
- `server/services/adminmisc/tymux_rollout_service_test.go`

**What to do:**
1. Extend `newIsolatedTymuxRolloutService` to also stub `checkBinary` to a no-op (passes by default):

   ```go
   func newIsolatedTymuxRolloutService(t *testing.T) *TymuxRolloutService {
       svctest.WithIsolatedStateDir(t)
       s := NewTymuxRolloutService()
       s.detectDaemon = func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo {
           return tymux.DaemonVersionInfo{}
       }
       s.replaceDaemon = func(context.Context, tymux.DaemonConfig, bool) (tymux.DaemonVersionInfo, error) {
           return tymux.DaemonVersionInfo{}, errors.New("replaceDaemon not stubbed")
       }
       s.checkBinary = func(string) error { return nil }   // new: binary available by default
       return s
   }
   ```

2. Add a helper to get a service with binary unavailable:

   ```go
   func withBinaryUnavailable(s *TymuxRolloutService) *TymuxRolloutService {
       s.checkBinary = func(string) error { return errors.New("tymuxd: not found") }
       return s
   }
   ```

3. Add test cases:

   | Test | Setup | Input | Expected |
   |------|-------|-------|----------|
   | `TestSetTymuxGlobalOverride_BinaryUnavailable_Refused` | `withBinaryUnavailable` | `forceTymux=true` | `CodeFailedPrecondition`, flag NOT persisted |
   | `TestSetTymuxGlobalOverride_BinaryUnavailable_DisableAllowed` | `withBinaryUnavailable` | `forceTymux=false` | success |
   | `TestSetTymuxGlobalOverride_BinaryUnavailable_ClearAllowed` | `withBinaryUnavailable` | `forceTymux=nil` | success |
   | `TestSetTymuxSessionOverride_BinaryUnavailable_Refused` | `withBinaryUnavailable` | `forceTymux=true` | `CodeFailedPrecondition`, override NOT persisted |
   | `TestSetTymuxSessionOverride_BinaryUnavailable_ClearAllowed` | `withBinaryUnavailable` | `forceTymux=nil` | success |
   | `TestStatus_BinaryAvailable_Field_False` | `withBinaryUnavailable` | `GetTymuxRolloutStatus` | `BinaryAvailable=false` |
   | `TestStatus_BinaryAvailable_Field_True` | default (available) | `GetTymuxRolloutStatus` | `BinaryAvailable=true` |

**Complexity:** S
**Ordering:** Depends on Tasks 2–5.

---

### Task 7: `IsBinaryAvailable` unit test

**Files touched:**
- `session/tymux/binary_check_test.go` *(new file)*

**What to do:**
Add a small test for the helper function used in `checkBinaryAvailable`. Since the helper itself
lives in `adminmisc`, test it via a wrapper or by directly testing `exec.LookPath` behavior.
If the helper is promoted to `session/tymux/` package, add:

```go
func TestIsBinaryAvailable(t *testing.T) {
    t.Parallel()
    // "sh" is universally available on all supported platforms
    if err := IsBinaryAvailable("sh"); err != nil {
        t.Fatalf("expected sh to be available, got: %v", err)
    }
    if err := IsBinaryAvailable("tymuxd-does-not-exist-xyzzy"); err == nil {
        t.Fatal("expected error for nonexistent binary")
    }
}
```

If the helper stays in `adminmisc` (see Adversarial Review), the test goes in
`server/services/adminmisc/tymux_rollout_service_test.go` as a table-driven `TestCheckBinaryAvailable`.

**Complexity:** XS
**Ordering:** Independent; can run after Task 2.

---

### Task 8: UI — read `binaryAvailable`, disable controls

**Files touched:**
- `web-app/src/components/settings/TymuxRolloutPanel.tsx`

**What to do:**
1. Add `binaryAvailable` state (default `true` — optimistic, avoids flash on first load):

   ```tsx
   const [binaryAvailable, setBinaryAvailable] = useState(true);
   ```

2. Extend `applyStatus` to set it from every status response:

   ```tsx
   const applyStatus = useCallback((status: {
     rollbackRehearsalCompletedAt?: Timestamp;
     sessionOverrides: SessionOverride[];
     globalOverride?: boolean;
     daemon?: TymuxdVersionInfo;
     binaryAvailable: boolean;   // new
   }) => {
     // ... existing lines ...
     setBinaryAvailable(status.binaryAvailable);
   }, []);
   ```

3. Add a warning banner immediately above the `RolloutStatusSection`:

   ```tsx
   {!binaryAvailable && (
     <p className={styles.hint} role="alert" data-testid="tymux-binary-unavailable-warning">
       <strong>tymuxd binary not found.</strong> Install tymuxd (or build with{" "}
       <code>-tags embed_tymux</code>) before enabling tymux. The options below are
       disabled until it is available.
     </p>
   )}
   ```

4. Disable the global override enable button (in `RolloutStatusSection` or inline):  
   Pass `disabled={busy || !binaryAvailable}` to whatever button calls `onSetGlobalOverride(true)`.
   Since `RolloutStatusSection` controls that button, either (a) add a `binaryAvailable` prop to
   `RolloutStatusSection` or (b) wrap the section with `pointer-events:none` and overlay a
   disabled visual. Option (a) is cleaner.

   Add to `RolloutStatusSectionProps`:
   ```tsx
   binaryAvailable?: boolean;  // defaults to true if absent (stream-hub doesn't have this)
   ```
   Pass `binaryAvailable={binaryAvailable}` from `TymuxRolloutPanel`.
   In `RolloutStatusSection`, add `disabled={busy || (binaryAvailable === false)}` to the
   "Force on for everything" button.

5. Disable "Force tymux on for session" button:
   ```tsx
   <button
     disabled={busy || !newOverrideName.trim() || !binaryAvailable}
     onClick={addOverride}
     data-testid="tymux-add-override"
   >
     Force tymux on for session
   </button>
   ```

**Complexity:** S
**Ordering:** Depends on Task 1 (TS bindings needed for the new field).

---

### Task 9: Frontend test — binary-unavailable UI state

**Files touched:**
- `web-app/src/components/settings/TymuxRolloutPanel.test.tsx`

**What to do:**
Add a test case that mocks `getTymuxRolloutStatus` returning `binaryAvailable: false` and asserts:

1. The warning message with `data-testid="tymux-binary-unavailable-warning"` is visible.
2. The global-override enable button is disabled.
3. The "Force tymux on for session" button is disabled.
4. Mirroring an existing success-path case: when `binaryAvailable: true`, those elements are enabled.

**Complexity:** S
**Ordering:** Depends on Task 8.

---

## Ordering Summary

```
Task 1 (proto) ─────────────────────────────────────────────── Task 3 (status())
Task 2 (seam) ──┬── Task 3 ── Task 4 ── Task 5 ── Task 6     │
                └── Task 7                                     │
Task 1 ─────────────────────────────────────────── Task 8 ── Task 9
```

Critical path: **Task 1 → Task 2 → Tasks 3–5 → Task 6** (backend); **Task 1 → Task 8 → Task 9** (frontend).

---

## Adversarial Review

### A1: `tymux.TymuxdBinary()` vs `tymux.ResolveDaemonConfig().BinaryPath`

**Risk:** The guard in `SetTymuxGlobalOverride` calls `tymux.TymuxdBinary()` directly, but
`TymuxRolloutService.status()` uses `tymux.ResolveDaemonConfig().BinaryPath`. These must agree.
`ResolveDaemonConfig().BinaryPath` is set to `TymuxdBinary()` (confirmed in `daemon_config.go:66`),
so they are always identical. Using `tymux.TymuxdBinary()` in the guard is correct and cheaper
(avoids constructing a full `DaemonConfig`).

**Mitigation:** Add a code comment in the guard: `// TymuxdBinary() == ResolveDaemonConfig().BinaryPath; use directly to avoid a redundant struct allocation.`

---

### A2: Race between check and persist

**Risk:** `checkBinary` passes, then the binary is deleted before `cfg.SetTymuxGlobalOverride`
runs. The flag is persisted with an already-gone binary.

**Mitigation:** This is a TOCTOU window, but it is acceptable: the binary is a system-installed
tool, not a temporary resource. A user who removes the binary between check and persist has bigger
problems. Document in the error message that the check is best-effort.

---

### A3: Embedded binary extraction failure at check time

**Risk:** In the `embed_tymux` build, `TymuxdBinary()` calls `extractOnce.Do(extractEmbeddedTymuxd)`.
If that fails (disk full), `TymuxdBinary()` returns the bare `"tymuxd"` fallback, which is likely
not on PATH. The check would then report "binary unavailable" even though the build was intended
to include one.

**Mitigation:** This is correct behavior — if the embedded binary cannot be extracted, tymux
genuinely cannot run. The error message should mention both the PATH check and the embed build
tag so users understand both paths: `"install tymuxd or build with -tags embed_tymux"`.

---

### A4: `RolloutStatusSection` `binaryAvailable` prop breaks stream-hub panel

**Risk:** Adding `binaryAvailable` to `RolloutStatusSection` props means the stream-hub panel
(which uses the same component) must pass it too, or it will get the TypeScript default.

**Mitigation:** Make the prop optional (`binaryAvailable?: boolean`) and default to `true` inside
`RolloutStatusSection` when absent: `const available = binaryAvailable ?? true;`. This keeps
`StreamHubRolloutPanel` unchanged.

---

### A5: Tests become flaky if `tymuxd` happens to be on PATH in CI

**Risk:** `TestIsBinaryAvailable` with a hard-coded `"tymuxd"` test could unexpectedly pass or
fail depending on CI environment.

**Mitigation:** Test only with definitely-available (`"sh"`) and definitely-unavailable
(`"tymuxd-does-not-exist-xyzzy"`) binaries. Do not test with the actual `"tymuxd"` name.

---

### A6: Proto regeneration breaks existing UI tests

**Risk:** `make proto-gen` changes the TS generated types. If existing tests hard-code the response
shape and don't include `binaryAvailable`, they may fail.

**Mitigation:** Proto3 `bool` fields default to `false`. Existing test mocks that don't set
`binaryAvailable` will get `false`, which triggers the binary-unavailable UI state. Update any
existing mock responses in `TymuxRolloutPanel.test.tsx` to add `binaryAvailable: true` to avoid
test failures from the warning banner appearing unexpectedly.

---

### A7: `status()` calls `ResolveDaemonConfig()` a second time for `BinaryAvailable`

**Risk:** `status()` currently doesn't store the `DaemonConfig` locally; adding a second
`ResolveDaemonConfig()` call adds minor overhead.

**Mitigation:** Refactor `status()` to call `tymux.ResolveDaemonConfig()` once at the top and
reuse the result for both `BinaryAvailable` and any future daemon-config uses. This is a
cosmetic cleanup bundled with Task 3.
