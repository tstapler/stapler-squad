# Implementation Plan: e2e-comparator-n1-flakes

**Feature**: Stop the comparator change from passing unverified flaky failures, and record what each acceptance criterion can and cannot show.
**Date**: 2026-12-12
**Status**: Ready for implementation
**ADRs**: None

`validation.md` and `adversarial-review.md` in this folder belong to an earlier attempt and do not describe this plan.

---

## The defect

The branch downgrades a single-run baseline-`flaky` failure to `warn` unless `e2e-confirm.ts merge` annotates it as reproduced. The select and rerun steps are `continue-on-error` (`.github/workflows/build.yml:699,710`), so a select or merge error, a rerun with no report, or a spent budget leaves a real failure as `warn` and `main` goes green. `origin/main` is red in those cases (`research/pitfalls.md`, probes A, B, D, E, G).

## Design

Strict is the default. `compare()` takes `provisional?: boolean`, and only `e2e-confirm.ts select` sets it.

| Caller | Single-run `flaky` failure |
|---|---|
| `select` (`provisional: true`) | `warn` with `rerunToGate`, so it is selected for the rerun |
| Gate step CLI, and every other caller | `fail`, as on `origin/main` |

**CI's final verdicts then equal `origin/main`'s.** A rerun that clears a test folds passing results into the report, which `main` already does. Anything still failing gates. `select` picks the same tests as `main`. The `provisional` mode has no CI-visible effect; it exists so that criteria 0 and 6 hold as worded.

No `build.yml` change and no new CLI flag.

## Domain Glossary

N/A (no new types).

## Pattern Decisions

| Component | Chosen | Alternative rejected | Reason |
|---|---|---|---|
| Gate mode | Optional boolean, strict by default | `--final` flag, lenient by default, passed by the gate step | Same CI result, but a dropped flag or a new caller fails open, which is the defect being fixed. Cost of the choice: criteria 0 and 6 are shown in provisional mode, not at the CLI default. |
| Confirmation signal | The merged report's results | `confirmed-in-rerun` annotation, `keepAllGating`, `Candidate.warnOnly` | Absence of the annotation meant "do not gate", so every error path opened the gate. |
| Unconfirmed failures | Gate them | Patch each open path (annotate `not-rerun`, select all attempt shapes, fail closed with no selection) | Same outcome with more paths to get wrong. |
| Criterion 0 | Keep a small comparator diff | Return `scripts/` to `origin/main` | Smallest and equally safe, but criteria 0 and 6 then fail as written. Owner may still choose it. |

Playwright `failOnFlakyTests` and SaaS flaky services: rejected in `research/build-vs-buy.md`.

## Tech Debt Disposition

None identified (no `research/architecture.md`; the change removes code).

## Migration Plan

N/A.

## Observability Plan

N/A.

## Risk Control

N/A (revert the commit).

## Unresolved Questions

None blocks implementation. The owner decides these before the item closes:

- [ ] Criterion 0: accept "met in `compare()`, CI gate unchanged", or revert `scripts/` and the two comparator test files to `origin/main`.
- [ ] Criteria 3 and 5: reword or close as not met (see Dispositions).
- [ ] `Fixes #1187` (required by `requirements.md`) auto-closes the issue on merge while 3 and 5 are unmet and 7 is unverified. Keep it, or use `Refs`.

## Dependency Visualization

```
1.1.1a (gate fix) --> 1.1.1b (tests) --> 2.1.1a (CI evidence) --> 2.1.1b (PR + per-criterion report)
```

---

## Phase 1: Close the fail-open

### Epic 1.1: Gate
**Goal**: an unverified failure gates exactly as on `main`.

#### Story 1.1.1: Strict by default
**As a** maintainer, **I want** only a passing rerun to clear a flaky failure, **so that** a broken rerun cannot turn `main` green.
**Acceptance Criteria**: criteria 0 and 6 below; `grep -rn provisional scripts .github` shows no setter other than `cmdSelect`.

