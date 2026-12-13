> **Superseded.** This plans a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Validation: e2e CI Flake Fixes (e2e-ci-flake-fixes)

## AC Coverage Check

| AC | Covered by | Gap? |
|---|---|---|
| AC-1: flaky N=1 → `warn` not `fail` | Task 1 (`evaluateBaselineFlakySpec` guard) | None — fix surface is precise, change is minimal |
| AC-2: leader-command-bar race | Task 3 (`gotoHome()`) | **Partial** — see Gap-1 below |
| AC-3: terminal-resync hard-fail timeout | Task 4 (raise to 15000ms + 12000ms) | None |
| AC-4: backlog shared-server isolation | Task 7 (deferred / `bun-expected-diff`) | **Conditional** — see Gap-2 below |
| AC-5: repo-path-picker CI geometry | Task 5 (CSS fix or `bun-expected-diff`) | **Conditional** — see Gap-3 below |
| AC-6: log-flood covered by comparator fix | Task 6 (verify-only) | None — depends on Task 1 landing first |
| AC-7: comparator unit tests (N=1 flaky warn) | Task 2 (FL1 update + FL1b/FL1c new) | None |
| AC-8: CI green 3 consecutive main runs | All tasks merged | Verification-only; no implementation gap |

---

## Gaps

### Gap-1 (AC-2): `gotoHome()` open/close approach is fragile (Risk 3)

The plan's Task 3 proposes opening and closing the command bar inside `gotoHome()` to confirm group registration. The adversarial review flags this correctly: `esc_should_closeBarAndReturnFocusToPreviousElement` pre-focuses a link before calling `gotoHome()`, and an internal open/close would corrupt that focus state, breaking the test.

**Required before merge:** The implementer must choose one of:
- Expose a `data-command-bar-groups="N"` attribute on `<body>` (or the bar element), set by the same `useEffect` chain, so `gotoHome()` can `waitForFunction` on `document.body.dataset.commandBarGroups >= 2` without opening the bar.
- Use `page.waitForFunction(() => document.querySelectorAll('[data-testid="command-bar-item"]').length >= 2)` after the bar is opened by the _test_ (not `gotoHome()`), and restructure `jk_should_moveAriaActiveDescendantThroughTheList` to open the bar itself, then wait for count >= 2 before the navigation assertions.

The plan's current Task 3 code sample uses the bar-open approach; it must be revised before implementation begins.

### Gap-2 (AC-4): Backlog deferred path requires a real issue URL

Task 7 says "add entries to `bun-expected-diff.json` referencing the backlog-flows issue URL." The comparator's `validateExpectedDiffEntries` rejects any entry without a valid `https://` URL (gate failure). If the backlog-flows tracking issue does not yet exist in GitHub, the escape hatch cannot be committed without creating the issue first.

**Blocker for Task 7:** Create the GitHub tracking issue before writing the `bun-expected-diff.json` entry. The plan does not include a step for this.

### Gap-3 (AC-5): Repo-path-picker CSS investigation is unbounded

Task 5 lists three fix options (A, B, C) with 2h or 30min estimates. The 2h estimate covers investigation + fix but does not bound the investigation if the CSS root cause is deeper than expected. The adversarial review notes the fix must not break T-E2E-RPP-001 through 006.

**Recommended:** Cap investigation at 1h. If the CSS root cause is not clear within that window, fall back to option C (bun-expected-diff escape hatch) using a newly created tracking issue URL. Add this decision rule explicitly to the task.

---

## Risks from Adversarial Review — Verdict

| Risk | Severity | Verdict |
|---|---|---|
| Risk 1: FL1 semantics change may mask real regressions | Low | Acceptable — matches existing `pass`-class N=1 behavior; local 3-run still provides N=3 gate. Add code comment. |
| Risk 2: FL1b fixture construction | Low | Resolved in plan — use inline `compare()` call with two bun reports, no new JSON fixtures needed. |
| Risk 3: `gotoHome()` open/close breaks focus tests | **Medium** | **Must be resolved** before Task 3 implementation — see Gap-1. |
| Risk 4: Terminal-resync timeout increase masks slow server | Low | Acceptable — CI step budget is 10 min; note in comment. |
| Risk 5: Repo-path-picker CSS fix affects other viewports | Medium | Acceptable if fix is viewport-scoped. T-E2E-RPP-001–006 must remain green; include in task checklist. |
| Risk 6: `bun-expected-diff` escape hatch needs issue URL | **Medium** | **Must be resolved** before Tasks 5 or 7 add any new entries — see Gap-2. |

---

## Task Ordering Verification

The plan orders tasks 1 → 2 → (3,4 parallel) → 5 → 6 → 7:

- **Task 1 before Task 2**: Required — the unit test update (Task 2) validates the logic from Task 1; correct order. ✓
- **Tasks 3 and 4 independent**: Confirmed — both are test-only changes in different spec files; no shared state. ✓
- **Task 6 after Task 1**: Correct — verification of log-flood coverage requires Task 1 to be in the baseline. ✓
- **Task 7 last**: Correct — only needed if comparator fix (Task 1) does not downgrade the backlog findings to `warn`. ✓
- **Task 5 after Tasks 1-4**: Reasonable — repo-path-picker is the most uncertain work; it should not block the other fixes. ✓

No ordering conflicts found.

---

## Completeness Check

All eight ACs map to at least one task. No AC is left without a plan task. The single-run-only failures (session-completion-summary, backlog-send-back-feedback, backlog-detail-live-updates, ci-status-badge, toast-stack, terminal-stress/large-payload, backlog-pipeline-mode) are correctly out of scope per requirements.

**Total estimated effort:** Task 1 (1h) + Task 2 (1h) + Task 3 (1h) + Task 4 (30min) + Task 5 (30min–2h) + Task 6 (15min) + Task 7 (30min if needed) = **4.75h–6.25h** excluding blockers (issue URL creation, CSS investigation cap).

---

## Pre-implementation Checklist

Before writing any code:

1. ☐ Decide on the `gotoHome()` registration-wait approach (data attribute vs waitForFunction) — resolves Gap-1 / Risk 3.
2. ☐ Confirm the backlog-flows GitHub tracking issue URL exists — resolves Gap-2 / Risk 6 for Task 7 (and Task 5 fallback).
3. ☐ Verify `next-e2e-baseline.json` classification for `terminal-stress/log-flood.spec.ts :: should handle 5K lines/sec log flood` is `flaky` — gate for Task 6's no-op claim.
4. ☐ Confirm FL1b can use the inline `compare()` helper (no new JSON fixture files) — resolves Risk 2.
