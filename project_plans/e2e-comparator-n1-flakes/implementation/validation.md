# Validation Plan: e2e-comparator-n1-flakes

**Date**: 2026-12-12. Complexity 1: one check per requirement (criteria 0-7 in `../requirements.md`).

## Happy Path Scenario

Given a baseline `flaky` test that hard-fails once in a dispatched `build.yml` run, when the confirmation
rerun passes it, then the comparator gate exits 0.

## Requirement to check

`jest` means `cd web-app && npx jest --selectProjects e2e-dev-mode --testPathPatterns`. A `-t` filter that
matches nothing still passes, so confirm the passed count is 1. A, B and C are below.

| # | Check | Expected | Verdict it supports |
|---|---|---|---|
| 0 | `jest e2e-baseline-compare -t 'FL1:'` | FL1 passes, asserting exit **1** for one flaky hard failure | **Not met**: `compare()` still says `fail`. Intent only: the plan's task 2 cases (`jest e2e-confirm`) show the rerun gives exit 0 if it passes, 1 if it fails or is not reached; mutation-check them |
| 1 | A, `jk_should_moveAriaActiveDescendantThroughTheList` | `passed` in both projects, 3/3 runs | Met only with all 3 reports |
| 2 | A, `hardFailBanner_should_ShowRetry...` | `passed` in both projects, 3/3 runs | Met only with all 3 reports |
| 3 | `jest e2e-confirm -t 'M1:'`, then C1 | M1 passes, asserting exit **1** for a `pass` hard failure; C1 prints `0` | **Not met**: no downgrade to `warn` and no expected-diff entry with an issue URL. Passing backlog specs would not change that |
| 4 | A, `T-E2E-RPP-007` and `008` | `passed` in both projects, 3/3 runs | Met only with all 3 reports |
| 5 | C2 | `fail` for `chromium` and `chromium-dom` | **Not met**: the class is not `flaky`. `evaluateBaselineFailSpec` returns only `report` or nothing, so no `fail` finding |
| 6 | C3, after plan task 1 is committed | Exit 0, then `0` | **Not met**: no FL1b/FL1c, and FL1 still asserts exit 1 |
| 7 | B | Three successes, no `[FAIL]` line for a listed spec | **Unverified** until after merge |

### A: dispatched CI reports (criteria 1, 2, 4)

Run three times on a head with the final spec edits. Wait for each run to finish before dispatching the next:
a new dispatch cancels the one in progress. Count completed runs only; `report.json` is kept for 7 days.

```bash
gh workflow run build.yml --ref backlog/stapler-squad-e2e-ci-flake-fixes
gh run watch <run-id>
gh run download <run-id> -n e2e-bun-report -D <new empty dir>
jq -r '.. | objects | select(has("tests") and has("title"))
  | select(.title|test("jk_should_move|hardFailBanner_should_ShowRetry|RPP-00[78]"))
  | .title as $t | .tests[] | [$t, .projectName, ([.results[].status]|join(","))] | @tsv' <dir>/report.json
```

Each run must print 8 rows, each exactly `passed` (a `failed,passed` retry does not count).

### B: main runs after merge (criterion 7)

```bash
gh run list --workflow=build.yml --branch main --event push --limit 3
gh run view <run-id> --json jobs --jq '.jobs[]|select(.name=="e2e (Bun build)")|[.databaseId,.conclusion]|@tsv'
gh run view --job <job-id> --log | grep '\[FAIL\]'
```

### C: repository checks

```bash
# C1
jq '.entries|length' tests/e2e/baseline/bun-expected-diff.json
# C2
jq -r '.specs[]|select(.title|test("5K lines/sec"))|[.project,.class]|@tsv' tests/e2e/baseline/next-e2e-baseline.json
# C3
git diff --exit-code origin/main...HEAD -- scripts/e2e-baseline-compare.ts scripts/e2e-confirm.ts \
  tests/e2e/baseline/e2e-baseline-compare.test.ts
grep -cE 'FL1[bc]' tests/e2e/baseline/e2e-baseline-compare.test.ts
```

## Status at design time

Superseded for A: runs 49077241788, 49080958744 and 49085211371 passed criteria 1, 2 and 4.

- C1 printed `0`; C2 printed `fail` twice.
- FL1 and M1 passed under `bun test` on a scratch export of `origin/main`. The Jest commands have not been run
  against the restored tree.
- A: no completed run counted yet (49071377601 was in progress).

UX acceptance tests and migration test: N/A.