##### Task 1.1.1a: Replace the annotation scheme (XS)
- `scripts/e2e-baseline-compare.ts`: add `provisional?: boolean` to `CompareInput` and `GateContext`; make the new `warn` branch `ctx.provisional && n < MIN_RUNS_FOR_FLAKY_ESCALATION`; keep `Finding.rerunToGate`. Delete `CONFIRMED_ANNOTATION`, `TestRun`, `confirmed`, `confirmedInRerun`. Correct the comments that describe the confirmation annotation.
- `scripts/e2e-confirm.ts`: return to `origin/main`, then apply only: select `f.severity === "fail" || f.rerunToGate`; pass `provisional: true` in `cmdSelect`; header comment.

##### Task 1.1.1b: Tests (S)
- `tests/e2e/baseline/e2e-baseline-compare.test.ts`: FL1 (`provisional`, `warn`, exit 0), FL1b (`provisional`, 2 of 2 fails, exit 1), FL1c (`provisional`, one run, no Next, serial sibling not failed), FL1d (default, same input as FL1, exit 1).
- `tests/e2e/baseline/e2e-confirm.test.ts`: FC1 (`warn` and selected), FC2 (rerun passes: exit 0; fails: exit 1), FC3 (rerun never reached: exit 1), FC4 (attempts `[passed, failed]` and `[skipped, failed]` are not selected: exit 1). Drop the `keepAllGating` and summary-split tests.
- Mutation check, then restore: removing `ctx.provisional &&` fails FL1d and FC3; removing `|| f.rerunToGate` fails FC1.
- Run `cd web-app && bunx jest --selectProjects e2e-dev-mode --no-coverage --testPathPatterns='tests/e2e/baseline/e2e-(baseline-compare|confirm)'`.

The `leader-command-bar.spec.ts`, `terminal-resync-banner.spec.ts` and `TerminalOutput.tsx` (test id) edits are already on the branch and need no further change.

## Phase 2: Evidence

### Epic 2.1: CI proof
**Goal**: each criterion is reported from a CI result, not from the code.

#### Story 2.1.1: Collect and report
**As the** owner, **I want** per-criterion evidence, **so that** nothing unproven is marked passed.
**Acceptance Criteria**: criteria 1, 2, 4 and 5 below, each with a run URL.

What each run type shows:

| Run | Shards | Comparator and rerun | Baseline-`fail` tests (5K) |
|---|---|---|---|
| PR | full suite for this diff (`select-specs.ts` returns `all`) | skipped | skipped |
| `workflow_dispatch` on the branch | full suite | run | run |

A green PR `e2e-bun` check therefore proves only that the shards completed. Read `report.json` from the `e2e-bun-report` artifact.

