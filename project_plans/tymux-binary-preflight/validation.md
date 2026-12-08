# Validation: tymux-binary-preflight

Validating plan.md against requirements.md, research.md, and key source files.

---

## Q1 — AC Coverage

| AC | Text (abbreviated) | Covered by | Rating |
|----|---------------------|------------|--------|
| AC1 | `SetTymuxGlobalOverride(true)` → `FAILED_PRECONDITION`, no persist | Task 4 | **PASS** |
| AC2 | `SetTymuxSessionOverride(true)` → `FAILED_PRECONDITION`, no persist | Task 5 | **PASS** |
| AC3 | `binary_available` in every `TymuxRolloutStatus` response | Tasks 1 + 3 | **PASS** |
| AC4 | UI enable controls disabled + message when `binary_available=false` | Task 8 | **PASS** |
| AC5 | Backend tests use injection seam; check is injectable | Tasks 6 + 7 | **PASS** |
| AC6 | Embedded build check always passes | Adversarial Review A3 only; no test task | **NOTE** (see below) |
| AC7 | Disabling/clearing overrides unaffected | Tasks 4 + 5 (guard fires only on `forceTymux == true`) | **PASS** |

**AC6 note**: The embedded-build case is documented in Adversarial A3 but not tested. No new test task covers it. This is acceptable for a preflight check (the embedded path's behaviour is determined by `exec.LookPath`'s handling of absolute paths — Q2 below confirms it works), but AC6 says "passes" implies a verifiable check. Recommend adding one sub-task in Task 6 or 7 to test with an absolute path that exists on disk (e.g. `os.Executable()` or `/bin/sh`) to exercise the absolute-path branch.

---

## Q2 — Edge case: embedded build

**PASS.**

Verified `binary_embedded.go`: `TymuxdBinary()` returns either `$TYMUXD_BIN` (if set), the absolute extracted cache path (on success), or the bare `"tymuxd"` fallback (on extraction failure). The plan's `checkBinaryAvailable` uses `exec.LookPath(path)`:

- Absolute path (normal embedded case): `exec.LookPath` calls `os.Stat` and returns the path itself if executable — the check passes correctly.
- Extraction failure fallback to bare `"tymuxd"`: check correctly reports unavailable if `tymuxd` is not on PATH. This is correct — if extraction failed the binary genuinely cannot run.

The plan handles both cases correctly without special-casing.

---

## Q3 — Edge case: `TYMUXD_BIN` absolute path

**PASS.**

`TymuxdBinary()` returns `$TYMUXD_BIN` verbatim when set. If that value is an absolute path, `exec.LookPath` on Go handles it by calling `os.Stat` on the absolute path (not a PATH search). The plan's `checkBinaryAvailable` using `exec.LookPath` correctly handles this case. Research section 2 also explicitly confirms this. No special-casing needed.

---

## Q4 — Race condition (TOCTOU)

**PASS.**

The plan acknowledges this explicitly in Adversarial Review A2 and correctly declares it out of scope: the binary is a system-installed tool, not a volatile resource, and the TOCTOU window is narrow. The error message notes the check is best-effort. No plan change needed.

---

## Q5 — Proto field 6 not taken

**PASS.**

Verified `proto/session/v1/tymux_rollout.proto`: `TymuxRolloutStatus` currently uses fields 1–5 (`global_env_var_set`, `rollback_rehearsal_completed_at`, `session_overrides`, `global_override`, `daemon`). Field 6 is free. Plan's `bool binary_available = 6` has no conflict.

---

## Q6 — Gazelle requirement for new `.go` files

**NOTE** — plan should call this out explicitly.

Task 7 creates `session/tymux/binary_check_test.go` (a new file) **if** the helper is promoted to the `session/tymux` package. CLAUDE.md requires `make gazelle` after adding or removing any `.go` file. The plan does not mention `make gazelle` anywhere.

If the helper stays in `adminmisc` (the other option Task 7 describes), no new file is added in `session/tymux/` and no `make gazelle` is needed there. But if `binary_check_test.go` is created in `session/tymux/`, the BUILD.bazel must be regenerated.

**Required change**: Add a note to Task 7 — "If placing the test in `session/tymux/`, run `make gazelle` after creating the file." Also add `make gazelle` to the final integration checklist if one is implied.

---

## Q7 — UI prop flow: `RolloutStatusSection` vs `TymuxRolloutPanel`

**PASS.**

Verified `RolloutStatusSection.tsx`: the "Force on for everything" button is **inside** `RolloutStatusSection`, not in `TymuxRolloutPanel`. The current `disabled={busy || globalOverride === true}` condition is defined there. To guard it with `binaryAvailable`, it must be passed as a prop to `RolloutStatusSection`.

The plan correctly identifies this in Task 8, step 4: add `binaryAvailable?: boolean` to `RolloutStatusSectionProps` (defaulting to `true` to keep `StreamHubRolloutPanel` unchanged), and pass `binaryAvailable={binaryAvailable}` from `TymuxRolloutPanel`. This is the right place and the right approach.

---

## Q8 — Scope creep check

**PASS — no unwarranted scope creep.**

The plan covers exactly what the requirements ask. `ReplaceTymuxd` is correctly excluded (Adversarial A2 reasoning is sound: it fails at exec time, not at a deferred session-creation time). `CompleteTymuxRollbackRehearsal` correctly excluded (historical record only). The optional note in A6 about existing test mocks needing `binaryAvailable: true` is a correctness fix for existing tests, not scope creep.

---

## Required Changes to plan.md

1. **Task 7** — Add: "If the test file is placed in `session/tymux/`, run `make gazelle` after creating it; the new file needs to appear in the package's `BUILD.bazel`."

2. **Task 6 or 7** — Add a sub-task or test case covering AC6: verify `checkBinaryAvailable` passes for an absolute path to a file that exists on disk (e.g. `os.Executable()` result or `/bin/sh`), confirming the absolute-path branch works without PATH lookup.

3. **Adversarial A6 / Task 9** — Add a named sub-task: "Update existing `TymuxRolloutPanel.test.tsx` mock responses to include `binaryAvailable: true` so they don't unintentionally trigger the binary-unavailable warning banner after the proto field is added."

---

## Final Verdict

**APPROVED WITH NOTES**

The plan is sound, well-structured, and covers all acceptance criteria. The three notes above are low-risk cleanup items; none blocks implementation. Recommend addressing note 3 (existing test mock updates) explicitly as a named step in Task 9 to avoid a silent test-failure surprise after `make proto-gen` runs.
