# Requirements: e2e comparator N=1 flakes

Backlog item 540275fd-b71c-4167-85dc-7f54a4e43dfc, GitHub issue
[#1187](https://github.com/tstapler/stapler-squad/issues/1187).

Complexity: 1

## Problem

At one Bun run (CI), the comparator fails a baseline `pass` spec that fails or retries once, and a
baseline `flaky` spec that fails once (1/1 >= 2/3). Non-deterministic failures therefore turn builds red.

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
