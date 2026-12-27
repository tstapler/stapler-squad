> **Superseded.** This analyzes a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Pitfalls

Source: branch at `433fde193`; `build.yml` logs on `main` (read-only `gh`); probes of `compare`, `selectCandidates` and `mergeConfirmation` run with `bun` against both the branch and `origin/main` copies. No Playwright or servers were run. `bun test` on the two comparator test files: 56 pass, 0 fail.

## 1. Comparator change: defects

**The change only alters outcomes where the failure was never verified.** `main` already reruns `fail` findings, and a passing rerun already turns a flaky test green (probe F: exit 0 on both). What the branch changes is that unverified failures now pass.

Probe results (baseline `flaky` test `t`, one Bun report):

| Probe | Case | `origin/main` | branch |
|---|---|---|---|
| A | reproducible failure, rerun produced no report (harness crash, global-setup error, budget spent) | exit 1 | **exit 0, warn** |
| B | `select` or `merge` never ran | exit 1 | **exit 0, warn** |
| C | serial: flaky root passes rerun, `pass` sibling was skipped | exit 1 (`fail:s`) | exit 1 (`fail:s`) |
| D | serial: flaky root not rerun, `pass` sibling never ran | exit 1 | **exit 0, warn:t only** |
| E | attempts `[skipped, failed]` | exit 1 | **exit 0, never selected for rerun** |
| F | fails then passes on retry inside rerun | exit 0 | exit 0 |
| G | attempts `[passed, failed]` (serial-group retry) | exit 1 | **exit 0, never selected for rerun** |

- **E, G: a flaky failure can never gate.** The warn has `rerunToGate` (`scripts/e2e-baseline-compare.ts:374-375`), but `selectCandidates` drops anything not `hardFailed` (`scripts/e2e-confirm.ts:77`). The evaluator tests only the final status (`e2e-baseline-compare.ts:359`). `notification-inline-actions.spec.ts` is serial (`:42`) and all 26 of its baseline rows are `flaky`, so G's shape is possible there.
- **A, B: fail-open.** `select` and the rerun are `continue-on-error` (`.github/workflows/build.yml:699`, `:710`). Without a `confirmed-in-rerun` annotation a reproducible failure stays `warn`. The summary then says "warning only, does not gate" (`e2e-confirm.ts:169`), and the job is green.
- **D: coverage disappears silently.** `countedRootGroups` still counts the warn-only root (`e2e-baseline-compare.ts:316-322`), so skipped `pass` siblings are `cascade` and unreported. Test FL1c locks this in.
- **C: existing false red, not caused by this branch.** A rescued root leaves its skipped siblings failing; they are never candidates, so never rerun.
- **Reproducible and hard-failed, rerun reached it:** still fails (test FC2). `too-many` (>40) still fails (FC3, `keepAllGating`).
- **PRs never run the comparator** (`build.yml:752`), so a green PR says nothing about this change.

**Suggested fix:** gate unless the rerun actually cleared the test. In `mergeConfirmation`, mark `not-rerun` candidates as confirmed; in `selectCandidates`, accept any `rerunToGate` finding whatever its attempt shape; make the no-selection path (B) fail closed. Criterion 0's unit behaviour in `compare()` can stay.

## 2. CI history on `main`

20 completed `build.yml` push runs examined (7 comparator exit 0, 13 exit 1):
49070442989, 49035881386, 49025831996, 49014125056, 49007972611, 48986320792, 48883259662, 48870154074, 48756486440, 48750552732, 48742153206, 48724961255, 48716540602, 48597605917, 48592111657, 48569946044, 48569762236, 48392226598, 48388128574, 48382751864.

Excluded: 49071362072 (in progress). Older runs were not examined. Only the `e2e (Bun build)` job logs were read, not shard logs or traces, so a retry-pass of a `flaky` or `fail` test is invisible here. All runs are pre-change code.

| Spec | Seen in the 20 runs |
|---|---|
| `leader-command-bar` | no finding, no rerun entry |
| `terminal-resync-banner` hardFail | hard-failed then passed on rerun in 49025831996 (chromium-dom) and 49007972611 (chromium); retry-pass warn in 48883259662 (chromium-dom). Never a gate failure |
| `backlog.spec.ts` | 9 runs: `e2e:backlog-group-by-repository-buckets-items` (chromium-dom) hard-failed, passed on rerun. The issue's clear-filters / search tests do not appear |
| `backlog-copy-link` | no finding, no rerun entry |
| `repo-path-picker-parity` 007/008 | no finding, no rerun entry |
| `log-flood` 5K | every run: `report`, chromium-dom "baseline class 'fail' now passes cleanly". Never `fail` |

No run had a `flaky -> fail` finding or a `baseline 'flaky'` warning.

**Criterion 7 risk:** the 13 red runs have `fail` findings only in specs outside the issue (`terminal-selection-popover`, `workspace-auto-layout`, `remote-command`). "e2e-bun passes on 3 consecutive main runs" depends on those too.

## 3. Baseline classes and expected diff

`tests/e2e/baseline/next-e2e-baseline.json`:

| Rows | Class |
|---|---|
| `5K lines/sec`, chromium and chromium-dom | `fail` |
| `backlog.spec.ts` | 40 `pass`, 2 `skipped` |
| `backlog-copy-link.spec.ts` | 8 `pass`, 4 `skipped` |
| RPP-007/008, both projects | `pass` |
| `leader-command-bar`, all | `pass` |
| resync hardFail | chromium `flaky`, chromium-dom `pass` |

The file has 66 `flaky` rows. `bun-expected-diff.json` has `"entries": []`.

**5K class history** (`git show <commit>:<baseline>` over all five commits that touch the file): `0b0ae53ea` recorded chromium `flaky`, chromium-dom `pass`; **`877be1f49` (2026-10-29, "re-record the Next e2e baseline", #1241) made both `fail`**; unchanged since.

Consequences:
- **Criterion 5 is false as written**: the class is not `flaky`. The "no `fail` finding" half holds, because `fail`-class tests are excluded from the gate.
- **Criterion 3 is not met by the comparator change**: neither backlog spec has a `flaky` row, so no finding there is downgraded, and nothing was added to the expected diff. These tests are protected only by the existing rerun.
- **Criterion 4**: the branch has no dropdown fix and no expected-diff entry. The history suggests the tests already pass.

## 4. Spec edits

**`leader-command-bar.spec.ts`: a real race, worked around in the test.** `CommandBar.tsx` memoizes the tree on `[state.open, state.path, version]` with no registry subscription, so a command registered after the bar opens is not shown. Reopening until more than one item is listed fixes the test. It also hides that product behaviour: a user who opens the bar early sees a stale list. `count > 1` does not prove the two groups are `w` and `n`. Permanent non-registration still fails (10 s). No CI failure in the 20 runs, so "3/3 reruns" has no reproduced baseline to compare with.

**`terminal-resync-banner.spec.ts`: a real race, correct precondition (cause inferred, no traces read).** The banner needs a previous successful connect (`TerminalOutput.tsx`, `hasEverConnectedRef` guard before `setShowReconnectBanner`), and `isConnected` turns true only on the first stream message (`useTerminalStream.ts`, `firstMessageRef` block). The old test closed the socket as soon as the route handler ran. Waiting for "Connected" removes that; the timeout increases are secondary. It leaves a product gap untested: a hard fail before the first message shows only toolbar text "Terminal unavailable", with no Retry button.
