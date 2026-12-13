> **Superseded.** This plans a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Requirements: e2e CI Flake Fixes (e2e-ci-flake-fixes)

## Item
Backlog item: `540275fd-b71c-4167-85dc-7f54a4e43dfc`
Title: **e2e (Bun build): non-deterministic comparator findings under N=1 CI runs**

## Problem Statement

The `e2e-bun` CI job runs Playwright once (N=1). The comparator in
`scripts/e2e-baseline-compare.ts` generalizes the gate rule from N=3 (local
procedure) to N=1, which collapses correctly for baseline-`pass` specs (any
failure = gate fail) but collapses poorly for baseline-`flaky` specs: 1/1 >=
2/3 triggers a gate failure even for the single CI run.

Additionally, several specs suffer from non-deterministic failures caused by
real bugs — registration races, timing assumptions under shared CI CPU, shared
server state, and CI-environment viewport layout differences — that make the
N=1 gate noisy regardless of comparator logic.

Across three post-#1166 CI runs (40184788547, 40188338762, 40186721634), the
remaining (non-triage-PR, non-bun-expected-diff) findings split into:
- 14 findings repeated 3/3 (already fixed or listed)
- 8 appeared in 2 of 3 runs
- 8 appeared in only 1 run

## Findings by Root Cause

### Comparator Logic Gap (1 item)
- **Flaky-class threshold at N=1**: baseline `flaky` spec that fails once (1/1)
  scores >= 2/3 and becomes a gate failure. At N=1, the comparator cannot
  distinguish a "one-off flake within tolerance" from a "persistent failure".
  Owner decision: allow one Playwright retry for `flaky`-class specs in N=1
  mode, OR lower the FLAKY_CLASS_FAIL_THRESHOLD for N=1, OR always treat N=1
  flaky failures as `warn` not `fail`.

### Source-Level Races (fix at source)
- **leader-command-bar `jk_should_moveAriaActiveDescendantThroughTheList`**
  (1/3 runs): `command-bar-item` count = 1 instead of >1. Windows (w) and
  Notifications (n) groups are always expected. The race: the Windows group
  registers from a page-level effect that fires *after* the layout-level
  `body[data-command-bar-ready="true"]` marker, so the test's `gotoHome()`
  wait does not cover all group registrations. Fix: `gotoHome()` should await
  at least 2 `command-bar-item` elements, not just the bar's ready marker.

- **terminal-resync-banner `hardFailBanner_should_ShowRetryAndReattemptConnection_When_Clicked`**
  (2/3 runs): `role="alert"` Retry button not found within 10s. The hard-fail
  path requires a non-retriable WS close code (4001/4004) injected via
  `page.routeWebSocket()`. The 10s timeout for the alert may be too tight when
  CI has shared-CPU pressure and the stall watchdog (4s) + reconnect latency
  consume most of the budget. Fix: increase the alert wait timeout, or refactor
  the test to control the stall watchdog delay rather than relying on wall
  clock.

### Shared-Server State (backlog specs)
- **backlog.spec.ts** (clear filters, filter zero state, search input) (2/3):
  Shared server accumulates sessions and backlog items from other tests,
  leaving the backlog in an unexpected state. Requires test isolation
  (per-test server or explicit state reset before affected assertions).

- **backlog-copy-link.spec.ts** (3 tests) (2/3): Same shared-server backlog
  state issue. Tracked under the separate backlog-flows issue.

### CPU / Throughput Floor
- **terminal-stress/log-flood.spec.ts `5K lines/sec`** (3/3 runs): baseline
  class `flaky`. The spec asserts `avgFrameTime < 100ms` under a throughput
  load that cannot be guaranteed on shared CI runners. This is an inherently
  environment-dependent assertion that the baseline already classified as
  `flaky`. At N=1 this triggers a gate failure via the 1/1 >= 2/3 rule.

### CI Viewport Layout Difference
- **repo-path-picker-parity.spec.ts T-E2E-RPP-007/008** (3/3 runs):
  `dropdown bottom 801 > modal bottom 759` at 390x844 viewport. Passes locally
  in a Bun build; fails in CI-only environment. The dropdown clipping geometry
  check fails only under CI, suggesting a font-metric or rendering-engine
  difference between local and CI Playwright browsers.

### Single-Run Failures (1/3; monitor, may be transient)
- session-completion-summary.spec.ts (1/3): `summary-markdown-body` not visible
- backlog-send-back-feedback.spec.ts (1/3)
- backlog-detail-live-updates.spec.ts (1/3)
- ci-status-badge.spec.ts (1/3)
- toast-stack.spec.ts (1/3)
- terminal-stress/large-payload.spec.ts (1/3)
- backlog-pipeline-mode.spec.ts (1/3)

## Acceptance Criteria

1. **AC-1 (Comparator)**: baseline `flaky` specs that fail in a single N=1 CI
   run produce a `warn` finding, not a `fail` finding, unless they also
   hard-fail (no successful retry at all). The gate does not block on a
   one-off flaky failure at N=1.

2. **AC-2 (leader-command-bar registration race)**: `gotoHome()` waits for
   at least 2 `command-bar-item` elements before proceeding; the
   `jk_should_moveAriaActiveDescendantThroughTheList` test passes reliably in
   CI (0/3 CI reruns fail after the fix).

3. **AC-3 (terminal-resync hard-fail timeout)**: The
   `hardFailBanner_should_ShowRetryAndReattemptConnection_When_Clicked` test
   no longer times out in 2/3 CI runs; either the alert wait timeout is raised
   or the stall-watchdog timing is test-controllable.

4. **AC-4 (backlog shared-server isolation)**: The backlog.spec.ts and
   backlog-copy-link.spec.ts tests that failed due to shared server state are
   either isolated (own server or explicit reset) or moved to the
   backlog-flows tracking issue with an `expectedDiff` entry.

5. **AC-5 (repo-path-picker CI geometry)**: T-E2E-RPP-007/008 either pass
   reliably in CI (dropdown clipping fix applied) or are added to
   `bun-expected-diff.json` with a linked tracking issue.

6. **AC-6 (throughput baseline class)**: The `5K lines/sec` log-flood test's
   baseline class remains `flaky` in `next-e2e-baseline.json`, and the
   comparator does not gate-fail on a single N=1 failure of a `flaky`-class
   spec (covered by AC-1).

7. **AC-7 (comparator unit tests)**: `tests/e2e/baseline/e2e-baseline-compare.test.ts`
   includes at least one test case covering the N=1 / `flaky`-class `warn`
   behavior introduced by AC-1.

8. **AC-8 (CI green)**: The `e2e-bun` CI job passes on 3 consecutive main-branch
   runs after the fix is merged, with zero `fail`-severity comparator findings
   for the specs listed in this item.

## Out of Scope

- Fixing the 1/3-only single-run failures (monitor for recurrence, not in
  scope unless they hit 2/3).
- Moving to multi-run CI (N>1) — owner decision; comparator fix above is
  sufficient without it.
- Backlog-flows tracking-issue work (covered under its own item).
