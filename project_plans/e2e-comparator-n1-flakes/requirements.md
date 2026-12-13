# Requirements: e2e comparator N=1 flakes

Backlog item 540275fd-b71c-4167-85dc-7f54a4e43dfc, GitHub issue
[#1187](https://github.com/tstapler/stapler-squad/issues/1187).

Complexity: 1

## Problem

The single-run Bun e2e gate turned non-deterministic test failures into red builds.

## State on 2026-12-12 (differs from the issue)

- A one-worker confirmation rerun (`scripts/e2e-confirm.ts`, #1382) now absorbs most load flakes.
- None of the specs the issue lists produced a `fail` finding in the last 28 `Build` runs on main
  (job logs of `e2e (Bun build)`, runs 48237090508..49035881386).
- `5K lines/sec` is baseline `fail` since #1241, not `flaky`.
- That rerun already covers `flaky` tests (the `fail` finding carries `project`), so a one-off flaky
  failure does not block today. Criterion 0 still asks for `warn`; a bare `warn` would never be rerun
  and no `flaky` test could gate again. (An earlier draft of this file wrongly said `project` was missing.)

## Acceptance criteria (0-based, as tracked)

0. A baseline `flaky` spec failing in one N=1 run is `warn`, not `fail`.
1. `gotoHome()` waits for >= 2 `command-bar-item`s; the j/k test passes 3/3.
2. `hardFailBanner_...` stops timing out (alert timeout >= 15s, or controllable timing).
3. backlog / backlog-copy-link findings resolved, or listed in `bun-expected-diff.json`.
4. T-E2E-RPP-007/008 pass in CI, or are listed with an issue URL.
5. `5K lines/sec` retains class `flaky` and yields no `fail` (premise is stale; owner asked).
6. Comparator tests cover the N=1 flaky `warn` case; FL1 asserts `warn`/exit 0.
7. Three consecutive green main runs after merge (post-merge; owner asked).

## Out of scope

The red specs on current main (`workspace-auto-layout`, `terminal-selection-popover`,
`remote-command`, `diff-viewer-rich`), which the issue does not list.
