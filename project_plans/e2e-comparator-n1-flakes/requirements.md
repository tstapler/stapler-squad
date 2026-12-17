# Requirements: e2e comparator N=1 flakes

Backlog item 540275fd-b71c-4167-85dc-7f54a4e43dfc, GitHub issue
[#1187](https://github.com/tstapler/stapler-squad/issues/1187).

Complexity: 1

## Problem

At one Bun run (CI), the comparator fails a baseline `pass` or `flaky` spec whose last attempt fails
(1/1 >= 2/3). A baseline `pass` spec that fails and then passes on retry only warns. Non-deterministic failures therefore turn builds red.

## Acceptance criteria (0-based, as tracked)

0. A baseline `flaky` spec failing in one N=1 run produces `warn`, not `fail`, from
   `evaluateBaselineFlakySpec`; the gate does not block on it.
1. `gotoHome()` in `leader-command-bar.spec.ts` waits for at least 2 `command-bar-item`s;
   `jk_should_moveAriaActiveDescendantThroughTheList` passes in 3/3 CI reruns.
2. `hardFailBanner_should_ShowRetryAndReattemptConnection_When_Clicked` no longer times out in CI
   (alert timeout >= 15s, or test-controllable stall-watchdog timing).
3. `backlog.spec.ts` and `backlog-copy-link.spec.ts` findings are downgraded to `warn` by the comparator
   fix, or listed in `bun-expected-diff.json` with a GitHub issue URL for the backlog-flows issue.
4. T-E2E-RPP-007/008 pass in CI after a dropdown max-height/overflow fix, or are listed in
   `bun-expected-diff.json` with an `https://` issue URL.
5. `5K lines/sec` keeps baseline class `flaky` and produces no `fail` finding in CI.
6. `e2e-baseline-compare.test.ts` gains a test (FL1b/FL1c) for the N=1 flaky `warn` case, and FL1
   asserts `warn`/exit 0.
7. `e2e-bun` passes on 3 consecutive main runs after merge, with no `fail` finding for the listed specs.

## Constraints

- The comparator must still be able to fail a `flaky` test that fails reproducibly.
- One Playwright-level retry for baseline `pass` specs is an owner decision; not made here.
- The PR is opened as a draft and includes `Fixes https://github.com/tstapler/stapler-squad/issues/1187`.

## Out of scope

Red specs that the issue does not list.

## Current state (2026-12-13, supersedes "not owner-approved" below)

A work session recorded the owner's answer in session chat at 2026-12-13T10:19Z: leave the comparator
unchanged and waive criteria 0, 3, 5 and 6; criterion 7 is checked after merge. The backlog checklist
does not show it: `request_owner_action` returns `PERMISSION_DENIED`, again in this session.

| # | Recorded as | Why |
|---|---|---|
| 0, 6 | fail | Declined by that decision, not impossible |
| 1, 2, 4 | pass | CI runs 49077241788, 49080958744, 49085211371 |
| 3 | fail | A passing test listed in `bun-expected-diff.json` fails the gate, and the comparator is unchanged |
| 5 | fail | Baseline class is `fail`, not `flaky` |
| 7 | not_met | Needs main runs after merge |

Also open: PR [#2041](https://github.com/tstapler/stapler-squad/pull/2041)'s Bazel `e2e` check fails 4
ghostty tests in `terminal-selection-popover.spec.ts`. They also fail on `main` (runs 49077247719,
49071362072), so the spec is in scope here only to make that check pass.

## Decision on criterion 0 (made by an agent 2026-12-12, no owner present; not owner-approved)

The owner asked that this be recorded and decided on the evidence rather than asked again.

| Option | Effect on the CI gate | Criteria 0 and 6 |
|---|---|---|
| **A (recommended, chosen): drop the comparator change** | Same as `main` | Not met as written; the intent of 0 is covered by the rerun |
| B: keep flaky failures selectable, `warn` only before the rerun | Same as `main`: `select` already picks every `fail` finding | Met in `compare()` only, by code with no effect in CI |
| C: keep the branch behaviour (`warn` unless the rerun reproduces) | Turns green when select, rerun or merge errors, or the budget runs out | Met as written; breaks the first constraint above |

To reverse the choice, restore `scripts/e2e-*.ts` and their tests from commit `e349b3c81`.

## Each criterion against the rerun (`origin/main` scripts)

The rerun covers only hard failures or tests with no result, at most 40, and only those it reaches. A
test with attempts `passed,failed` gates and is not rerun. Rows 1, 2 and 4 have since passed first time
in CI runs 49077241788, 49080958744 and 49085211371.

`selectCandidates` picks each `fail` finding that hard-failed or has no result. `mergeConfirmation`
swaps in the rerun results and keeps the original failure for a test it did not rerun. `compare()` then
decides. Classes come from `next-e2e-baseline.json`.

| # | Specs' class | What the rerun already does | Disposition |
|---|---|---|---|
| 0 | any `flaky` | A one-off that passes the rerun leaves no finding; `evaluateBaselineFlakySpec` still says `fail` before it | Covered, not met as written |
| 1 | `pass` | Clears a one-off | Spec fix on branch; needs 3 CI reports |
| 2 | chromium `flaky`, chromium-dom `pass` | Clears a one-off | Timeout raised on branch; needs CI reports |
| 3 | `pass`, `skipped` | `compare()` never downgrades a `pass` hard failure; `bun-expected-diff.json` has no entries | Cannot be met as written |
| 4 | `pass` | Not needed if they pass | Needs CI reports |
| 5 | `fail` since `877be1f49` | `evaluateBaselineFailSpec` never returns `fail` | Premise stale: not `flaky` |
| 6 | n/a | n/a | Not met under option A |
| 7 | n/a | n/a | Only checkable after merge |