##### Task 2.1.1a: Dispatch and read reports (XS)
- After pushing: `gh workflow run build.yml --repo tstapler/stapler-squad --ref backlog/stapler-squad-e2e-ci-flake-fixes`, three times, one after another (a newer queued run can displace a pending one).
- One report exists. Run [49071367636](https://github.com/tstapler/stapler-squad/actions/runs/49071367636) (head `b77759539`, same spec files and web source as `369a787b1`; run ended `cancelled`, but all 5 shards succeeded and `e2e-bun-report` uploaded) shows, in both Chromium projects, `passed` for the command-bar test, the hardFail test, RPP-007 and RPP-008. 5K is `failed,failed` in `chromium` and `passed` in `chromium-dom`. Its comparator verdict does not count (old gate code). Run 49071377601 (same head) was still queued.
- For each downloaded report:
  ```
  REPORT=/abs/path/report.json bun -e 'import {collectAttempts} from "./scripts/e2e-baseline-compare.ts"; for (const [k,v] of collectAttempts(await Bun.file(process.env.REPORT).json())) if (/jk_should_move|hardFailBanner_should_ShowRetry|RPP-00[78]|5K lines/.test(k)) console.log(k, "=>", v.attempts.map(a=>a.status).join(","))'
  ```

##### Task 2.1.1b: PR and criterion report (XS)
- Open a draft PR with `Fixes https://github.com/tstapler/stapler-squad/issues/1187`. State that CI verdicts are unchanged from `main`.
- Report each criterion as in Dispositions. Do not report 3, 5 or 7 as passed.

---

## Acceptance criteria: examples and dispositions

| # | Disposition | Still needed |
|---|---|---|
| 0 | **Partly met.** `evaluateBaselineFlakySpec` returns `warn` in provisional mode. The CI gate still blocks unless the rerun clears the test, on purpose. | Jest run; owner acceptance |
| 1 | 1 of 3 runs seen, **not yet met** | 2 more CI reports, both Chromium projects, `passed` only |
| 2 | Timeout part met (15s alert, 60s test). "No longer times out": 1 clean report, **weak** | 2 more reports, both projects, `passed` only |
| 3 | **Cannot be met as written** | Owner rewording |
| 4 | **Passes in 1 report, stated means not done.** No fix and no entry | Owner acceptance |
| 5 | **Premise is stale.** Only "no `fail` finding" holds | Owner rewording |
| 6 | Met once Task 1.1.1b lands | Jest run |
| 7 | **Post-merge only** | 3 `main` push runs |

**0.** *Given* a `Baseline` row `a.spec.ts / chromium / t` of class `flaky` and one report with attempts `failed, failed`, *when* `compare({ provisional: true, ... })` runs, *then* the finding is `warn` with `rerunToGate` and `exitCode` is 0; without `provisional` it is `fail` and `exitCode` is 1.

**1.** *Given* `jk_should_moveAriaActiveDescendantThroughTheList` (class `pass`), *when* three CI runs execute it, *then* each report shows `passed` in `chromium` and `chromium-dom`. No failure appeared in 20 `main` runs, so there is no reproduced baseline and 3 of 3 is weak evidence. The test now works around a product bug: an open command bar does not re-render on a late registration.

**2.** *Given* `hardFailBanner_should_ShowRetryAndReattemptConnection_When_Clicked`, *when* CI runs it, *then* each project shows `passed`. It failed or retried in 3 of the 20 `main` runs, so three clean runs would occur about 61% of the time with no fix (0.85^3, assuming independent runs). Cite the count of clean reports, not "fixed". A pane that hard-fails before its first message still shows no Retry button (product follow-up).

**3.** *Given* `backlog.spec.ts` (40 `pass`, 2 `skipped`) and `backlog-copy-link.spec.ts` (8 `pass`, 4 `skipped`), *when* the comparator runs, *then* nothing is downgraded, because neither has a `flaky` row. There is nothing to list either: an entry for a test that passes cleanly fails the gate ("the list may only shrink"). One related flake exists: `backlog-group-by-repository` (`chromium-dom`) hard-failed and passed on rerun in 9 of the 20 runs. The rerun handles it, not this change; file it as a follow-up.

**4.** *Given* T-E2E-RPP-007 and 008, class `pass` (not `skipped`) in both projects, with no `test.skip` in the spec, *when* CI runs them, *then* each shows `passed`. Because the class is `pass`, a failure, retry or skip would produce a finding, so the absence of findings in 20 runs is meaningful. No dropdown fix was made and no entry added; adding one for a passing test would fail the gate.

**5.** *Given* `should handle 5K lines/sec log flood`, class `fail` in both projects since `877be1f49`, *when* the comparator runs, *then* no `fail` finding is possible, since `fail` rows are excluded from the gate. "Keeps class `flaky`" is false. Re-recording the baseline is out of scope.

**6.** *Given* the comparator test file, *when* Jest runs it, *then* FL1 asserts `warn` and exit 0 (provisional), and FL1b and FL1c exist.

**7.** *Given* the merged PR, *when* three consecutive `main` pushes run `e2e-bun`, *then* all pass with no `fail` finding for the listed specs. 13 of the last 20 examined `main` runs were red from specs outside the issue, so this may fail for unrelated reasons.

Run counts for `main` come from `research/pitfalls.md` section 2 (job logs only).

---

## Effort estimate

| Story | Tasks | Class | Est. raw tokens | Output share | Est. CU | Wall-clock blocker |
|---|---|---|---|---|---|---|
| 1.1.1 | a, b | XS + S | 70k | 12% | 104k | none |
| 2.1.1 | a, b | XS | 30k | 8% | 40k | 3 serial CI runs; 3 post-merge `main` runs |

- Sum 144k CU; with verification x1.75, about 250k CU (Small).
- Critical path: 2 agent waves (1.1.1, then 2.1.1).
- Overrun checkpoint: 315k CU.
- Wall-clock blockers: dispatch runs (CI queue); criteria decisions and PR review (owner); criterion 7 (merge, owner).
- Bands and weights INFERRED; recalibrate after the first implementer run.
